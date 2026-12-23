// Tests written for the Go translation; upstream has no unit tests for util.rs.

package windows

import (
	"errors"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
)

type utilFake struct {
	fakeUser32
	winRect       RECT
	winRectOK     bool
	cliRect       RECT
	cliRectOK     bool
	style         uint32
	exStyle       uint32
	menu          HMENU
	dpiForWin     uint32
	dpiForWinSup  bool
	adjForDPISup  bool
	adjForDPIOK   bool
	adjOK         bool
	adjDelta      RECT // added to rect during AdjustWindowRectEx*
	sysMetrics    map[int32]int32
	sysMetricsDPI map[int32]int32
	sysDPI        bool
	buildVer      uint32
	visible       bool
	placementOK   bool
}

func installUtilFake(t *testing.T) *utilFake {
	t.Helper()
	f := &utilFake{
		winRect:       RECT{10, 20, 826, 659},
		winRectOK:     true,
		cliRect:       RECT{0, 0, 800, 600},
		cliRectOK:     true,
		style:         WS_OVERLAPPEDWINDOW,
		exStyle:       WS_EX_WINDOWEDGE,
		dpiForWin:     96,
		dpiForWinSup:  true,
		adjForDPISup:  true,
		adjForDPIOK:   true,
		adjOK:         true,
		adjDelta:      RECT{-8, -31, 8, 8},
		sysMetrics:    map[int32]int32{SM_CXSIZEFRAME: 4, SM_CXPADDEDBORDER: 4},
		sysMetricsDPI: map[int32]int32{SM_CXSIZEFRAME: 6, SM_CXPADDEDBORDER: 6},
		sysDPI:        true,
		buildVer:      19045,
		placementOK:   true,
	}
	old := sys
	sys = f
	winVersionOnce = sync.Once{}
	winVersionBuild = 0
	t.Cleanup(func() {
		sys = old
		winVersionOnce = sync.Once{}
		winVersionBuild = 0
	})
	return f
}

func (f *utilFake) GetWindowRect(HWND) (RECT, bool) { return f.winRect, f.winRectOK }
func (f *utilFake) GetClientRect(HWND) (RECT, bool) { return f.cliRect, f.cliRectOK }
func (f *utilFake) GetWindowLong(_ HWND, idx int32) uint32 {
	if idx == GWL_STYLE {
		return f.style
	}
	return f.exStyle
}
func (f *utilFake) GetMenu(HWND) HMENU { return f.menu }
func (f *utilFake) GetDpiForWindow(HWND) (uint32, bool) {
	f.log("GetDpiForWindow")
	return f.dpiForWin, f.dpiForWinSup
}
func (f *utilFake) HasAdjustWindowRectExForDPI() bool { return f.adjForDPISup }
func (f *utilFake) AdjustWindowRectExForDPI(r RECT, style uint32, menu bool, ex uint32, dpi uint32) (RECT, bool) {
	f.log("AdjDPI(style=%#x,menu=%v,ex=%#x,dpi=%d)", style, menu, ex, dpi)
	if !f.adjForDPIOK {
		return r, false
	}
	return RECT{r.Left + f.adjDelta.Left, r.Top + f.adjDelta.Top, r.Right + f.adjDelta.Right, r.Bottom + f.adjDelta.Bottom}, true
}
func (f *utilFake) AdjustWindowRectEx(r RECT, style uint32, menu bool, ex uint32) (RECT, error) {
	f.log("AdjEx(style=%#x,menu=%v,ex=%#x)", style, menu, ex)
	if !f.adjOK {
		return r, errors.New("adjust failed")
	}
	return RECT{r.Left + f.adjDelta.Left, r.Top + f.adjDelta.Top, r.Right + f.adjDelta.Right, r.Bottom + f.adjDelta.Bottom}, nil
}
func (f *utilFake) GetSystemMetrics(i int32) int32 { return f.sysMetrics[i] }
func (f *utilFake) GetSystemMetricsForDPI(i int32, _ uint32) (int32, bool) {
	if !f.sysDPI {
		return 0, false
	}
	return f.sysMetricsDPI[i], true
}
func (f *utilFake) GetWindowsBuildVersion() uint32 { return f.buildVer }
func (f *utilFake) IsWindowVisible(HWND) bool      { return f.visible }
func (f *utilFake) GetWindowPlacement(HWND) (WINDOWPLACEMENT, bool) {
	return f.placement, f.placementOK
}
func (f *utilFake) SetWindowPos(_ HWND, _ HWND, x, y, cx, cy int32, flags uint32) {
	f.log("SetWindowPos(%d,%d,%dx%d,%#x)", x, y, cx, cy, flags)
}
func (f *utilFake) InvalidateRgn(HWND) { f.log("InvalidateRgn") }

func stillOpen() bool { return true }

func TestUtilWideAndMacros(t *testing.T) {
	w := encodeWide("Hi!")
	if len(w) != 4 || w[3] != 0 || wcharToString(w[:3]) != "Hi!" {
		t.Fatalf("encodeWide/wcharToString mismatch: %v", w)
	}
	if loword(0x12345678) != 0x5678 || hiword(0x12345678) != 0x1234 {
		t.Fatal("loword/hiword mismatch")
	}
	lp := makeLParam(-10, 25)
	if getXLParam(lp) != -10 || getYLParam(lp) != 25 {
		t.Fatalf("lparam roundtrip got (%d,%d)", getXLParam(lp), getYLParam(lp))
	}
	if rgb(0x11, 0x22, 0x33) != 0x00332211 {
		t.Fatalf("rgb = %#x", rgb(0x11, 0x22, 0x33))
	}
	if absI32(-42) != 42 || absI32(42) != 42 {
		t.Fatal("absI32 mismatch")
	}
}

func TestUtilAdjustWindowRectAndSetInnerSizePhysical(t *testing.T) {
	f := installUtilFake(t)

	// Undecorated strips WS_CAPTION and WS_SIZEBOX.
	f.menu = 1
	_, ok := adjustWindowRect(testWindow, RECT{0, 0, 800, 600}, false)
	if !ok {
		t.Fatal("expected ok")
	}
	wantStyle := WS_OVERLAPPEDWINDOW &^ (WS_CAPTION | WS_SIZEBOX)
	wantCalls(t, "undecorated AdjDPI", f.take(), "GetDpiForWindow", "AdjDPI(style=0xb0000,menu=true,ex=0x100,dpi=96)")
	if wantStyle != 0xB0000 {
		t.Fatalf("sanity check wantStyle=%#x", wantStyle)
	}

	// AdjustWindowRectExForDPI failure does NOT fall back to AdjustWindowRectEx.
	f.adjForDPIOK = false
	if _, ok := adjustWindowRect(testWindow, RECT{0, 0, 800, 600}, true); ok {
		t.Fatal("expected failure when AdjustWindowRectExForDPI fails")
	}
	wantCalls(t, "AdjDPI fail no fallback", f.take(), "GetDpiForWindow", "AdjDPI(style=0xcf0000,menu=true,ex=0x100,dpi=96)")

	// Falls back to AdjustWindowRectEx when AdjustWindowRectExForDPI unsupported.
	f.adjForDPISup = false
	f.menu = 0
	s := adjustSize(testWindow, tao.PhysicalSize{Width: 800, Height: 600}, true)
	if s != (tao.PhysicalSize{Width: 816, Height: 639}) {
		t.Fatalf("adjustSize = %v", s)
	}
	wantCalls(t, "AdjEx fallback", f.take(),
		"AdjEx(style=0xcf0000,menu=false,ex=0x100)",
	)

	// adjustSize falls back to original size when adjustWindowRect fails.
	f.adjOK = false
	if got := adjustSize(testWindow, tao.PhysicalSize{Width: 800, Height: 600}, true); got != (tao.PhysicalSize{Width: 800, Height: 600}) {
		t.Fatalf("adjustSize failure fallback = %v", got)
	}

	// setInnerSizePhysical returns error on failure, and sends SWP_NOREPOSITION + InvalidateRgn on success.
	if err := setInnerSizePhysical(testWindow, 800, 600, true, stillOpen); err == nil {
		t.Fatal("expected error from setInnerSizePhysical")
	}
	f.take()
	f.adjOK = true
	if err := setInnerSizePhysical(testWindow, 800, 600, true, stillOpen); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, "setInnerSizePhysical", f.take(),
		"AdjEx(style=0xcf0000,menu=false,ex=0x100)",
		"SetWindowPos(0,0,816x639,0x4216)",
		"InvalidateRgn",
	)
}

// The DPI of the window is only asked for when both functions exist.
func TestAdjustWindowRectWithoutGetDpiForWindow(t *testing.T) {
	f := installUtilFake(t)
	f.dpiForWinSup = false
	if _, ok := adjustWindowRect(testWindow, RECT{0, 0, 800, 600}, true); !ok {
		t.Fatal("no result")
	}
	wantCalls(t, "calls", f.take(), "GetDpiForWindow", "AdjEx(style=0xcf0000,menu=false,ex=0x100)")
}

func TestUtilInsetsAndSizeOffsets(t *testing.T) {
	// Windows 10: top inset = 0.
	f := installUtilFake(t)
	f.buildVer = 19045
	in10 := calculateInsetsForDPI(144)
	if in10 != (RECT{12, 0, 12, 12}) {
		t.Fatalf("Win10 insets = %v, want {12 0 12 12}", in10)
	}

	// Windows 11: top inset = round(float32(dpi) / 96.0).
	f2 := installUtilFake(t)
	f2.buildVer = 22621
	if in := calculateInsetsForDPI(96); in.Top != 1 {
		t.Fatalf("Win11 96 dpi top = %d, want 1", in.Top)
	}
	if in := calculateInsetsForDPI(144); in.Top != 2 {
		t.Fatalf("Win11 144 dpi top = %d, want 2", in.Top)
	}
	if in := calculateInsetsForDPI(120); in.Top != 1 {
		t.Fatalf("Win11 120 dpi top = %d, want 1", in.Top)
	}
	// Fallback GetSystemMetrics when GetSystemMetricsForDPI unsupported.
	f2.sysDPI = false
	if ft := getFrameThickness(96); ft != 8 {
		t.Fatalf("fallback frameThickness = %d, want 8", ft)
	}

	// calculateWindowInsets uses HwndDPI.
	inWin, err := calculateWindowInsets(testWindow)
	if err != nil || inWin != (RECT{8, 1, 8, 8}) {
		t.Fatalf("calculateWindowInsets = (%v, %v)", inWin, err)
	}

	// windowSizeOffsets ok and failures.
	ox, oy, err := windowSizeOffsets(testWindow)
	if err != nil || ox != 16 || oy != 39 {
		t.Fatalf("windowSizeOffsets = (%d,%d,%v), want (16,39,nil)", ox, oy, err)
	}
	f2.cliRectOK = false
	if _, _, err := windowSizeOffsets(testWindow); err == nil {
		t.Fatal("expected error when GetClientRect fails")
	}
	f2.cliRectOK, f2.winRectOK = true, false
	if _, _, err := windowSizeOffsets(testWindow); err == nil {
		t.Fatal("expected error when GetWindowRect fails")
	}

	// isVisible / isMaximized.
	f2.visible = true
	if !isVisible(testWindow) {
		t.Fatal("expected visible=true")
	}
	f2.placement.ShowCmd = uint32(SW_MAXIMIZE)
	if m, err := isMaximized(testWindow); err != nil || !m {
		t.Fatalf("isMaximized = (%v,%v)", m, err)
	}
	f2.placementOK = false
	if _, err := isMaximized(testWindow); err == nil {
		t.Fatal("expected error when GetWindowPlacement fails")
	}
}
