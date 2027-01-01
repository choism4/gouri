// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/event"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// The hooks here are not part of Tauri. internal/desktopadapter needs them to keep promises of the
// public API that Tauri does not make.

// extensionHooks are part of appHooks.
type extensionHooks struct {
	prepare    func(p *rt.PendingWebview, view func() *Webview)
	closing    func(*Window) CloseDecision
	closeEvent func(*Window, any)
	pageEvent  func(*Window, WindowEvent, PageScripts)
}

// PrepareWebviews adds f to change every webview before it is made, also one that a page makes through a
// command. It runs on the goroutine that makes the webview. In Tauri the handlers for downloads and
// new windows belong to the builder of a single webview.
//
// view is nil until the webview is attached, and again once it is closed. It never is a later webview
// with the same label.
func (b *Builder) PrepareWebviews(f func(p *rt.PendingWebview, view func() *Webview)) (*Builder, error) {
	return b.with(func(o *applicationOptions) {
		previous := o.hooks.prepare
		if previous == nil || f == nil {
			o.hooks.prepare = f
			return
		}
		o.hooks.prepare = func(p *rt.PendingWebview, view func() *Webview) {
			previous(p, view)
			f(p, view)
		}
	})
}

// CloseDecision is what happens with a window that is asked to close.
type CloseDecision int

const (
	// CloseAllowed closes it, unless a listener in a page keeps it open as in Tauri.
	CloseAllowed CloseDecision = iota
	// CloseRefused keeps it open. The event of the page has {"blocked": true}, so that a listener there
	// knows it must not close the window either.
	CloseRefused
	// CloseByPage keeps it open and lets a page decide.
	CloseByPage
)

// BeforeCloseRequested sets f to decide about a request to close a window before the page hears of it.
// notify gets the same payload after the listeners of the port.
func (b *Builder) BeforeCloseRequested(f func(*Window) CloseDecision, notify func(*Window, any)) (*Builder, error) {
	return b.with(func(o *applicationOptions) {
		o.hooks.closing = f
		o.hooks.closeEvent = notify
	})
}

// PageScripts are the scripts of one event that no webview has run yet, by the label of the webview.
type PageScripts map[string]string

// Eval runs script in v, after the script of the event if v has one. Every call into a webview costs
// time while its window changes, so this is one call. An error in the first does not stop the second.
func (s PageScripts) Eval(v *Webview, script string) error {
	if first, ok := s[v.Label()]; ok {
		delete(s, v.Label())
		script = "try { " + first + " } finally { " + script + " }"
	}
	return v.Eval(script)
}

// pageScript keeps what Listeners sends to a webview.
type pageScript struct {
	*Webview
	scripts PageScripts
}

func (p pageScript) EmitJS(args event.EmitArgs, ids []event.EventId) error {
	script, err := emitScript(p.Webview, args, ids)
	if err == nil {
		p.scripts[p.Label()] = script
	}
	return err
}

// TellPages sets f to send events of a window to its page in a way of its own, through scripts. It runs
// before the Go listeners. Webviews that f leaves out run the script of the event alone.
func (b *Builder) TellPages(f func(w *Window, e WindowEvent, scripts PageScripts)) (*Builder, error) {
	return b.with(func(o *applicationOptions) { o.hooks.pageEvent = f })
}

// emitWindowEvent is emit for an event of a window.
func (m *AppManager) emitWindowEvent(w *Window, e WindowEvent, args event.EmitArgs, filter func(event.EventTarget) bool) error {
	if m.hooks.pageEvent == nil {
		return m.emit(args, filter)
	}
	scripts := PageScripts{}
	webviews := m.Webviews()
	var views []event.WebviewEmitter
	for _, v := range webviews {
		views = append(views, pageScript{v, scripts})
	}
	err := m.listeners.EmitJSFilter(views, args, filter)
	m.hooks.pageEvent(w, e, scripts)
	for label, script := range scripts {
		if failed := webviews[label].Eval(script); err == nil {
			err = failed
		}
	}
	if err != nil {
		return err
	}
	return m.listeners.EmitFilter(args, filter)
}
