package desktopadapter

import (
	"slices"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
)

// connectEvents brings the events of windows to the callbacks. The end of a window is not here, see
// connectWindows. A live resize comes from Native, because a stream of sizes has no beginning and no end.
func (a *App) connectEvents(b *tauri.Builder) (*tauri.Builder, error) {
	b, err := b.BeforeCloseRequested(a.closeRequested, func(w *tauri.Window, payload any) {
		a.tellPage(w, "close-requested", payload, nil)
	})
	if err != nil {
		return nil, err
	}
	b, err = b.OnWindowEvent(a.windowEvent)
	if err != nil {
		return nil, err
	}
	return a.connectWebviewEvents(b)
}

// watchLiveResize connects OnLiveResize. Linux has nothing that tells it.
func (a *App) watchLiveResize() {
	if watch := a.opts.Native.LiveResize; watch != nil {
		if err := watch(a.liveResize); err != nil {
			a.opts.Logger.Error("live_resize_watch_failed", "error", err)
		}
	}
}

func (a *App) liveResize(window uintptr, resizing bool) {
	f := a.opts.Hooks.get().OnLiveResize
	if f == nil || window == 0 {
		return
	}
	a.adoptAll()
	a.mu.Lock()
	windows := slices.Clone(a.windows)
	a.mu.Unlock()
	for _, w := range windows {
		if w.live() != nil && w.ToplevelHandle() == window {
			a.tell("on_window_live_resize_panic", func() { f(w.label, resizing) })
			return
		}
	}
}

// openWindow is the entry of a window that has not been reported as destroyed, or nil.
func (a *App) openWindow(window *tauri.Window) *NativeWindow {
	w := a.adopt(window)
	if w == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.closed {
		return nil
	}
	return w
}

// SetCloseListener says whether a page of the window wants to decide about closing it.
func (w *NativeWindow) SetCloseListener(active bool) { w.closeListener.Store(active) }

// HasCloseListener reports what SetCloseListener has set.
func (w *NativeWindow) HasCloseListener() bool { return w.closeListener.Load() }

// closeRequested is for the close button and for a page that asks. NativeWindow.Close does not ask. A
// window that is closed already is not asked about; what the event does then has no effect.
func (a *App) closeRequested(window *tauri.Window) tauri.CloseDecision {
	w := a.openWindow(window)
	if w == nil {
		return tauri.CloseAllowed
	}
	if f := a.opts.Hooks.get().OnCloseRequested; f != nil && !a.askBool("on_window_close_requested_panic", func() bool { return f(w.label) }) {
		return tauri.CloseRefused
	}
	if w.HasCloseListener() {
		return tauri.CloseByPage
	}
	return tauri.CloseAllowed
}

func (a *App) windowEvent(window *tauri.Window, e tauri.WindowEvent) {
	var name string
	var f func(label string)
	hooks := a.opts.Hooks.get()
	for _, handler := range hooks.WindowEvents {
		a.tell("on_window_event_panic", func() { handler(window, e) })
	}
	switch e := e.(type) {
	case tauriruntime.WindowEventResized:
		if g := hooks.OnResized; g != nil {
			name, f = "on_window_resized_panic", func(l string) { g(l, int(e.Size.Width), int(e.Size.Height)) }
		}
	case tauriruntime.WindowEventMoved:
		if g := hooks.OnMoved; g != nil {
			name, f = "on_window_moved_panic", func(l string) { g(l, int(e.Position.X), int(e.Position.Y)) }
		}
	case tauriruntime.WindowEventFocused:
		if g := hooks.OnFocused; g != nil {
			name, f = "on_window_focus_changed_panic", func(l string) { g(l, e.Focused) }
		}
	case tauriruntime.WindowEventScaleFactorChanged:
		if g := hooks.OnDPIChanged; g != nil {
			name, f = "on_window_dpi_changed_panic", func(l string) { g(l, e.ScaleFactor) }
		}
	}
	if f == nil {
		return
	}
	if w := a.openWindow(window); w != nil {
		a.tell(name, func() { f(w.label) })
	}
}

// opened is Tauri's Opened, with the addresses as the system gave them, in order. The event also comes
// if none of them could be read; then there is nothing to tell. The pages get them as gouri://open-urls.
func (a *App) opened(e tauriruntime.RunEventOpened) {
	if len(e.URLs) == 0 {
		return
	}
	urls := make([]string, len(e.URLs))
	for i, u := range e.URLs {
		urls[i] = u.String()
	}
	if f := a.opts.Hooks.get().OnOpenURLs; f != nil {
		a.tell("on_open_urls_panic", func() { f(slices.Clone(urls)) })
	}
	if err := a.Emit("gouri://open-urls", urls); err != nil {
		a.opts.Logger.Error("open_urls_emit_failed", "error", err)
	}
}

// reopen is a click on the Dock icon. Without a callback the first window comes back if none is
// visible, as in v0.5.0. The answer of the callback has no effect: the event of Tauri
// comes when AppKit already has its answer.
func (a *App) reopen(e tauriruntime.RunEventReopen) {
	if f := a.opts.Hooks.get().OnReopen; f != nil {
		a.tell("on_reopen_panic", func() { f(e.HasVisibleWindows) })
		return
	}
	if e.HasVisibleWindows {
		return
	}
	a.adoptAll()
	a.mu.Lock()
	var first *tauri.Window
	for _, w := range a.windows {
		if !w.closed && w.window != nil {
			first = w.window
			break
		}
	}
	a.mu.Unlock()
	if first == nil {
		return
	}
	for _, do := range []func() error{first.Show, first.Unminimize, first.SetFocus} {
		if err := do(); err != nil {
			a.opts.Logger.Error("reopen_failed", "window", first.Label(), "error", err)
		}
	}
}
