package desktopadapter

import (
	"sync"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/pkg/core"
)

// ChannelInterceptor runs after assigning the message index but before
// choosing the inline or queued delivery path.
type ChannelInterceptor func(*tauri.Webview, uint32, int, ipc.InvokeResponseBody) bool

// Callbacks are the functions of an application that hear about its windows and pages. A nil one is
// not set. They run on the owner thread without any lock, so each of them may close windows, make
// them, end the application or replace callbacks.
type Callbacks struct {
	core.WindowLifecycleHooks
	OnPermissionRequest          PermissionRequestHandler
	ChannelInterceptor           ChannelInterceptor
	WindowEvents                 []func(*tauri.Window, tauri.WindowEvent)
	WebviewEvents                []func(*tauri.Webview, tauri.WebviewEvent)
	OnWebviewPageLoad            func(*tauri.Webview, core.PageLoadEvent)
	OnWebviewProcessTerminate    func(*tauri.Webview)
	OnOpenURLs                   func(urls []string)
	OnNavigation                 core.NavigationHandler
	OnPageLoad                   core.PageLoadHandler
	OnDownload                   core.DownloadHandler
	OnWebContentProcessTerminate func(label string)
}

// Hooks holds the Callbacks. They can be replaced at any time and from any goroutine; the next event
// finds the new ones. A nil *Hooks has none.
type Hooks struct {
	mu        sync.Mutex
	callbacks Callbacks
}

// NewHooks starts with these callbacks.
func NewHooks(c Callbacks) *Hooks { return &Hooks{callbacks: c} }

// Change lets f replace callbacks, for the SetOn… methods. f must not call Hooks.
func (h *Hooks) Change(f func(*Callbacks)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(&h.callbacks)
}

// SetWindowLifecycleHooks replaces those that are not nil and keeps the others.
func (h *Hooks) SetWindowLifecycleHooks(n core.WindowLifecycleHooks) {
	h.Change(func(c *Callbacks) {
		replace(&c.OnResized, n.OnResized, n.OnResized != nil)
		replace(&c.OnMoved, n.OnMoved, n.OnMoved != nil)
		replace(&c.OnFocused, n.OnFocused, n.OnFocused != nil)
		replace(&c.OnCloseRequested, n.OnCloseRequested, n.OnCloseRequested != nil)
		replace(&c.OnDestroyed, n.OnDestroyed, n.OnDestroyed != nil)
		replace(&c.OnLiveResize, n.OnLiveResize, n.OnLiveResize != nil)
		replace(&c.OnDPIChanged, n.OnDPIChanged, n.OnDPIChanged != nil)
		replace(&c.OnExitRequested, n.OnExitRequested, n.OnExitRequested != nil)
		replace(&c.OnReopen, n.OnReopen, n.OnReopen != nil)
	})
}

func replace[F any](old *F, f F, set bool) {
	if set {
		*old = f
	}
}

// Get returns the current callbacks.
func (h *Hooks) Get() Callbacks { return h.get() }

func (h *Hooks) get() Callbacks {
	if h == nil {
		return Callbacks{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.callbacks
}

// tell runs a callback that only listens. The log has its panic.
func (a *App) tell(message string, f func()) {
	defer a.guard(message, func() {})
	f()
}

// askBool runs a callback that decides. If it panics the answer is yes, as in the current backends: a
// broken callback must not make a window or an application that nobody can close.
func (a *App) askBool(message string, f func() bool) (yes bool) {
	defer a.guard(message, func() { yes = true })
	return f()
}
