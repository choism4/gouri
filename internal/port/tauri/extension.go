// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

// The hooks here are not part of Tauri. internal/desktopadapter needs them to keep promises of the
// public API that Tauri does not make.

// extensionHooks are part of appHooks.
type extensionHooks struct {
	prepare    func(p *rt.PendingWebview, view func() *Webview)
	closing    func(*Window) CloseDecision
	closeEvent func(*Window, any)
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
