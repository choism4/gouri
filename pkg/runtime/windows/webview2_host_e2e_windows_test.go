//go:build windows

package windows

import (
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	syswin32 "github.com/choism4/gouri/internal/port/sys/win32"
)

// Self-contained Win32 bindings so these tests exercise the runtime exactly as an
// application does, independent of the runtime's own helper wrappers.
var (
	e2eUser32                         = syscall.NewLazyDLL("user32.dll")
	e2eGetFocus                       = e2eUser32.NewProc("GetFocus")
	e2eIsChild                        = e2eUser32.NewProc("IsChild")
	e2eSetFocus                       = e2eUser32.NewProc("SetFocus")
	e2eSetForegroundWindow            = e2eUser32.NewProc("SetForegroundWindow")
	e2eSendMessageW                   = e2eUser32.NewProc("SendMessageW")
	e2eGetWindowRect                  = e2eUser32.NewProc("GetWindowRect")
	e2eGetThreadDpiAwarenessContext   = e2eUser32.NewProc("GetThreadDpiAwarenessContext")
	e2eGetAwarenessFromDpiAwarenessCx = e2eUser32.NewProc("GetAwarenessFromDpiAwarenessContext")
)

const (
	e2eWMDPIChanged            = 0x02E0
	e2eDPIAwarenessPerMonitor  = 2 // DPI_AWARENESS_PER_MONITOR_AWARE
	e2eSettingsGetStatusBarIdx = 9 // ICoreWebView2Settings::get_IsStatusBarEnabled vtable slot
)

const e2eBlankHTML = `<!doctype html><html><body><input id="field" autofocus></body></html>`

// Regression: the process never opted into DPI awareness, so on any display above
// 100% Windows bitmap-stretched the WebView2 surface and GetDpiForWindow reported 96.
func TestE2EProcessIsPerMonitorDPIAware(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	var awareness int
	h.onMain(func() {
		ctx, _, _ := e2eGetThreadDpiAwarenessContext.Call()
		aw, _, _ := e2eGetAwarenessFromDpiAwarenessCx.Call(ctx)
		awareness = int(int32(aw))
	})
	if awareness != e2eDPIAwarenessPerMonitor {
		t.Fatalf("UI thread DPI awareness = %d, want %d (per-monitor)", awareness, e2eDPIAwarenessPerMonitor)
	}
}

// Regression: WM_DPICHANGED fell through to DefWindowProc, which does not apply the
// suggested rect, so a window dragged to a monitor with another scale kept its old
// physical size (content and chrome mis-scaled).
func TestE2EDPIChangedAppliesSuggestedRect(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "dpi", e2eBlankHTML, core.WindowOptions{})
	hwnd := w.HWND()
	want := RECT{Left: 120, Top: 140, Right: 120 + 731, Bottom: 140 + 517}
	var got RECT
	h.onMain(func() {
		suggested := want
		_, _, _ = e2eSendMessageW.Call(hwnd, e2eWMDPIChanged, uintptr(144<<16|144), uintptr(unsafe.Pointer(&suggested)))
		_, _, _ = e2eGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&got)))
	})
	if got != want {
		t.Fatalf("window rect after WM_DPICHANGED = %+v, want suggested %+v", got, want)
	}
}

// Regression: WM_SETFOCUS on the parent HWND was never forwarded with
// ICoreWebView2Controller::MoveFocus, so after the window was (re)activated the
// keyboard went to the empty parent instead of the page.
func TestE2EParentFocusMovesIntoWebView(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "focus", e2eBlankHTML, core.WindowOptions{})
	hwnd := w.HWND()

	focusState := func() (focus uintptr, inWebView bool) {
		h.onMain(func() {
			focus, _, _ = e2eGetFocus.Call()
			if focus != 0 && focus != hwnd {
				r, _, _ := e2eIsChild.Call(hwnd, focus)
				inWebView = r != 0
			}
		})
		return focus, inWebView
	}

	// Give the parent focus the way activation does, then expect WebView2 to own it.
	h.onMain(func() {
		_, _, _ = e2eSetForegroundWindow.Call(hwnd)
		_, _, _ = e2eSetFocus.Call(hwnd)
	})
	deadline := time.Now().Add(10 * time.Second)
	var focus uintptr
	var ok bool
	for time.Now().Before(deadline) {
		if focus, ok = focusState(); ok {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("keyboard focus = %#x after the parent %#x got WM_SETFOCUS, want a WebView2 child window", focus, hwnd)
}

// Regression: the WebView2 status bar (hovered-link URL overlay) was left enabled.
func TestE2EStatusBarDisabled(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "status", e2eBlankHTML, core.WindowOptions{})
	var enabled bool
	var err error
	h.onMain(func() {
		w.mu.Lock()
		wv := w.webView
		w.mu.Unlock()
		settings, sErr := wv.GetSettings()
		if sErr != nil {
			err = sErr
			return
		}
		defer settings.Release()
		vtbl := *(*[21]uintptr)(unsafe.Pointer(settings.Vtbl))
		var v int32
		r1, _, _ := syswin32.ComSyscall(vtbl[e2eSettingsGetStatusBarIdx], uintptr(unsafe.Pointer(settings)), uintptr(unsafe.Pointer(&v)))
		if int32(r1) < 0 {
			err = syscall.Errno(r1)
			return
		}
		enabled = v != 0
	})
	if err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("IsStatusBarEnabled = true, want false")
	}
}

// Geometry contract (shared with the other backends, tao semantics): creation
// options are logical, every getter/setter int is physical, positions are top-left
// screen coordinates, and get -> set round-trips are stable.
func TestE2EWindowGeometryIsPhysicalAndRoundTrips(t *testing.T) {
	guitest.Require(t)
	h := startE2EApp(t)
	w := h.openWindow(t, "size", e2eBlankHTML, core.WindowOptions{Width: 500, Height: 340, MinWidth: 200, MinHeight: 150})
	scale := w.ScaleFactor()
	phys := func(v int) int { return int(float64(v)*scale + 0.5) }

	if gotW, gotH := w.InnerSize(); gotW != phys(500) || gotH != phys(340) {
		t.Fatalf("InnerSize = %dx%d, want %dx%d physical for 500x340 logical at scale %.2f", gotW, gotH, phys(500), phys(340), scale)
	}

	w.SetSize(420, 300)
	waitFor(t, 5*time.Second, "SetSize applied as physical inner size", func() bool {
		cw, ch := w.InnerSize()
		return cw == 420 && ch == 300
	})
	ow, oh := w.OuterSize()
	if ow <= 420 || oh <= 300 {
		t.Fatalf("OuterSize = %dx%d, want larger than the 420x300 inner size (frame)", ow, oh)
	}

	// Outer position round-trip.
	if err := w.SetPosition(137, 91); err != nil {
		t.Fatal(err)
	}
	ox, oy := w.OuterPosition()
	if ox != 137 || oy != 91 {
		t.Fatalf("OuterPosition = (%d,%d), want (137,91)", ox, oy)
	}
	if err := w.SetPosition(ox, oy); err != nil {
		t.Fatal(err)
	}
	if x2, y2 := w.OuterPosition(); x2 != ox || y2 != oy {
		t.Fatalf("OuterPosition drifted after get->set: (%d,%d) -> (%d,%d)", ox, oy, x2, y2)
	}
	ix, iy := w.InnerPosition()
	if ix <= ox || iy <= oy {
		t.Fatalf("InnerPosition (%d,%d) must lie inside the outer rect at (%d,%d)", ix, iy, ox, oy)
	}

	// Inner size round-trip.
	iw, ih := w.InnerSize()
	w.SetSize(iw, ih)
	time.Sleep(200 * time.Millisecond)
	if iw2, ih2 := w.InnerSize(); iw2 != iw || ih2 != ih {
		t.Fatalf("InnerSize drifted after get->set: %dx%d -> %dx%d", iw, ih, iw2, ih2)
	}

	// Min size is a physical inner size. It limits what the user can drag the window
	// to; as in Tauri on Windows, SetSize goes below it.
	if err := w.SetMinSize(360, 260); err != nil {
		t.Fatal(err)
	}
	var mmi MINMAXINFO
	h.onMain(func() {
		_, _, _ = syswin32.ProcSendMessageW.Call(w.HWND(), WM_GETMINMAXINFO, 0, uintptr(unsafe.Pointer(&mmi)))
	})
	if wantW, wantH := 360+ow-420, 260+oh-300; int(mmi.MinTrackSize.X) != wantW || int(mmi.MinTrackSize.Y) != wantH {
		t.Fatalf("smallest size the user can drag to = %v, want %dx%d (360x260 plus the frame)", mmi.MinTrackSize, wantW, wantH)
	}
	w.SetSize(200, 150)
	waitFor(t, 5*time.Second, "SetSize below the minimum", func() bool {
		cw, ch := w.InnerSize()
		return cw == 200 && ch == 150
	})
}
