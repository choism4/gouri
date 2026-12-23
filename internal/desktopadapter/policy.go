package desktopadapter

import (
	"context"
	"fmt"

	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/ipc"
)

// IPCGate connects what decides about commands and the bridge, step 7 of port/ADOPTION.md. It gets
// the builder before any window exists and asks access about each request, never once per window.
type IPCGate func(b *tauri.Builder, c *tauri.Context, access func(webview string) (IPCAccess, error)) (*tauri.Builder, error)

// IPCAccess is what applies to a webview now.
type IPCAccess struct {
	Window  string         // the label of its window, for the rules of Policy
	Policy  *ipc.IPCPolicy // of the application, nil if there is none; do not change it
	Blocked bool           // no bridge and no command at all
}

// A restriction that nobody enforces must not look like one.
var errNoIPCGate = fmt.Errorf("%w: IPC is restricted, but no gate is connected that enforces it", desktopowner.ErrUnavailable)

// holder is the entry of the window that a webview is in, or nil. A window that is being made or
// reported as destroyed can be without a webview in the port, and then its label finds it.
func (a *App) holder(webview string) *NativeWindow {
	a.mu.Lock()
	native := a.native
	a.mu.Unlock()
	if native == nil {
		return nil
	}
	view := native.GetWebview(webview)
	var w *NativeWindow
	if view != nil {
		w = a.adopt(view.Window())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, o := range a.windows {
		if o == w || view == nil && o.label == webview && (o.making || o.closed) {
			return o
		}
	}
	return nil
}

// RequestContext is the context for a request of a webview, from any goroutine: it has the label of
// the window, exists before the first page is loaded, and ends with the window or the application.
func (a *App) RequestContext(webview string) (context.Context, error) {
	w := a.holder(webview)
	if w == nil {
		return nil, ErrWindowClosed
	}
	return w.ctx, nil
}

// IPCAccess finds the policy for a webview, whoever made its window and whenever. A webview that is
// not there has no access, so the answer for an unknown label is an error and never an empty policy.
func (a *App) IPCAccess(webview string) (IPCAccess, error) {
	w := a.holder(webview)
	if w == nil || w.ctx.Err() != nil {
		return IPCAccess{}, ErrWindowClosed
	}
	policy := a.opts.Policy
	a.mu.Lock()
	configured := a.converted.DisableIPC
	a.mu.Unlock()
	// A second webview in a window has a label of its own. Neither may be excluded. A late Configure
	// can exclude the label of an open window; to let one in again takes a new window.
	blocked := w.disableIPC || configured[w.label] || configured[webview] || !policy.ShouldInjectBridge(w.label) || policy.IsWindowDisabled(webview)
	return IPCAccess{Window: w.label, Policy: policy, Blocked: blocked}, nil
}
