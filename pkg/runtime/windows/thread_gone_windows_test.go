//go:build windows

package windows

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
	"github.com/choism4/gouri/pkg/core"
)

// appOfAnotherThread returns an app whose UI thread is a thread that does not exist, so
// that all work is queued for it. queued is closed when the first work arrives. The
// window has a state but no native window: whatever reached Windows would fail.
func appOfAnotherThread(t *testing.T) (a *App, w *Window, queued chan struct{}) {
	t.Helper()
	a, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	a.mainThreadID.Store(1) // thread ids are multiples of four
	queued = make(chan struct{})
	first := true
	a.dispatcher.wakeup = func() {
		if first {
			first = false
			close(queued)
		}
	}
	w = &Window{id: "main", app: a, hwnd: 0xdead}
	w.native = &taowin.Window{}
	a.windows = []*Window{w}
	return a, w, queued
}

// TestAfterTheUIThreadStopped calls everything that can return an error from another
// thread, after the message loop has ended and while it ends. No window should appear,
// but a call that is wrongly carried out could open one.
func TestAfterTheUIThreadStopped(t *testing.T) {
	guitest.Require(t)
	icon := make([]byte, 4)
	sync := map[string]func(*App, *Window) error{
		"CreateWindow": func(a *App, _ *Window) error {
			w, err := a.CreateWindow(core.WindowOptions{Label: "other"})
			if w != nil {
				return errors.New("got a window")
			}
			if a.WindowExists("other") {
				return errors.New("the window is registered")
			}
			return err
		},
		"SetMenu":            func(a *App, _ *Window) error { return a.SetMenu([]core.MenuItem{{ID: "x", Label: "x"}}) },
		"PrimaryMonitor":     func(a *App, _ *Window) error { _, err := a.PrimaryMonitor(); return err },
		"AvailableMonitors":  func(a *App, _ *Window) error { _, err := a.AvailableMonitors(); return err },
		"MonitorFromPoint":   func(a *App, _ *Window) error { _, err := a.MonitorFromPoint(0, 0); return err },
		"CurrentMonitor":     func(a *App, _ *Window) error { _, err := a.CurrentMonitor("main"); return err },
		"Show":               func(_ *App, w *Window) error { return w.Show() },
		"Hide":               func(_ *App, w *Window) error { return w.Hide() },
		"Focus":              func(_ *App, w *Window) error { return w.Focus() },
		"Minimize":           func(_ *App, w *Window) error { return w.Minimize() },
		"Unminimize":         func(_ *App, w *Window) error { return w.Unminimize() },
		"Maximize":           func(_ *App, w *Window) error { return w.Maximize() },
		"Unmaximize":         func(_ *App, w *Window) error { return w.Unmaximize() },
		"ToggleMaximize":     func(_ *App, w *Window) error { return w.ToggleMaximize() },
		"SetFullscreen on":   func(_ *App, w *Window) error { return w.SetFullscreen(true) },
		"SetFullscreen off":  func(_ *App, w *Window) error { return w.SetFullscreen(false) },
		"SetPosition":        func(_ *App, w *Window) error { return w.SetPosition(1, 1) },
		"Center":             func(_ *App, w *Window) error { return w.Center() },
		"StartDragging":      func(_ *App, w *Window) error { return w.StartDragging() },
		"SetResizable":       func(_ *App, w *Window) error { return w.SetResizable(true) },
		"SetDecorations":     func(_ *App, w *Window) error { return w.SetDecorations(true) },
		"SetAlwaysOnTop":     func(_ *App, w *Window) error { return w.SetAlwaysOnTop(true) },
		"SetTheme":           func(_ *App, w *Window) error { return w.SetTheme("dark") },
		"SetBackgroundColor": func(_ *App, w *Window) error { return w.SetBackgroundColor(1, 1, 1, 1) },
		"SetIcon":            func(_ *App, w *Window) error { return w.SetIcon(icon, 1, 1) },
		"SetFlag":            func(_ *App, w *Window) error { return w.SetFlag(windowFlagFocusable, true) },
		"Flag enabled":       func(_ *App, w *Window) error { _, err := w.Flag(windowFlagEnabled); return err },
		"Title":              func(_ *App, w *Window) error { _, err := w.Title(); return err },
		"AttachChildView":    func(_ *App, w *Window) error { return w.AttachChildView(1, core.NativeZOrderBelow) },
		"DetachChildView":    func(_ *App, w *Window) error { return w.DetachChildView(1) },
		"AttachCompositionVisual": func(_ *App, w *Window) error {
			return w.AttachCompositionVisual(1, core.NativeZOrderBelow)
		},
		"CommitComposition": func(_ *App, w *Window) error { return w.CommitComposition() },
	}
	for name, call := range sync {
		t.Run(name+", stopped before", func(t *testing.T) {
			a, w, _ := appOfAnotherThread(t)
			a.dispatcher.Close()
			if err := call(a, w); !errors.Is(err, errWindowThreadGone) {
				t.Errorf("error = %v, want %v", err, errWindowThreadGone)
			}
		})
		t.Run(name+", stopped while queued", func(t *testing.T) {
			a, w, queued := appOfAnotherThread(t)
			done := make(chan error, 1)
			go func() { done <- call(a, w) }()
			result(t, queued)
			a.dispatcher.Close()
			if err := result(t, done); !errors.Is(err, errWindowThreadGone) {
				t.Errorf("error = %v, want %v", err, errWindowThreadGone)
			}
		})
	}

	// These do not wait, so only a rejection can be reported.
	for name, call := range map[string]func(*Window) error{
		"Reload":   (*Window).Reload,
		"Eval":     func(w *Window) error { return w.Eval("1") },
		"LoadURL":  func(w *Window) error { return w.LoadURL("https://example.com") },
		"LoadHTML": func(w *Window) error { return w.LoadHTML("x", "") },
	} {
		t.Run(name, func(t *testing.T) {
			a, w, _ := appOfAnotherThread(t)
			w.webView = &ICoreWebView2{}
			a.dispatcher.Close()
			if err := call(w); !errors.Is(err, errWindowThreadGone) {
				t.Errorf("error = %v, want %v", err, errWindowThreadGone)
			}
		})
	}

	t.Run("RunOnWindowThread", func(t *testing.T) {
		a, w, _ := appOfAnotherThread(t)
		hwndRegistryMu.Lock()
		hwndWindows[w.hwnd] = w
		hwndRegistryMu.Unlock()
		defer func() {
			hwndRegistryMu.Lock()
			delete(hwndWindows, w.hwnd)
			hwndRegistryMu.Unlock()
		}()
		a.dispatcher.Close()
		if err := RunOnWindowThread(w.hwnd, func() {}); !errors.Is(err, errWindowThreadGone) {
			t.Errorf("error = %v, want %v", err, errWindowThreadGone)
		}
	})
}
