package windows

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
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

func TestNormalizeAppUserModelID(t *testing.T) {
	if got := NormalizeAppUserModelID(""); got != "" {
		t.Fatalf("NormalizeAppUserModelID(\"\") = %q, want empty", got)
	}
	if got := NormalizeAppUserModelID("   \t\n  "); got != "" {
		t.Fatalf("NormalizeAppUserModelID(whitespace) = %q, want empty", got)
	}
	if got := NormalizeAppUserModelID("  com.example.desktop-app  "); got != "com.example.desktop-app" {
		t.Fatalf("NormalizeAppUserModelID = %q, want com.example.desktop-app", got)
	}
}

func TestValidateAndBuildWin32IconBuffers(t *testing.T) {
	// 2x2 image: pixel (0,0) opaque red, (1,0) transparent, (0,1) green, (1,1) semi-transparent blue
	rgba := []byte{
		0xFF, 0x00, 0x00, 0xFF, // (0,0) R=255,G=0,B=0,A=255
		0x11, 0x22, 0x33, 0x00, // (1,0) A=0 -> mask bit set
		0x00, 0xEE, 0x10, 0xFF, // (0,1)
		0x10, 0x20, 0xFE, 0x80, // (1,1)
	}
	colorBits, andMask, err := BuildWin32IconBuffers(rgba, 2, 2)
	if err != nil {
		t.Fatalf("BuildWin32IconBuffers() error: %v", err)
	}
	if len(colorBits) != len(rgba) {
		t.Fatalf("colorBits len = %d, want %d", len(colorBits), len(rgba))
	}
	// Pixel (0,0): B=0, G=0, R=255, A=255
	if colorBits[0] != 0x00 || colorBits[1] != 0x00 || colorBits[2] != 0xFF || colorBits[3] != 0xFF {
		t.Fatalf("pixel (0,0) = %x, want 0000ffff", colorBits[0:4])
	}
	// Pixel (1,1): B=0xFE, G=0x20, R=0x10, A=0x80
	if colorBits[12] != 0xFE || colorBits[13] != 0x20 || colorBits[14] != 0x10 || colorBits[15] != 0x80 {
		t.Fatalf("pixel (1,1) = %x, want fe201080", colorBits[12:16])
	}
	// Row 0 stride is 2 bytes (WORD-aligned): bit 0 (x=0) clear, bit 1 (x=1) set -> 0x40.
	if len(andMask) != 4 || andMask[0] != 0x40 || andMask[2] != 0x00 {
		t.Fatalf("andMask = %x, want 40000000", andMask)
	}

	if _, _, err := BuildWin32IconBuffers(rgba, 0, 2); err == nil {
		t.Fatalf("expected error for zero width")
	}
	if _, _, err := BuildWin32IconBuffers(rgba[:12], 2, 2); err == nil {
		t.Fatalf("expected error for truncated RGBA buffer")
	}
}

func TestDecodeIconRGBAAndWMSetIconArgs(t *testing.T) {
	makePNG := func(size int, c color.NRGBA) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	png16 := makePNG(16, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	rgba, w, h, err := DecodeIconRGBA(png16)
	if err != nil {
		t.Fatalf("DecodeIconRGBA(png) error: %v", err)
	}
	if w != 16 || h != 16 || len(rgba) != 16*16*4 {
		t.Fatalf("decoded png = (%dx%d, %d bytes), want 16x16, 1024", w, h, len(rgba))
	}
	if rgba[0] != 10 || rgba[1] != 20 || rgba[2] != 30 || rgba[3] != 255 {
		t.Fatalf("first pixel = %v, want [10 20 30 255]", rgba[:4])
	}

	// Build an ICO container with 16x16 and 32x32 PNG entries; decoder picks largest (32x32).
	png32 := makePNG(32, color.NRGBA{R: 99, G: 88, B: 77, A: 255})
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, [3]uint16{0, 1, 2})
	off1 := uint32(6 + 16*2)
	off2 := off1 + uint32(len(png16))
	ico.Write([]byte{16, 16, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(len(png16)))
	_ = binary.Write(&ico, binary.LittleEndian, off1)
	ico.Write([]byte{32, 32, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(len(png32)))
	_ = binary.Write(&ico, binary.LittleEndian, off2)
	ico.Write(png16)
	ico.Write(png32)

	rgba, w, h, err = DecodeIconRGBA(ico.Bytes())
	if err != nil {
		t.Fatalf("DecodeIconRGBA(ico) error: %v", err)
	}
	if w != 32 || h != 32 || rgba[0] != 99 || rgba[1] != 88 || rgba[2] != 77 {
		t.Fatalf("decoded ico = (%dx%d, first=%v), want 32x32 [99 88 77 255]", w, h, rgba[:4])
	}

	if _, _, _, err := DecodeIconRGBA(nil); err == nil {
		t.Fatalf("DecodeIconRGBA(nil) expected error")
	}
	if _, _, _, err := DecodeIconRGBA([]byte("not-an-image")); err == nil {
		t.Fatalf("DecodeIconRGBA(corrupt) expected error")
	}

	args := WMSetIconArgs(0xCAFE)
	if args[0] != [2]uintptr{ICON_BIG, 0xCAFE} || args[1] != [2]uintptr{ICON_SMALL, 0xCAFE} {
		t.Fatalf("WMSetIconArgs(0xCAFE) = %#v", args)
	}
	clearArgs := WMSetIconArgs(0)
	if clearArgs[0] != [2]uintptr{ICON_BIG, 0} || clearArgs[1] != [2]uintptr{ICON_SMALL, 0} {
		t.Fatalf("WMSetIconArgs(0) = %#v", clearArgs)
	}
}

func TestComputeAndRestoreFullscreenStyle(t *testing.T) {
	maximized := uint32(WS_OVERLAPPEDWINDOW | WS_VISIBLE | WS_CLIPCHILDREN | WS_MAXIMIZE)
	fs := ComputeFullscreenStyle(maximized)
	if fs&WS_POPUP == 0 {
		t.Fatalf("fullscreen style missing WS_POPUP: 0x%08x", fs)
	}
	if fs&WS_MAXIMIZE != 0 {
		t.Fatalf("fullscreen style must strip WS_MAXIMIZE: 0x%08x", fs)
	}
	if fs&WS_OVERLAPPEDWINDOW != 0 {
		t.Fatalf("fullscreen style must strip WS_OVERLAPPEDWINDOW: 0x%08x", fs)
	}
	if fs&WS_VISIBLE == 0 || fs&WS_CLIPCHILDREN == 0 {
		t.Fatalf("fullscreen style lost visibility/clip flags: 0x%08x", fs)
	}

	// Restoring with saved WINDOWPLACEMENT clears WS_MAXIMIZE so SetWindowPlacement re-maximizes cleanly.
	restoredWithWP := RestoreStyleAfterFullscreen(maximized, true)
	if restoredWithWP&WS_MAXIMIZE != 0 {
		t.Fatalf("RestoreStyleAfterFullscreen(true) kept WS_MAXIMIZE: 0x%08x", restoredWithWP)
	}
	if restoredWithWP&WS_OVERLAPPEDWINDOW != WS_OVERLAPPEDWINDOW {
		t.Fatalf("RestoreStyleAfterFullscreen(true) lost chrome bits: 0x%08x", restoredWithWP)
	}

	// Fallback restore without saved WINDOWPLACEMENT preserves savedStyle unchanged.
	if got := RestoreStyleAfterFullscreen(maximized, false); got != maximized {
		t.Fatalf("RestoreStyleAfterFullscreen(false) = 0x%08x, want 0x%08x", got, maximized)
	}
}

func TestWin32FullscreenAndIconStructLayouts(t *testing.T) {
	if sz := unsafe.Sizeof(WINDOWPLACEMENT{}); sz != 44 {
		t.Fatalf("sizeof(WINDOWPLACEMENT) = %d, want 44", sz)
	}
	if sz := unsafe.Sizeof(BITMAPINFOHEADER{}); sz != 40 {
		t.Fatalf("sizeof(BITMAPINFOHEADER) = %d, want 40", sz)
	}
	ptrSize := unsafe.Sizeof(uintptr(0))
	if got := unsafe.Offsetof(ITaskbarList2Vtbl{}.HrInit) / ptrSize; got != 3 {
		t.Fatalf("ITaskbarList2Vtbl.HrInit slot = %d, want 3", got)
	}
	if got := unsafe.Offsetof(ITaskbarList2Vtbl{}.MarkFullscreenWindow) / ptrSize; got != 8 {
		t.Fatalf("ITaskbarList2Vtbl.MarkFullscreenWindow slot = %d, want 8", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2Vtbl{}.AddContainsFullScreenElementChanged) / ptrSize; got != 52 {
		t.Fatalf("AddContainsFullScreenElementChanged slot = %d, want 52", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2Vtbl{}.RemoveContainsFullScreenElementChanged) / ptrSize; got != 53 {
		t.Fatalf("RemoveContainsFullScreenElementChanged slot = %d, want 53", got)
	}
	if got := unsafe.Offsetof(ICoreWebView2Vtbl{}.GetContainsFullScreenElement) / ptrSize; got != 54 {
		t.Fatalf("GetContainsFullScreenElement slot = %d, want 54", got)
	}
	if got := IIDCoreWebView2ContainsFullScreenElementChangedEventHandler.String(); got != "{E45D98B1-AFEF-45BE-8BAF-6C7728867F73}" {
		t.Fatalf("IIDCoreWebView2ContainsFullScreenElementChangedEventHandler = %s", got)
	}
	if got := CLSIDTaskbarList.String(); got != "{56FDF344-FD6D-11D0-958A-006097C9A090}" {
		t.Fatalf("CLSIDTaskbarList = %s", got)
	}
	if got := IIDTaskbarList2.String(); got != "{602D4995-B13A-429B-A66E-1935E44F4317}" {
		t.Fatalf("IIDTaskbarList2 = %s", got)
	}
}
