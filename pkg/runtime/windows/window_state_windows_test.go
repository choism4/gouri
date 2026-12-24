package windows_test

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/desktopapp/scenes"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/pkg/core"
	winrt "github.com/choism4/gouri/pkg/runtime/windows"
)

// nativeState is what the operating system, not Gouri, says about a window.
type nativeState struct {
	style   uint32
	rect    winrt.RECT
	monitor winrt.RECT
	zoomed  bool
	visible bool
}

func look(app *winrt.App, w *winrt.Window) (s nativeState) {
	app.DispatchMainSync(func() {
		hwnd := w.HWND()
		s.style = syswin32.GetWindowLongStyle(hwnd)
		_, _, _ = syswin32.ProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&s.rect)))
		mi, _ := syswin32.GetWindowMonitorInfo(hwnd)
		s.monitor = mi.RcMonitor
		z, _, _ := syswin32.ProcIsZoomed.Call(hwnd)
		s.zoomed = z != 0
		s.visible = syswin32.IsWindowVisible(hwnd)
	})
	return s
}

// openWindow makes a window and waits until its page is there.
func openWindow(app *winrt.App, label, html string, opts core.WindowOptions) (*winrt.Window, error) {
	opts.Label = label
	if opts.Width == 0 {
		opts.Width, opts.Height = 480, 360
	}
	made, err := app.CreateWindow(opts)
	if err != nil {
		return nil, err
	}
	w := made.(*winrt.Window)
	return w, w.LoadHTML(html, "")
}

// fullscreen covers the monitor without a frame, and leaving it brings back exactly what was there.
func fullscreen() error {
	return scenes.Play(nil, func(app *winrt.App) error {
		undecorated := false
		for i, tc := range []struct {
			opts     core.WindowOptions
			maximize bool
		}{
			{core.WindowOptions{Resizable: true}, false},
			{core.WindowOptions{Resizable: true}, true},
			{core.WindowOptions{Resizable: true, Decorations: &undecorated}, false},
			{core.WindowOptions{Resizable: true, Decorations: &undecorated}, true},
		} {
			w, err := openWindow(app, fmt.Sprintf("fullscreen-%d", i), "<p>fullscreen</p>", tc.opts)
			if err != nil {
				return err
			}
			if tc.maximize {
				if err := w.Maximize(); err != nil {
					return err
				}
			}
			before := look(app, w)
			if before.zoomed != tc.maximize || !before.visible {
				return fmt.Errorf("case %d before: zoomed %t visible %t", i, before.zoomed, before.visible)
			}
			if err := w.SetFullscreen(true); err != nil {
				return err
			}
			if err := scenes.Until("a window that covers its monitor", func() bool { s := look(app, w); return s.rect == s.monitor }); err != nil {
				return err
			}
			in := look(app, w)
			width, height := w.InnerSize()
			if !in.visible || !w.IsFullscreen() || int32(width) != in.monitor.Right-in.monitor.Left || int32(height) != in.monitor.Bottom-in.monitor.Top {
				return fmt.Errorf("case %d in fullscreen: %+v, inner size %dx%d, IsFullscreen %t", i, in, width, height, w.IsFullscreen())
			}
			if err := w.SetFullscreen(false); err != nil {
				return err
			}
			if err := scenes.Until("the bounds from before", func() bool { return look(app, w).rect == before.rect }); err != nil {
				return err
			}
			if after := look(app, w); after != before || w.IsFullscreen() || w.IsMaximized() != tc.maximize {
				return fmt.Errorf("case %d after: %+v, before: %+v, IsFullscreen %t, IsMaximized %t", i, after, before, w.IsFullscreen(), w.IsMaximized())
			}
			if err := w.Close(); err != nil {
				return err
			}
		}
		return nil
	})
}

// front brings a window to the user as the callback of a second instance does, from every state it can be in. Another
// window of the application is in front before.
func front() error {
	return scenes.Play(nil, func(app *winrt.App) error {
		w, err := openWindow(app, "main", "<p>main</p>", core.WindowOptions{Resizable: true})
		if err != nil {
			return err
		}
		other, err := openWindow(app, "other", "<p>other</p>", core.WindowOptions{Width: 200, Height: 150})
		if err != nil {
			return err
		}
		inFront := func(w *winrt.Window) func() bool {
			return func() bool {
				fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
				return fg == w.HWND() && look(app, w).visible && !w.IsMinimized()
			}
		}
		for name, prepare := range map[string]func() error{
			"behind another window": func() error { return nil },
			"minimized":             w.Minimize,
			"hidden":                w.Hide,
			"minimized and hidden":  func() error { return errors.Join(w.Minimize(), w.Hide()) },
		} {
			for how, bring := range map[string]func() error{
				"second instance": func() error {
					return errors.Join(app.ShowWindow("main"), app.UnminimizeWindow("main"), app.FocusWindow("main"))
				},
				"reopen": func() error { app.HandleReopen(false); return nil },
			} {
				if err := errors.Join(prepare(), other.Focus()); err != nil {
					return fmt.Errorf("%s, %s: %w", name, how, err)
				}
				time.Sleep(200 * time.Millisecond)
				if err := scenes.Until("the other window in front", inFront(other)); err != nil {
					return fmt.Errorf("%s, %s: %w", name, how, err)
				}
				if err := bring(); err != nil {
					return fmt.Errorf("%s, %s: %w", name, how, err)
				}
				if err := scenes.Until("the window in front", inFront(w)); err != nil {
					return fmt.Errorf("%s, %s: %w", name, how, err)
				}
			}
		}
		return nil
	})
}
