//go:build windows

package windows

import (
	"errors"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// nativeState is what the operating system, not Gouri, says about a window.
type nativeState struct {
	style   uint32
	rect    RECT
	monitor RECT
	zoomed  bool
	visible bool
}

func (h *e2eApp) nativeState(w *Window) (s nativeState) {
	h.onMain(func() {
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

func must(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// TestE2EFullscreenRoundTrip checks against real windows that fullscreen covers the
// monitor without a frame and that leaving it brings back exactly what was there.
func TestE2EFullscreenRoundTrip(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	// Closing the last window quits the app.
	h.openWindow(t, "keep-alive", "<p>keep</p>", core.WindowOptions{})
	undecorated := false
	for _, tc := range []struct {
		name     string
		opts     core.WindowOptions
		maximize bool
	}{
		{"decorated", core.WindowOptions{Resizable: true}, false},
		{"maximized", core.WindowOptions{Resizable: true}, true},
		{"undecorated", core.WindowOptions{Resizable: true, Decorations: &undecorated}, false},
		{"undecorated-maximized", core.WindowOptions{Resizable: true, Decorations: &undecorated}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := h.openWindow(t, "fs-"+tc.name, "<p>fullscreen</p>", tc.opts)
			defer func() { _ = w.Close() }()
			if tc.maximize {
				must(t, "Maximize", w.Maximize())
			}
			before := h.nativeState(w)
			if before.zoomed != tc.maximize || !before.visible {
				t.Fatalf("before: zoomed %v visible %v, want %v true", before.zoomed, before.visible, tc.maximize)
			}

			must(t, "SetFullscreen(true)", w.SetFullscreen(true))
			waitFor(t, 5*time.Second, "window covering its monitor", func() bool {
				s := h.nativeState(w)
				return s.rect == s.monitor
			})
			in := h.nativeState(w)
			if in.style&(WS_CAPTION|WS_THICKFRAME) != 0 || !in.visible {
				t.Errorf("fullscreen style 0x%08x, visible %v; want no frame, visible", in.style, in.visible)
			}
			if !w.IsFullscreen() {
				t.Error("IsFullscreen = false")
			}
			if iw, ih := w.InnerSize(); int32(iw) != in.monitor.Right-in.monitor.Left || int32(ih) != in.monitor.Bottom-in.monitor.Top {
				t.Errorf("client area %dx%d does not cover the monitor %v", iw, ih, in.monitor)
			}

			must(t, "SetFullscreen(false)", w.SetFullscreen(false))
			waitFor(t, 5*time.Second, "previous bounds restored", func() bool { return h.nativeState(w).rect == before.rect })
			after := h.nativeState(w)
			if after.style != before.style || after.zoomed != before.zoomed {
				t.Errorf("after: style 0x%08x zoomed %v, before: style 0x%08x zoomed %v", after.style, after.zoomed, before.style, before.zoomed)
			}
			if w.IsFullscreen() || w.IsMaximized() != tc.maximize {
				t.Errorf("IsFullscreen %v, IsMaximized %v; want false, %v", w.IsFullscreen(), w.IsMaximized(), tc.maximize)
			}
		})
	}
}

// TestE2EWindowStateFollowsNative checks that flags stay in step with changes made
// by the system and that changing one flag leaves the others alone.
func TestE2EWindowStateFollowsNative(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "state", "<p>state</p>", core.WindowOptions{Resizable: true})

	// Maximize behind the back of the runtime, which only sees the messages.
	h.onMain(func() { _, _, _ = syswin32.ProcShowWindow.Call(w.HWND(), SW_SHOWMAXIMIZED) })
	if !w.IsMaximized() {
		t.Error("IsMaximized = false after the system maximized the window")
	}
	// A style change must not restore it.
	must(t, "SetResizable", w.SetResizable(false))
	if s := h.nativeState(w); !s.zoomed || s.style&WS_THICKFRAME != 0 {
		t.Errorf("after SetResizable(false): zoomed %v style 0x%08x; want maximized without a sizing frame", s.zoomed, s.style)
	}
	must(t, "Unmaximize", w.Unmaximize())
	if s := h.nativeState(w); s.zoomed || w.IsMaximized() {
		t.Errorf("after Unmaximize: zoomed %v, IsMaximized %v", s.zoomed, w.IsMaximized())
	}

	must(t, "Minimize", w.Minimize())
	if !w.IsMinimized() {
		t.Error("IsMinimized = false after Minimize")
	}
	must(t, "Unminimize", w.Unminimize())
	if w.IsMinimized() {
		t.Error("IsMinimized = true after Unminimize")
	}

	must(t, "Hide", w.Hide())
	must(t, "SetFlag", w.SetFlag(windowFlagMaximizable, false))
	if s := h.nativeState(w); s.visible {
		t.Error("changing a flag showed a hidden window")
	}
	must(t, "Show", w.Show())
	if s := h.nativeState(w); !s.visible || s.style&WS_MAXIMIZEBOX != 0 || s.style&WS_CLIPCHILDREN == 0 {
		t.Errorf("after Show: visible %v style 0x%08x; want visible, no maximize box, WS_CLIPCHILDREN", s.visible, s.style)
	}
}

// TestE2EBringToFront brings a window to the user the way a second-instance callback
// does, and through HandleReopen, from every state it can be in. Another window of
// the app is in front before.
func TestE2EBringToFront(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "main", "<p>main</p>", core.WindowOptions{Resizable: true})
	other := h.openWindow(t, "other", "<p>other</p>", core.WindowOptions{Width: 200, Height: 150})
	secondInstance := func() error {
		return errors.Join(h.app.ShowWindow("main"), h.app.UnminimizeWindow("main"), h.app.FocusWindow("main"))
	}
	reopen := func() error { h.app.HandleReopen(false); return nil }
	inFront := func() bool {
		fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
		return fg == w.HWND() && h.nativeState(w).visible && !w.IsMinimized()
	}
	for _, tc := range []struct {
		name    string
		prepare func() error
	}{
		{"behind another window", func() error { return nil }},
		{"minimized", w.Minimize},
		{"hidden", w.Hide},
		{"minimized and hidden", func() error { return errors.Join(w.Minimize(), w.Hide()) }},
	} {
		for how, bring := range map[string]func() error{"second instance": secondInstance, "reopen": reopen} {
			t.Run(tc.name+", "+how, func(t *testing.T) {
				must(t, "prepare", tc.prepare())
				must(t, "Focus the other window", other.Focus())
				waitFor(t, 5*time.Second, "the other window in front", func() bool {
					fg, _, _ := syswin32.ProcGetForegroundWindow.Call()
					return fg == other.HWND()
				})
				must(t, "bring to front", bring())
				waitFor(t, 5*time.Second, "the window in front", inFront)
			})
		}
	}
}
