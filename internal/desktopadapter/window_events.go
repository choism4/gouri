// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// WindowEvents binds the public commands to the application's existing bindings.
// Tauri's core plugins keep their own wire formats and initialization scripts.
type WindowEvents struct {
	Commands interface {
		plugin.CommandBinder
		BindStruct(any) error
	}
	Window []plugin.WindowOption
	Event  []plugin.EventOption
}

// pluginApp implements core.App for registration, without a second router.
type pluginApp struct {
	*App
	options WindowEvents
	turn    bool // each command runs as one turn of the owner thread
}

func (p pluginApp) BindStruct(v any) error { return p.options.Commands.BindStruct(v) }

// Bind gives a command the owner thread for as long as it runs, because it finds a window by its
// label and then uses it: nothing may replace that window in between. Two commands do without.
// Creating waits for the loop if the label has just become free, and events need no thread. Neither do
// the functions that an application brings itself, which have always run on the goroutine of the caller.
func (p pluginApp) Bind(name string, handler core.InvokeHandler) {
	direct := !p.turn || name == plugin.CmdWindowCreate || name == plugin.CmdWindowEmitTo
	p.options.Commands.Bind(name, func(ctx context.Context, data json.RawMessage) (result any, err error) {
		run := func() {
			// The page may have gone while this waited.
			if err = ctx.Err(); err == nil {
				result, err = handler(ctx, data)
			}
		}
		if direct {
			run()
		} else if e := p.Call(run); e != nil {
			return nil, e
		}
		return result, err
	})
}

func (p pluginApp) CreateWindow(o core.WindowOptions) (core.Window, error) {
	w, err := p.App.CreateWindow(o)
	if err != nil {
		return nil, err
	}
	return w, nil
}

func (p pluginApp) connect(b *tauri.Builder, _ *tauri.Context, _ Application) (*tauri.Builder, error) {
	if p.options.Commands == nil {
		return nil, errors.New("window and event plugins require command bindings")
	}
	p.turn = len(p.options.Window) == 0
	if err := plugin.NewWindowPlugin(p.options.Window...).Register(p); err != nil {
		return nil, err
	}
	p.turn = false
	if err := plugin.NewEventPlugin(p.options.Event...).Register(p); err != nil {
		return nil, err
	}
	return b.Plugin(&tauri.Plugin{Name: "gouri-window-events", WebviewCreated: func(v *tauri.Webview) {
		if source, ok := any(v).(documentSource); ok {
			source.OnDocumentEnd(func() { p.documentEnded(v) })
		}
	}, OnPageLoad: func(v *tauri.Webview, load tauri.PageLoadPayload) {
		// The step-5 base has page starts but no document identity yet.
		if _, ok := any(v).(documentSource); !ok && load.Event == rt.PageLoadEventStarted {
			p.documentEnded(v)
		}
	}})
}

type documentSource interface{ OnDocumentEnd(func()) }
type closeListener interface{ SetCloseListener(bool) }

func (p pluginApp) documentEnded(v *tauri.Webview) {
	if !v.ClearDocumentListeners() {
		return
	}
	window := v.Window()
	if window == nil || window.Label() != v.Label() {
		return
	}
	p.mu.Lock()
	w := p.find(window)
	p.mu.Unlock()
	if w != nil {
		if c, ok := any(w).(closeListener); ok {
			c.SetCloseListener(false)
		}
	}
}

// Emit sends an event to every page and to the listeners of the port, see EmitTo.
func (a *App) Emit(name string, payload any) error { return a.EmitTo("", name, payload) }

// EmitTo sends an event to the window with this label, or to all if it is empty or "*". Each page gets
// one DOM event named gouri://<name>. Then the listeners get it that Tauri's own commands and the Go
// side have registered with the port; those refuse some names, and then only the pages get it. It works
// on every goroutine and does not wait for the pages.
func (a *App) EmitTo(label, name string, payload any) error {
	label = strings.TrimSpace(label)
	if label == "*" {
		label = ""
	}
	detail, err := json.Marshal(ipc.NormalizeNilSlices(payload))
	if err != nil {
		return fmt.Errorf("emit: marshal payload: %w", err)
	}
	found, err := a.tellPages(label, name, json.RawMessage(detail))
	if !found && label != "" {
		return fmt.Errorf("window %q not found", label)
	}
	a.mu.Lock()
	native := a.native
	a.mu.Unlock()
	if native == nil || !event.IsEventNameValid(name) {
		return err
	}
	target := event.TargetOfAny()
	if label != "" {
		target = event.TargetOfLabeled(label)
	}
	// Last, so that an event which a Go listener sends comes after this one everywhere.
	if e := native.EmitStrTo(target, name, string(detail)); err == nil {
		err = e
	}
	return err
}
