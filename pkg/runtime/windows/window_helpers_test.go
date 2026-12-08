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

func TestComputeNextResizableAndDecorationsStyle(t *testing.T) {
	style := uint32(WS_OVERLAPPEDWINDOW)
	nonRes := ComputeNextResizableStyle(style, false)
	if nonRes&(WS_THICKFRAME|WS_MAXIMIZEBOX) != 0 {
		t.Fatalf("expected WS_THICKFRAME|WS_MAXIMIZEBOX cleared, got 0x%x", nonRes)
	}
	res := ComputeNextResizableStyle(nonRes, true)
	if res&(WS_THICKFRAME|WS_MAXIMIZEBOX) != (WS_THICKFRAME | WS_MAXIMIZEBOX) {
		t.Fatalf("expected WS_THICKFRAME|WS_MAXIMIZEBOX set, got 0x%x", res)
	}

	borderless := ComputeNextDecorationsStyle(style, false, true)
	if borderless&WS_CAPTION != 0 || borderless&WS_POPUP == 0 {
		t.Fatalf("expected borderless popup style, got 0x%x", borderless)
	}
	decorated := ComputeNextDecorationsStyle(borderless, true, true)
	if decorated&WS_CAPTION == 0 || decorated&WS_POPUP != 0 || decorated&WS_THICKFRAME == 0 {
		t.Fatalf("expected decorated resizable style, got 0x%x", decorated)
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
