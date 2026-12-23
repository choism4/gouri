package desktopadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/ipc"
)

// IPCOptions is captured before creating the first webview. The owner
// supplies the live registry for programmatic windows and document lifetimes.
// Neither lookup may wait on the event loop.
type IPCOptions struct {
	Policy          *ipc.IPCPolicy
	InitScripts     []string
	Disabled        func(label string) bool
	DocumentContext func(window, view string) context.Context
}

// ConnectIPC installs the public checks on all transports before Build.
// The ACL comes from the application context. No command is registered here.
func ConnectIPC(o IPCOptions) func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error) {
	o.Policy = copyPolicy(o.Policy)
	o.InitScripts = slices.Clone(o.InitScripts)
	return func(b *tauri.Builder, c *tauri.Context, app Application) (*tauri.Builder, error) {
		if c.Authority == nil {
			return nil, errors.New("desktop IPC requires a Tauri runtime authority")
		}
		if c.DocumentPolicy != nil {
			return nil, errors.New("desktop IPC policy already installed")
		}
		c.DocumentPolicy = &documentPolicy{o, maps.Clone(app.DisableIPC), app.Config.App.WithGlobalTauri}
		return b, nil
	}
}

type documentPolicy struct {
	IPCOptions
	disabled map[string]bool
	global   bool
}

var _ port.DocumentPolicy = (*documentPolicy)(nil)

// IPCPolicy.Clone copies the lists, but RawMessage entries are byte slices.
// Keep the policy snapshot independent of both the caller and each invocation.
func copyScope(s *ipc.CommandScope) {
	if s == nil {
		return
	}
	for _, list := range [][]json.RawMessage{s.Allow, s.Deny} {
		for i := range list {
			list[i] = slices.Clone(list[i])
		}
	}
}
func copyPolicy(p *ipc.IPCPolicy) *ipc.IPCPolicy {
	p = p.Clone()
	if p != nil {
		for _, r := range p.Rules {
			for i := range r.Scopes {
				copyScope(&r.Scopes[i].Scope)
			}
			for _, s := range r.GlobalScopes {
				copyScope(s)
			}
		}
	}
	return p
}

func (d *documentPolicy) blocked(label string) bool {
	return d.disabled[label] || d.Policy.IsWindowDisabled(label) || (d.Disabled != nil && d.Disabled(label))
}

func (d *documentPolicy) Authorize(window, view, document, command string) (context.Context, string, error) {
	deny := func(err error) (context.Context, string, error) {
		return nil, "", fmt.Errorf("%s: %w", ipc.ErrCodePermissionDenied, err)
	}
	origin := ipc.OriginFromURL(document)
	if origin == "" || window == "" || view == "" || command == "" {
		return deny(errors.New("ipc permission denied: missing native request identity"))
	}
	if d.blocked(window) || d.blocked(view) {
		return deny(fmt.Errorf("ipc permission denied: ipc disabled for window %q", window))
	}
	if err := d.Policy.AuthorizeOrigin(window, origin, document, command); err != nil {
		return deny(err)
	}
	scope, err := d.Policy.AuthorizeScoped(window, origin, document, command)
	if err != nil {
		return deny(err)
	}
	if !d.Policy.ShouldInjectBridge(window) {
		return deny(fmt.Errorf("ipc permission denied: ipc disabled for window %q", window))
	}
	ctx := context.Background()
	if d.DocumentContext != nil {
		ctx = d.DocumentContext(window, view)
		if ctx == nil || ctx.Err() != nil {
			return deny(errors.New("ipc permission denied: inactive document"))
		}
	}
	ctx = ipc.WithNativeWindowLabel(ctx, window)
	ctx = ipc.WithPageURL(ctx, document)
	ctx = ipc.WithOrigin(ctx, origin)
	if d.Policy != nil && d.Policy.ScopedACL && d.Policy.IsActive() {
		copyScope(scope)
		ctx = ipc.WithCommandScope(ctx, scope)
	}
	return ctx, ipc.CanonicalCommand(command), nil
}

// Scripts keeps the port's marked key closure separate and top-frame-only.
// Origin checks execute in the new document on every navigation. The native
// check remains authoritative, including when a script does not run.
func (d *documentPolicy) Scripts(window, view string, generated, user []rt.InitializationScript) []rt.InitializationScript {
	enabled := !d.blocked(window) && !d.blocked(view) && d.Policy.ShouldInjectBridge(window)
	var out []rt.InitializationScript
	bridge, internals, global := ipc.BridgeScript(), ipc.TauriInternalsScript(), ipc.GlobalTauriScript()
	addBridge := func(s rt.InitializationScript) {
		if !enabled {
			return
		}
		s.ForMainFrameOnly = true
		s.Script = ipc.DocumentStartScripts(d.Policy, window, false, []string{s.Script}, nil)[0]
		out = append(out, s)
	}
	if enabled {
		label, _ := json.Marshal(window)
		addBridge(rt.InitializationScript{Script: "window.__GOURI_WINDOW_LABEL__ = " + string(label) + ";"})
		for _, s := range generated {
			addBridge(s)
		}
		if d.global {
			addBridge(rt.InitializationScript{Script: global})
		}
	}
	addUser := func(s rt.InitializationScript) {
		if s.InvokeKeyScript || strings.TrimSpace(s.Script) == "" {
			return
		}
		switch s.Script {
		case bridge, internals:
			addBridge(s)
		case global: // supplied by WithGlobalTauri above
		default:
			out = append(out, s)
		}
	}
	for _, script := range d.InitScripts {
		addUser(rt.InitializationScript{Script: script, ForMainFrameOnly: true})
	}
	for _, s := range user {
		addUser(s)
	}
	return out
}
