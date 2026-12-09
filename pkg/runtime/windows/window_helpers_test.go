package windows

import (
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

	borderless := ComputeChromeStyle(style|WS_VISIBLE, WindowChrome{Resizable: true, Maximizable: true, Minimizable: true})
	if borderless&(WS_CAPTION|WS_THICKFRAME|WS_SYSMENU) != 0 || borderless&WS_POPUP == 0 || borderless&WS_VISIBLE == 0 {
		t.Fatalf("undecorated: got 0x%x, want a visible borderless popup", borderless)
	}
	if back := ComputeChromeStyle(borderless, all); back&WS_POPUP != 0 || back&WS_OVERLAPPEDWINDOW != WS_OVERLAPPEDWINDOW {
		t.Fatalf("redecorated: got 0x%x, want WS_OVERLAPPEDWINDOW without WS_POPUP", back)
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
	val, norm, err = NormalizeWindowTheme("")
	if err != nil || val != 0 || norm != "" {
		t.Fatalf("NormalizeWindowTheme('') = (%d, %q, %v)", val, norm, err)
	}
	if _, _, err := NormalizeWindowTheme("neon"); err == nil {
		t.Fatalf("expected error for invalid theme")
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

func TestComputeFlashInfoMatchesTao(t *testing.T) {
	cases := []struct {
		kind         string
		flags, count uint32
	}{
		{"critical", flashwAll | flashwTimerNoFG, ^uint32(0)},
		{"informational", flashwTray | flashwTimerNoFG, 0},
		{"", flashwStop, 0},
	}
	for _, c := range cases {
		flags, count, err := ComputeFlashInfo(c.kind)
		if err != nil || flags != c.flags || count != c.count {
			t.Fatalf("ComputeFlashInfo(%q) = (%#x, %d, %v), want (%#x, %d)", c.kind, flags, count, err, c.flags, c.count)
		}
	}
	if _, _, err := ComputeFlashInfo("loud"); err == nil {
		t.Fatal("ComputeFlashInfo(unknown) succeeded")
	}
}

func TestCursorResourceMatchesTao(t *testing.T) {
	for _, icon := range []string{
		"default", "crosshair", "hand", "arrow", "move", "text", "wait", "help", "progress",
		"notAllowed", "contextMenu", "cell", "verticalText", "alias", "copy", "noDrop",
		"grab", "grabbing", "allScroll", "zoomIn", "zoomOut",
		"eResize", "nResize", "neResize", "nwResize", "sResize", "seResize", "swResize", "wResize",
		"ewResize", "nsResize", "neswResize", "nwseResize", "colResize", "rowResize",
	} {
		if _, ok := CursorResource(icon); !ok {
			t.Fatalf("CursorResource(%q) has no cursor", icon)
		}
	}
	for icon, want := range map[string]uintptr{
		"hand": idcHand, "grabbing": idcSizeAll, "colResize": idcSizeWE, "swResize": idcSizeNESW,
		"seResize": idcSizeNWSE, "progress": idcAppStarting, "zoomIn": IDC_ARROW,
	} {
		if got, _ := CursorResource(icon); got != want {
			t.Fatalf("CursorResource(%q) = %d, want %d", icon, got, want)
		}
	}
	if _, ok := CursorResource("pointer"); ok {
		t.Fatal("CursorResource accepted a name that is not a Tauri CursorIcon")
	}
}

func TestResizeHitTestMatchesTao(t *testing.T) {
	want := map[string]uintptr{
		"East": htRight, "North": htTop, "NorthEast": htTopRight, "NorthWest": htTopLeft,
		"South": htBottom, "SouthEast": htBottomRight, "SouthWest": htBottomLeft, "West": htLeft,
	}
	for d, ht := range want {
		if got, ok := ResizeHitTest(d); !ok || got != ht {
			t.Fatalf("ResizeHitTest(%q) = %d, %v; want %d", d, got, ok, ht)
		}
	}
	if htBottomRight != 17 || htLeft != 10 {
		t.Fatal("hit-test codes differ from winuser.h")
	}
	if _, ok := ResizeHitTest("Up"); ok {
		t.Fatal("ResizeHitTest accepted an unknown direction")
	}
}

func TestResolveThemeMatchesTao(t *testing.T) {
	cases := []struct {
		explicit string
		light    uint32
		have, hc bool
		want     string
	}{
		{"dark", 1, true, false, "dark"},
		{"light", 0, true, false, "light"},
		{"", 0, true, false, "dark"},
		{"", 1, true, false, "light"},
		{"", 0, false, false, "light"},
		{"", 0, true, true, "light"},
	}
	for _, c := range cases {
		if got := ResolveTheme(c.explicit, c.light, c.have, c.hc); got != c.want {
			t.Fatalf("ResolveTheme(%+v) = %q, want %q", c, got, c.want)
		}
	}
}
