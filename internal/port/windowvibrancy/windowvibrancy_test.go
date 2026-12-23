// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package windowvibrancy

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeWinVib struct {
	ver       WindowsVersion
	hr        uint32
	calls     []string
	lastAttr  uint32
	lastVal   uint32
	lastPol   AccentPolicy
	blurState *bool
}

func (f *fakeWinVib) OSVersion() WindowsVersion { return f.ver }
func (f *fakeWinVib) DwmEnableBlurBehindWindow(_ uintptr, enable bool) {
	f.blurState = &enable
	f.calls = append(f.calls, "DwmEnableBlurBehindWindow")
}
func (f *fakeWinVib) DwmSetWindowAttributeU32(_ uintptr, attr, val uint32) uint32 {
	f.lastAttr, f.lastVal = attr, val
	f.calls = append(f.calls, "DwmSetWindowAttribute")
	return f.hr
}
func (f *fakeWinVib) SetWindowCompositionAttribute(_ uintptr, _ uint32, pol AccentPolicy) {
	f.lastPol = pol
	f.calls = append(f.calls, "SetWindowCompositionAttribute")
}

func TestWindowsVersionBoundaries(t *testing.T) {
	h := RawWindowHandle{Kind: HandleWin32, HWND: 1}
	darkTrue, darkFalse := true, false
	c0 := &Color{R: 0x10, G: 0x20, B: 0x30, A: 0}

	// Non-Win32 handle refused.
	if err := ApplyBlur(&fakeWinVib{}, RawWindowHandle{Kind: HandleOther}, nil); err == nil {
		t.Fatal("expected unsupported platform error")
	}

	// Win7 (6.1) vs non-Win7 (6.2, build < 17763)
	w7 := &fakeWinVib{ver: WindowsVersion{6, 1, 7601}}
	if err := ApplyBlur(w7, h, nil); err != nil || w7.blurState == nil || !*w7.blurState {
		t.Fatalf("Win7 ApplyBlur failed: %v", err)
	}
	if err := ClearBlur(w7, h); err != nil || *w7.blurState {
		t.Fatalf("Win7 ClearBlur failed: %v", err)
	}
	w8 := &fakeWinVib{ver: WindowsVersion{6, 2, 17762}}
	for name, fn := range map[string]func() error{
		"ApplyBlur":    func() error { return ApplyBlur(w8, h, nil) },
		"ClearBlur":    func() error { return ClearBlur(w8, h) },
		"ApplyAcrylic": func() error { return ApplyAcrylic(w8, h, c0) },
		"ClearAcrylic": func() error { return ClearAcrylic(w8, h) },
		"ApplyMica":    func() error { return ApplyMica(w8, h, nil) },
		"ClearMica":    func() error { return ClearMica(w8, h) },
		"ApplyTabbed":  func() error { return ApplyTabbed(w8, h, nil) },
		"ClearTabbed":  func() error { return ClearTabbed(w8, h) },
	} {
		var wvErr *Error
		if err := fn(); !errors.As(err, &wvErr) || wvErr.Kind != ErrUnsupportedPlatformVersion {
			t.Fatalf("build 17762 %s got %v, want UnsupportedPlatformVersion", name, err)
		}
	}

	// Build 17763 (SWCA): acrylic forces A=1 when A=0 and AccentFlags=0!
	w1809 := &fakeWinVib{ver: WindowsVersion{10, 0, 17763}}
	if err := ApplyAcrylic(w1809, h, c0); err != nil {
		t.Fatal(err)
	}
	if w1809.lastPol.AccentState != AccentEnableAcrylicBlur || w1809.lastPol.AccentFlags != 0 || (w1809.lastPol.GradientColor>>24) != 1 {
		t.Fatalf("acrylic SWCA policy = %+v", w1809.lastPol)
	}
	if err := ApplyBlur(w1809, h, c0); err != nil {
		t.Fatal(err)
	}
	if w1809.lastPol.AccentState != AccentEnableBlurBehind || w1809.lastPol.AccentFlags != 2 || (w1809.lastPol.GradientColor>>24) != 0 {
		t.Fatalf("blur SWCA policy = %+v", w1809.lastPol)
	}
	_ = ClearAcrylic(w1809, h)
	if w1809.lastPol.AccentState != AccentDisabled {
		t.Fatal("ClearAcrylic SWCA must send ACCENT_DISABLED")
	}

	// Build 21999 vs 22000 (undocumented Mica)
	if err := ApplyMica(&fakeWinVib{ver: WindowsVersion{10, 0, 21999}}, h, nil); err == nil {
		t.Fatal("21999 must fail ApplyMica")
	}
	w22000 := &fakeWinVib{ver: WindowsVersion{10, 0, 22000}}
	if err := ApplyMica(w22000, h, &darkTrue); err != nil {
		t.Fatal(err)
	}
	if w22000.lastAttr != DwmWAMicaEffect || w22000.lastVal != 1 {
		t.Fatalf("22000 ApplyMica attr=%d val=%d", w22000.lastAttr, w22000.lastVal)
	}
	_ = ClearMica(w22000, h)
	if w22000.lastAttr != DwmWAMicaEffect || w22000.lastVal != 0 {
		t.Fatalf("22000 ClearMica attr=%d val=%d", w22000.lastAttr, w22000.lastVal)
	}

	// Build 22522 vs 22523 (SystemBackdropType)
	if err := ApplyTabbed(&fakeWinVib{ver: WindowsVersion{10, 0, 22522}}, h, nil); err == nil {
		t.Fatal("22522 must fail ApplyTabbed")
	}
	if err := ClearTabbed(&fakeWinVib{ver: WindowsVersion{10, 0, 22522}}, h); err == nil {
		t.Fatal("22522 must fail ClearTabbed")
	}
	w22523 := &fakeWinVib{ver: WindowsVersion{10, 0, 22523}}
	_ = ApplyAcrylic(w22523, h, nil)
	if w22523.lastAttr != DwmWASystemBackdropType || w22523.lastVal != DwmSBTTransientWindow {
		t.Fatalf("22523 ApplyAcrylic got %d/%d", w22523.lastAttr, w22523.lastVal)
	}
	_ = ApplyMica(w22523, h, &darkFalse)
	if w22523.lastAttr != DwmWASystemBackdropType || w22523.lastVal != DwmSBTMainWindow {
		t.Fatalf("22523 ApplyMica got %d/%d", w22523.lastAttr, w22523.lastVal)
	}
	_ = ApplyTabbed(w22523, h, &darkTrue)
	if w22523.lastAttr != DwmWASystemBackdropType || w22523.lastVal != DwmSBTTabbedWindow {
		t.Fatalf("22523 ApplyTabbed got %d/%d", w22523.lastAttr, w22523.lastVal)
	}
	_ = ClearTabbed(w22523, h)
	if w22523.lastAttr != DwmWASystemBackdropType || w22523.lastVal != DwmSBTNone {
		t.Fatalf("22523 ClearTabbed got %d/%d", w22523.lastAttr, w22523.lastVal)
	}

	// HRESULT formatting matches lowercase 0x{:x}.
	wErr := &fakeWinVib{ver: WindowsVersion{10, 0, 22523}, hr: 0x80070057}
	if err := ApplyMica(wErr, h, nil); err == nil || err.Error() != "Win32 API DwmSetWindowAttribute() returned the error result 0x80070057." {
		t.Fatalf("Win32Error string = %v", err)
	}
}

type fakeMacVib struct {
	mainThread bool
	ver        float64
	mat        NSVisualEffectMaterial
	released   []uintptr
	found      uintptr
	removed    []uintptr
}

func (f *fakeMacVib) IsMainThread() bool                                              { return f.mainThread }
func (f *fakeMacVib) AppKitVersion() float64                                          { return f.ver }
func (f *fakeMacVib) Bounds(uintptr) NSRect                                           { return NSRect{Width: 100, Height: 80} }
func (f *fakeMacVib) InitVisualEffectView(NSRect, int64) uintptr                      { return 0x111 }
func (f *fakeMacVib) SetMaterial(_ uintptr, m NSVisualEffectMaterial)                 { f.mat = m }
func (f *fakeMacVib) SetCornerRadius(uintptr, float64)                                {}
func (f *fakeMacVib) SetBlendingMode(uintptr, uint64)                                 {}
func (f *fakeMacVib) SetState(uintptr, NSVisualEffectState)                           {}
func (f *fakeMacVib) SetAutoresizingMask(uintptr, uint64)                             {}
func (f *fakeMacVib) AddSubviewPositionedRelativeTo(uintptr, uintptr, int64, uintptr) {}
func (f *fakeMacVib) ViewWithTag(uintptr, int64) uintptr                              { return f.found }
func (f *fakeMacVib) RemoveFromSuperview(v uintptr)                                   { f.removed = append(f.removed, v) }
func (f *fakeMacVib) Release(v uintptr)                                               { f.released = append(f.released, v) }

type fakeMacGlass struct {
	mainThread  bool
	ver         float64
	bgPtr       uintptr
	glassPtr    uintptr
	assoc       map[string]uintptr
	retained    int
	released    []uintptr
	found       uintptr
	removed     []uintptr
	interactive *bool
}

func (f *fakeMacGlass) IsMainThread() bool                                   { return f.mainThread }
func (f *fakeMacGlass) AppKitVersion() float64                               { return f.ver }
func (f *fakeMacGlass) Bounds(uintptr) NSRect                                { return NSRect{Width: 100, Height: 80} }
func (f *fakeMacGlass) ColorRGBA(float64, float64, float64, float64) uintptr { return 0x55 }
func (f *fakeMacGlass) InitBox(NSRect) uintptr {
	if f.bgPtr != 0 {
		return f.bgPtr
	}
	return 0x222
}
func (f *fakeMacGlass) SetBoxType(uintptr, uint64)      {}
func (f *fakeMacGlass) SetTransparent(uintptr, bool)    {}
func (f *fakeMacGlass) SetBorderWidth(uintptr, float64) {}
func (f *fakeMacGlass) WindowBackgroundColor() uintptr  { return 0x66 }
func (f *fakeMacGlass) SetFillColor(uintptr, uintptr)   {}
func (f *fakeMacGlass) Retain(uintptr)                  { f.retained++ }
func (f *fakeMacGlass) InitGlassEffectView(NSRect, int64) uintptr {
	if f.glassPtr != 0 {
		return f.glassPtr
	}
	return 0x333
}
func (f *fakeMacGlass) SetGlassStyle(uintptr, NSGlassEffectViewStyle) {}
func (f *fakeMacGlass) SetCornerRadius(uintptr, float64)              {}
func (f *fakeMacGlass) SetTintColor(uintptr, uintptr)                 {}
func (f *fakeMacGlass) SetEffectIsInteractive(_ uintptr, v bool) bool {
	f.interactive = &v
	return true
}
func (f *fakeMacGlass) SetAutoresizingMask(uintptr, uint64)                             {}
func (f *fakeMacGlass) SetFrame(uintptr, NSRect)                                        {}
func (f *fakeMacGlass) GlassContentView(uintptr) uintptr                                { return 0x444 }
func (f *fakeMacGlass) HasLayer(uintptr) bool                                           { return true }
func (f *fakeMacGlass) SetWantsLayer(uintptr, bool)                                     {}
func (f *fakeMacGlass) LayerCornerRadius(uintptr) float64                               { return 0 }
func (f *fakeMacGlass) SetLayerCornerRadius(uintptr, float64)                           {}
func (f *fakeMacGlass) LayerMasksToBounds(uintptr) bool                                 { return false }
func (f *fakeMacGlass) SetLayerMasksToBounds(uintptr, bool)                             {}
func (f *fakeMacGlass) AddSubview(uintptr, uintptr)                                     {}
func (f *fakeMacGlass) AddSubviewPositionedRelativeTo(uintptr, uintptr, int64, uintptr) {}
func (f *fakeMacGlass) ViewWithTag(uintptr, int64) uintptr                              { return f.found }
func (f *fakeMacGlass) RemoveFromSuperview(v uintptr)                                   { f.removed = append(f.removed, v) }
func (f *fakeMacGlass) SetAssociatedObject(_ uintptr, k string, v uintptr, _ uintptr) {
	if f.assoc == nil {
		f.assoc = map[string]uintptr{}
	}
	f.assoc[k] = v
}
func (f *fakeMacGlass) GetAssociatedObject(_ uintptr, k string) uintptr { return f.assoc[k] }
func (f *fakeMacGlass) Release(v uintptr)                               { f.released = append(f.released, v) }

func TestMacOSVersionBoundariesAndOwnership(t *testing.T) {
	h := RawWindowHandle{Kind: HandleAppKit, NSView: 1}
	// Just below 10.10 -> error with exact upstream text ("macOS 10.0")
	if err := ApplyVibrancy(&fakeMacVib{mainThread: true, ver: 1342.9}, h, MaterialTitlebar, nil, nil); err == nil || err.Error() != `"apply_vibrancy()" is only available on macOS 10.0 or newer.` {
		t.Fatalf("below 10.10 err = %v", err)
	}
	// At 10.10 with material > 4 (Menu=5) -> downgraded to AppearanceBased (0)
	v10 := &fakeMacVib{mainThread: true, ver: 1343.0}
	if err := ApplyVibrancy(v10, h, MaterialMenu, nil, nil); err != nil {
		t.Fatal(err)
	}
	if v10.mat != MaterialAppearanceBased || !reflect.DeepEqual(v10.released, []uintptr{0x111}) {
		t.Fatalf("10.10 mat=%d released=%v", v10.mat, v10.released)
	}
	// At 10.11 with Menu(5) kept, HeaderView(10) downgraded
	v11 := &fakeMacVib{mainThread: true, ver: 1404.0}
	_ = ApplyVibrancy(v11, h, MaterialMenu, nil, nil)
	if v11.mat != MaterialMenu {
		t.Fatalf("10.11 Menu downgraded to %d", v11.mat)
	}
	_ = ApplyVibrancy(v11, h, MaterialHeaderView, nil, nil)
	if v11.mat != MaterialAppearanceBased {
		t.Fatalf("10.11 HeaderView got %d want AppearanceBased", v11.mat)
	}
	// At 10.14 HeaderView(10) kept
	v14 := &fakeMacVib{mainThread: true, ver: 1671.0}
	_ = ApplyVibrancy(v14, h, MaterialHeaderView, nil, nil)
	if v14.mat != MaterialHeaderView {
		t.Fatalf("10.14 HeaderView got %d", v14.mat)
	}
	// ClearVibrancy removes borrowed view without releasing
	vc := &fakeMacVib{found: 0x999}
	ok, err := ClearVibrancy(vc, h)
	if err != nil || !ok || !reflect.DeepEqual(vc.removed, []uintptr{0x999}) || len(vc.released) != 0 {
		t.Fatalf("ClearVibrancy ok=%v err=%v removed=%v released=%v", ok, err, vc.removed, vc.released)
	}

	// LiquidGlass 2684.9 vs 2685.0 + opaque bg + content move + release
	if err := ApplyLiquidGlass(&fakeMacGlass{mainThread: true, ver: 2684.9}, h, DefaultLiquidGlassOptions()); err == nil {
		t.Fatal("2684.9 must fail ApplyLiquidGlass")
	}
	op, inter, rad := true, true, 8.0
	tint := Color{R: 10, G: 20, B: 30, A: 40}
	mg := &fakeMacGlass{mainThread: true, ver: 2685.0}
	if err := ApplyLiquidGlass(mg, h, LiquidGlassOptions{
		Style: GlassClear, TintColor: &tint, Radius: &rad, Opaque: &op, Interactive: &inter, ContentView: 0x777,
	}); err != nil {
		t.Fatal(err)
	}
	if len(mg.released) != 3 || mg.retained != 1 || mg.assoc[BackgroundViewKey] != 0x222 || mg.assoc[MovedContentKey] != 0x777 {
		t.Fatalf("ApplyLiquidGlass released=%v assoc=%v", mg.released, mg.assoc)
	}
	mg.found = 0x333
	if ok, err := ClearLiquidGlass(mg, h); err != nil || !ok || mg.assoc[BackgroundViewKey] != 0 || mg.assoc[MovedContentKey] != 0 {
		t.Fatalf("ClearLiquidGlass ok=%v err=%v assoc=%v", ok, err, mg.assoc)
	}
	// Opaque background added then glass alloc fails -> background removed + released + error returned.
	mgRollback := &fakeMacGlassZeroGlass{fakeMacGlass: fakeMacGlass{mainThread: true, ver: 2685.0}}
	if err := ApplyLiquidGlass(mgRollback, h, LiquidGlassOptions{Style: GlassRegular, Opaque: &op}); err == nil {
		t.Fatal("expected error when InitGlassEffectView returns 0")
	}
	if !reflect.DeepEqual(mgRollback.removed, []uintptr{0x222}) || !reflect.DeepEqual(mgRollback.released, []uintptr{0x222}) {
		t.Fatalf("opaque rollback removed=%v released=%v", mgRollback.removed, mgRollback.released)
	}
	// Zero background box allocation returns error.
	mgNoBG := &fakeMacGlassZeroBG{fakeMacGlass: fakeMacGlass{mainThread: true, ver: 2685.0}}
	if err := ApplyLiquidGlass(mgNoBG, h, LiquidGlassOptions{Style: GlassRegular, Opaque: &op}); err == nil {
		t.Fatal("expected error when InitBox returns 0")
	}
	// Zero NSVisualEffectView allocation returns error.
	vZero := &fakeMacVibZero{fakeMacVib: fakeMacVib{mainThread: true, ver: 1671.0}}
	if err := ApplyVibrancy(vZero, h, MaterialHeaderView, nil, nil); err == nil {
		t.Fatal("expected error when InitVisualEffectView returns 0")
	}

	// Tagged subclass wrappers
	tv := &VisualEffectViewTagged{Tag: NSViewTagBlurView}
	if tv.GetTag() != NSViewTagBlurView {
		t.Fatal("VisualEffectViewTagged.GetTag mismatch")
	}
	gv := &GlassEffectViewTagged{Tag: NSViewTagGlassView, RespondsToSetInteractive: false}
	if gv.GetTag() != NSViewTagGlassView {
		t.Fatal("GlassEffectViewTagged.GetTag mismatch")
	}
	if gv.SetEffectIsInteractive(true) || gv.EffectIsInteractive() {
		t.Fatal("macOS 26 must be no-op")
	}
	gv.RespondsToSetInteractive = true
	if !gv.SetEffectIsInteractive(true) || !gv.EffectIsInteractive() {
		t.Fatal("macOS 27 must store interactive flag")
	}
	// Error.Unwrap returns Cause.
	cause := errors.New("root")
	if !errors.Is(&Error{Kind: ErrNoWindowHandle, Cause: cause}, cause) {
		t.Fatal("Error.Unwrap did not return Cause")
	}
}

func TestEnumDiscriminantsMatchFixture(t *testing.T) {
	p := filepath.Join("..", "tauriruntimewry", "testdata", "runtime_small.jsonl")
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	mats := map[string]NSVisualEffectMaterial{
		"AppearanceBased": MaterialAppearanceBased, "Light": MaterialLight, "Dark": MaterialDark,
		"Titlebar": MaterialTitlebar, "Selection": MaterialSelection, "Menu": MaterialMenu,
		"Popover": MaterialPopover, "Sidebar": MaterialSidebar, "MediumLight": MaterialMediumLight,
		"UltraDark": MaterialUltraDark, "HeaderView": MaterialHeaderView, "Sheet": MaterialSheet,
		"WindowBackground": MaterialWindowBackground, "HudWindow": MaterialHudWindow,
		"FullScreenUI": MaterialFullScreenUI, "Tooltip": MaterialTooltip,
		"ContentBackground": MaterialContentBackground, "UnderWindowBackground": MaterialUnderWindowBackground,
		"UnderPageBackground": MaterialUnderPageBackground,
	}
	states := map[string]NSVisualEffectState{
		"FollowsWindowActiveState": StateFollowsWindowActiveState, "Active": StateActive, "Inactive": StateInactive,
	}
	styles := map[string]NSGlassEffectViewStyle{
		"Regular": GlassRegular, "Clear": GlassClear, "Dock": GlassDock, "AppIcons": GlassAppIcons,
		"Widgets": GlassWidgets, "Text": GlassText, "AvPlayer": GlassAvPlayer, "FaceTime": GlassFaceTime,
		"ControlCenter": GlassControlCenter, "NotificationCenter": GlassNotificationCenter, "Monogram": GlassMonogram,
		"Bubbles": GlassBubbles, "Identity": GlassIdentity, "FocusBorder": GlassFocusBorder,
		"FocusPlatter": GlassFocusPlatter, "Keyboard": GlassKeyboard, "Sidebar": GlassSidebar,
		"AbuttedSidebar": GlassAbuttedSidebar, "Inspector": GlassInspector, "Control": GlassControl,
		"Loupe": GlassLoupe, "Slider": GlassSlider, "Camera": GlassCamera, "CartouchePopover": GlassCartouchePopover,
	}

	sc := bufio.NewScanner(f)
	checked := 0
	for sc.Scan() {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(sc.Bytes(), &m)
		var c, name string
		var val uint64
		_ = json.Unmarshal(m["case"], &c)
		_ = json.Unmarshal(m["name"], &name)
		_ = json.Unmarshal(m["value"], &val)
		switch c {
		case "material":
			if uint64(mats[name]) != val {
				t.Fatalf("material %s = %d want %d", name, mats[name], val)
			}
			checked++
		case "effect_state":
			if uint64(states[name]) != val {
				t.Fatalf("state %s = %d want %d", name, states[name], val)
			}
			checked++
		case "glass_style":
			if uint64(styles[name]) != val {
				t.Fatalf("glass %s = %d want %d", name, styles[name], val)
			}
			checked++
		}
	}
	if checked != 46 {
		t.Fatalf("checked %d enum discriminants, want 46", checked)
	}
}

type fakeMacGlassZeroGlass struct{ fakeMacGlass }

func (f *fakeMacGlassZeroGlass) InitGlassEffectView(NSRect, int64) uintptr { return 0 }

type fakeMacGlassZeroBG struct{ fakeMacGlass }

func (f *fakeMacGlassZeroBG) InitBox(NSRect) uintptr { return 0 }

type fakeMacVibZero struct{ fakeMacVib }

func (f *fakeMacVibZero) InitVisualEffectView(NSRect, int64) uintptr { return 0 }
