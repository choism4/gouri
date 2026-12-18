package windows

import (
	"math"
	"testing"
	"unsafe"
)

func TestParseWMSize(t *testing.T) {
	// 1280x720 packed in lParam (width=loword, height=hiword)
	lParam := uintptr(1280) | (uintptr(720) << 16)
	w, h, emit := ParseWMSize(0, lParam)
	if !emit || w != 1280 || h != 720 {
		t.Fatalf("ParseWMSize(0, 1280x720) = (%d, %d, %v), want (1280, 720, true)", w, h, emit)
	}

	// Minimized should not emit resize
	_, _, emit = ParseWMSize(SIZE_MINIMIZED, lParam)
	if emit {
		t.Fatalf("ParseWMSize(SIZE_MINIMIZED) emit = true, want false")
	}

	// Zero dimension should not emit resize
	_, _, emit = ParseWMSize(0, 0)
	if emit {
		t.Fatalf("ParseWMSize(0, 0) emit = true, want false")
	}
}

func TestParseWMMove(t *testing.T) {
	// Signed coordinates including negative multi-monitor coordinates (-120, 48)
	negX := int16(-120)
	posY := int16(48)
	xBits := uint16(negX)
	yBits := uint16(posY)
	lParam := uintptr(xBits) | (uintptr(yBits) << 16)
	x, y := ParseWMMove(lParam)
	if x != -120 || y != 48 {
		t.Fatalf("ParseWMMove(-120, 48) = (%d, %d), want (-120, 48)", x, y)
	}
}

func TestComputeChromeStyle(t *testing.T) {
	style := uint32(WS_OVERLAPPEDWINDOW)
	all := WindowChrome{Decorated: true, Resizable: true, Maximizable: true, Minimizable: true}
	if got := ComputeChromeStyle(style, all); got&WS_OVERLAPPEDWINDOW != WS_OVERLAPPEDWINDOW || got&WS_POPUP != 0 {
		t.Fatalf("all flags: got 0x%x, want WS_OVERLAPPEDWINDOW", got)
	}

	// Like tao, resizable only owns the sizing border: a fixed-size window
	// keeps its maximize box until maximizable is cleared.
	fixed := all
	fixed.Resizable = false
	got := ComputeChromeStyle(style, fixed)
	if got&WS_THICKFRAME != 0 || got&WS_MAXIMIZEBOX == 0 {
		t.Fatalf("resizable=false: got 0x%x, want no WS_THICKFRAME and WS_MAXIMIZEBOX kept", got)
	}

	noMax := all
	noMax.Maximizable = false
	if got := ComputeChromeStyle(style, noMax); got&WS_MAXIMIZEBOX != 0 || got&WS_THICKFRAME == 0 || got&WS_MINIMIZEBOX == 0 {
		t.Fatalf("maximizable=false: got 0x%x, want only WS_MAXIMIZEBOX cleared", got)
	}
	noMin := all
	noMin.Minimizable = false
	if got := ComputeChromeStyle(style, noMin); got&WS_MINIMIZEBOX != 0 || got&WS_MAXIMIZEBOX == 0 {
		t.Fatalf("minimizable=false: got 0x%x, want only WS_MINIMIZEBOX cleared", got)
	}

	borderless := ComputeChromeStyle(style|WS_VISIBLE|WS_POPUP, WindowChrome{Decorated: false, Resizable: true, Maximizable: true, Minimizable: true})
	if borderless&WS_OVERLAPPEDWINDOW != WS_OVERLAPPEDWINDOW || borderless&WS_POPUP != 0 || borderless&WS_VISIBLE == 0 {
		t.Fatalf("undecorated resizable: got 0x%x, want WS_OVERLAPPEDWINDOW without WS_POPUP", borderless)
	}
	borderlessFixed := ComputeChromeStyle(style|WS_POPUP, WindowChrome{Decorated: false, Resizable: false, Maximizable: false, Minimizable: true})
	if borderlessFixed&(WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX) != (WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX) ||
		borderlessFixed&(WS_THICKFRAME|WS_MAXIMIZEBOX|WS_POPUP) != 0 {
		t.Fatalf("undecorated fixed: got 0x%x, want caption+sysmenu+minimizebox without thickframe/maximizebox/popup", borderlessFixed)
	}
	if back := ComputeChromeStyle(borderless, all); back&WS_POPUP != 0 || back&WS_OVERLAPPEDWINDOW != WS_OVERLAPPEDWINDOW {
		t.Fatalf("redecorated: got 0x%x, want WS_OVERLAPPEDWINDOW without WS_POPUP", back)
	}
}

func TestAdjustMaximizedUndecoratedRect(t *testing.T) {
	work := RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	got := AdjustMaximizedUndecoratedRect(work, AutoHideTaskbarEdges{})
	if got != work {
		t.Fatalf("no auto-hide: got %+v, want %+v", got, work)
	}

	// Secondary monitor with negative left coordinate and bottom auto-hide taskbar.
	sec := RECT{Left: -1920, Top: 0, Right: 0, Bottom: 1080}
	got = AdjustMaximizedUndecoratedRect(sec, AutoHideTaskbarEdges{Bottom: true})
	want := RECT{Left: -1920, Top: 0, Right: 0, Bottom: 1079}
	if got != want {
		t.Fatalf("bottom auto-hide: got %+v, want %+v", got, want)
	}

	got = AdjustMaximizedUndecoratedRect(work, AutoHideTaskbarEdges{Left: true, Top: true, Right: true, Bottom: true})
	want = RECT{Left: 1, Top: 1, Right: 1919, Bottom: 1039}
	if got != want {
		t.Fatalf("all edges auto-hide: got %+v, want %+v", got, want)
	}

	// Degenerate 1x1 rect must not invert.
	tiny := RECT{Left: 10, Top: 20, Right: 11, Bottom: 21}
	got = AdjustMaximizedUndecoratedRect(tiny, AutoHideTaskbarEdges{Left: true, Top: true, Right: true, Bottom: true})
	if got != tiny {
		t.Fatalf("tiny rect: got %+v, want %+v", got, tiny)
	}
}

func TestHitTestUndecoratedBorder(t *testing.T) {
	rc := RECT{Left: 100, Top: 200, Right: 900, Bottom: 800}
	const bx, by int32 = 8, 8

	cases := []struct {
		name    string
		cx, cy  int32
		wantHit uintptr
		wantOK  bool
	}{
		{"top-left", 100, 200, HTTOPLEFT, true},
		{"top-left-inner", 107, 207, HTTOPLEFT, true},
		{"top", 500, 204, HTTOP, true},
		{"top-right", 895, 202, HTTOPRIGHT, true},
		{"left", 103, 500, HTLEFT, true},
		{"right", 899, 500, HTRIGHT, true},
		{"bottom-left", 102, 796, HTBOTTOMLEFT, true},
		{"bottom", 500, 795, HTBOTTOM, true},
		{"bottom-right", 898, 799, HTBOTTOMRIGHT, true},
		{"interior-center", 500, 500, 0, false},
		{"interior-just-inside-top-left", 108, 208, 0, false},
		{"interior-just-inside-bottom-right", 891, 791, 0, false},
		{"outside-left", 99, 500, 0, false},
		{"outside-right", 900, 500, 0, false},
		{"outside-top", 500, 199, 0, false},
		{"outside-bottom", 500, 800, 0, false},
	}
	for _, tc := range cases {
		hit, ok := HitTestUndecoratedBorder(rc, tc.cx, tc.cy, bx, by)
		if ok != tc.wantOK || hit != tc.wantHit {
			t.Errorf("%s (%d,%d): got (%d, %v), want (%d, %v)", tc.name, tc.cx, tc.cy, hit, ok, tc.wantHit, tc.wantOK)
		}
	}

	if hit, ok := HitTestUndecoratedBorder(rc, 100, 200, 0, 0); ok || hit != 0 {
		t.Fatalf("zero border: got (%d, %v), want (0, false)", hit, ok)
	}
}

func TestComputeCenteredPosition(t *testing.T) {
	x, y := ComputeCenteredPosition(100, 50, 2020, 1130, 800, 600)
	// work area is 1920x1080 starting at (100, 50)
	// center offset: (1920-800)/2 = 560 -> 660; (1080-600)/2 = 240 -> 290
	if x != 660 || y != 290 {
		t.Fatalf("ComputeCenteredPosition = (%d, %d), want (660, 290)", x, y)
	}
}

func TestNormalizeWindowThemeAndScaleFactor(t *testing.T) {
	val, norm, err := NormalizeWindowTheme("DARK")
	if err != nil || val != 1 || norm != "dark" {
		t.Fatalf("NormalizeWindowTheme(DARK) = (%d, %q, %v)", val, norm, err)
	}
	val, norm, err = NormalizeWindowTheme("light")
	if err != nil || val != 0 || norm != "light" {
		t.Fatalf("NormalizeWindowTheme(light) = (%d, %q, %v)", val, norm, err)
	}

	// Auto / empty / system theme resolves against the OS dark mode helper.
	for _, autoName := range []string{"", "  ", "auto", "AUTO", "system", "System"} {
		val, norm, err = ResolveWindowTheme(autoName, func() bool { return true })
		if err != nil || val != 1 || norm != "" {
			t.Fatalf("ResolveWindowTheme(%q, dark=true) = (%d, %q, %v), want (1, \"\", nil)", autoName, val, norm, err)
		}
		val, norm, err = ResolveWindowTheme(autoName, func() bool { return false })
		if err != nil || val != 0 || norm != "" {
			t.Fatalf("ResolveWindowTheme(%q, dark=false) = (%d, %q, %v), want (0, \"\", nil)", autoName, val, norm, err)
		}
	}

	// Verify NormalizeWindowTheme delegates to querySystemDarkMode for auto themes.
	origQuery := querySystemDarkMode
	defer func() { querySystemDarkMode = origQuery }()
	querySystemDarkMode = func() bool { return true }
	if val, norm, err := NormalizeWindowTheme(""); err != nil || val != 1 || norm != "" {
		t.Fatalf("NormalizeWindowTheme('') with dark OS = (%d, %q, %v), want (1, \"\", nil)", val, norm, err)
	}
	querySystemDarkMode = func() bool { return false }
	if val, norm, err := NormalizeWindowTheme(""); err != nil || val != 0 || norm != "" {
		t.Fatalf("NormalizeWindowTheme('') with light OS = (%d, %q, %v), want (0, \"\", nil)", val, norm, err)
	}

	if _, _, err := NormalizeWindowTheme("sepia"); err == nil {
		t.Fatalf("expected error for invalid theme")
	}

	if !IsThemeSettingChange("ImmersiveColorSet") || !IsThemeSettingChange("immersivecolorset") {
		t.Fatalf("IsThemeSettingChange should match ImmersiveColorSet case-insensitively")
	}
	if IsThemeSettingChange("Environment") || IsThemeSettingChange("") {
		t.Fatalf("IsThemeSettingChange matched unrelated setting")
	}

	if got := ScaleFactorFromDPI(0); got != 1.0 {
		t.Fatalf("ScaleFactorFromDPI(0) = %v, want 1.0", got)
	}
	if got := ScaleFactorFromDPI(144); got != 1.5 {
		t.Fatalf("ScaleFactorFromDPI(144) = %v, want 1.5", got)
	}
	if got := unsafe.Sizeof(MONITORINFO{}); got != 40 {
		t.Fatalf("sizeof(MONITORINFO) = %d, want 40", got)
	}
	if got := unsafe.Sizeof(MARGINS{}); got != 16 {
		t.Fatalf("sizeof(MARGINS) = %d, want 16", got)
	}
	ptrSize := unsafe.Sizeof(uintptr(0))
	if got, want := unsafe.Sizeof(NCCALCSIZE_PARAMS{}), uintptr(48)+ptrSize; got != want {
		t.Fatalf("sizeof(NCCALCSIZE_PARAMS) = %d, want %d", got, want)
	}
	if ptrSize == 8 {
		if got := unsafe.Sizeof(APPBARDATA{}); got != 48 {
			t.Fatalf("sizeof(APPBARDATA) = %d, want 48", got)
		}
	}
}

func TestBackgroundColorAndEraseHelpers(t *testing.T) {
	c, err := WebView2ColorFromRGBA(0.08, 0.5, 1.0, 1.0)
	if err != nil {
		t.Fatalf("WebView2ColorFromRGBA valid error: %v", err)
	}
	if c.R != 20 || c.G != 128 || c.B != 255 || c.A != 255 {
		t.Fatalf("WebView2ColorFromRGBA = %+v, want {A:255 R:20 G:128 B:255}", c)
	}
	clamped, err := WebView2ColorFromRGBA(-0.5, 2.0, 0.0, 0.0)
	if err != nil || clamped.R != 0 || clamped.G != 255 || clamped.B != 0 || clamped.A != 0 {
		t.Fatalf("clamped = (%+v, %v)", clamped, err)
	}
	if _, err := WebView2ColorFromRGBA(math.NaN(), 0, 0, 1); err == nil {
		t.Fatalf("expected error for NaN channel")
	}
	if _, err := WebView2ColorFromRGBA(0, math.Inf(1), 0, 1); err == nil {
		t.Fatalf("expected error for Inf channel")
	}

	if got := ColorRefFromRGB(0x12, 0x34, 0x56); got != 0x00563412 {
		t.Fatalf("ColorRefFromRGB = 0x%08x, want 0x00563412", got)
	}

	// Transparent window without custom color skips GDI fill.
	if _, paint := ResolveEraseBackground(true, false, COREWEBVIEW2_COLOR{}, true); paint {
		t.Fatalf("transparent without custom color should not paint")
	}
	// Custom transparent (A=0) skips GDI fill.
	if _, paint := ResolveEraseBackground(false, true, COREWEBVIEW2_COLOR{A: 0, R: 10, G: 20, B: 30}, true); paint {
		t.Fatalf("custom alpha=0 should not paint")
	}
	// Custom opaque color paints exact BGR COLORREF even on transparent windows.
	if cr, paint := ResolveEraseBackground(true, true, COREWEBVIEW2_COLOR{A: 255, R: 0x14, G: 0x15, B: 0x16}, false); !paint || cr != 0x00161514 {
		t.Fatalf("custom opaque = (0x%08x, %v), want (0x00161514, true)", cr, paint)
	}
	// Dark mode default avoids white flash.
	if cr, paint := ResolveEraseBackground(false, false, COREWEBVIEW2_COLOR{}, true); !paint || cr != defaultDarkBackdropRGB {
		t.Fatalf("dark default = (0x%08x, %v), want (0x%08x, true)", cr, paint, defaultDarkBackdropRGB)
	}
	// Light mode default uses light backdrop.
	if cr, paint := ResolveEraseBackground(false, false, COREWEBVIEW2_COLOR{}, false); !paint || cr != defaultLightBackdropRGB {
		t.Fatalf("light default = (0x%08x, %v), want (0x%08x, true)", cr, paint, defaultLightBackdropRGB)
	}
}

func TestCallBoolCallbackSafeRecoversPanic(t *testing.T) {
	got := callBoolCallbackSafe(nil, "test_panic", true, func() bool {
		panic("boom")
	})
	if !got {
		t.Fatalf("callBoolCallbackSafe did not return fallback on panic")
	}
	got = callBoolCallbackSafe(nil, "test_ok", true, func() bool {
		return false
	})
	if got {
		t.Fatalf("callBoolCallbackSafe = true, want false")
	}
}
