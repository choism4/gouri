// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package vibrancy

import (
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

type fakeWV struct {
	ver   windowvibrancy.WindowsVersion
	calls []string
}

func (f *fakeWV) OSVersion() windowvibrancy.WindowsVersion { return f.ver }
func (f *fakeWV) DwmEnableBlurBehindWindow(uintptr, bool)  { f.calls = append(f.calls, "blur") }
func (f *fakeWV) DwmSetWindowAttributeU32(_ uintptr, attr, val uint32) uint32 {
	f.calls = append(f.calls, "dwm")
	return 0
}
func (f *fakeWV) SetWindowCompositionAttribute(uintptr, uint32, windowvibrancy.AccentPolicy) {
	f.calls = append(f.calls, "swca")
}

type fakeMV struct {
	ver   float64
	calls []string
}

func (f *fakeMV) IsMainThread() bool                   { return true }
func (f *fakeMV) AppKitVersion() float64               { return f.ver }
func (f *fakeMV) Bounds(uintptr) windowvibrancy.NSRect { return windowvibrancy.NSRect{} }
func (f *fakeMV) InitVisualEffectView(windowvibrancy.NSRect, int64) uintptr {
	f.calls = append(f.calls, "vib")
	return 1
}
func (f *fakeMV) SetMaterial(uintptr, windowvibrancy.NSVisualEffectMaterial)      {}
func (f *fakeMV) SetCornerRadius(uintptr, float64)                                {}
func (f *fakeMV) SetBlendingMode(uintptr, uint64)                                 {}
func (f *fakeMV) SetState(uintptr, windowvibrancy.NSVisualEffectState)            {}
func (f *fakeMV) SetAutoresizingMask(uintptr, uint64)                             {}
func (f *fakeMV) AddSubviewPositionedRelativeTo(uintptr, uintptr, int64, uintptr) {}
func (f *fakeMV) ViewWithTag(uintptr, int64) uintptr                              { f.calls = append(f.calls, "clearVib"); return 0 }
func (f *fakeMV) RemoveFromSuperview(uintptr)                                     {}
func (f *fakeMV) Release(uintptr)                                                 {}

type fakeMG struct {
	ver   float64
	calls []string
}

func (f *fakeMG) IsMainThread() bool                                   { return true }
func (f *fakeMG) AppKitVersion() float64                               { return f.ver }
func (f *fakeMG) Bounds(uintptr) windowvibrancy.NSRect                 { return windowvibrancy.NSRect{} }
func (f *fakeMG) ColorRGBA(float64, float64, float64, float64) uintptr { return 0 }
func (f *fakeMG) InitBox(windowvibrancy.NSRect) uintptr                { return 0 }
func (f *fakeMG) SetBoxType(uintptr, uint64)                           {}
func (f *fakeMG) SetTransparent(uintptr, bool)                         {}
func (f *fakeMG) SetBorderWidth(uintptr, float64)                      {}
func (f *fakeMG) WindowBackgroundColor() uintptr                       { return 0x66 }
func (f *fakeMG) SetFillColor(uintptr, uintptr)                        {}
func (f *fakeMG) Retain(uintptr)                                       {}
func (f *fakeMG) InitGlassEffectView(windowvibrancy.NSRect, int64) uintptr {
	f.calls = append(f.calls, "glass")
	return 2
}
func (f *fakeMG) SetGlassStyle(uintptr, windowvibrancy.NSGlassEffectViewStyle)    {}
func (f *fakeMG) SetCornerRadius(uintptr, float64)                                {}
func (f *fakeMG) SetTintColor(uintptr, uintptr)                                   {}
func (f *fakeMG) SetEffectIsInteractive(uintptr, bool) bool                       { return true }
func (f *fakeMG) SetAutoresizingMask(uintptr, uint64)                             {}
func (f *fakeMG) SetFrame(uintptr, windowvibrancy.NSRect)                         {}
func (f *fakeMG) GlassContentView(uintptr) uintptr                                { return 0 }
func (f *fakeMG) HasLayer(uintptr) bool                                           { return false }
func (f *fakeMG) SetWantsLayer(uintptr, bool)                                     {}
func (f *fakeMG) LayerCornerRadius(uintptr) float64                               { return 0 }
func (f *fakeMG) SetLayerCornerRadius(uintptr, float64)                           {}
func (f *fakeMG) LayerMasksToBounds(uintptr) bool                                 { return false }
func (f *fakeMG) SetLayerMasksToBounds(uintptr, bool)                             {}
func (f *fakeMG) AddSubview(uintptr, uintptr)                                     {}
func (f *fakeMG) AddSubviewPositionedRelativeTo(uintptr, uintptr, int64, uintptr) {}
func (f *fakeMG) ViewWithTag(uintptr, int64) uintptr {
	f.calls = append(f.calls, "clearGlass")
	return 0
}
func (f *fakeMG) RemoveFromSuperview(uintptr)                           {}
func (f *fakeMG) SetAssociatedObject(uintptr, string, uintptr, uintptr) {}
func (f *fakeMG) GetAssociatedObject(uintptr, string) uintptr           { return 0 }
func (f *fakeMG) Release(uintptr)                                       {}

func TestTauriVibrancyMacOSAndWindows(t *testing.T) {
	// macOS 15 fallback from LiquidGlass to VisualEffect after clearing first.
	mv := &fakeMV{ver: 2000}
	mg := &fakeMG{ver: 2000}
	hM := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleAppKit, NSView: 1}
	st := EffectStateActive
	_ = SetWindowEffectsMacOS(mv, mg, hM, &WindowEffectsConfig{
		Effects: []Effect{EffectLiquidGlassRegular, EffectHudWindow},
		State:   &st,
	})
	if !reflect.DeepEqual(mv.calls, []string{"clearVib", "vib"}) || !reflect.DeepEqual(mg.calls, []string{"clearGlass"}) {
		t.Fatalf("macOS fallback calls mv=%v mg=%v", mv.calls, mg.calls)
	}
	// macOS 26 applies LiquidGlass and stops (no vibrancy).
	mv2 := &fakeMV{ver: 2685}
	mg2 := &fakeMG{ver: 2685}
	_ = SetWindowEffectsMacOS(mv2, mg2, hM, &WindowEffectsConfig{
		Effects: []Effect{EffectLiquidGlassClear, EffectHudWindow},
	})
	if !reflect.DeepEqual(mv2.calls, []string{"clearVib"}) || !reflect.DeepEqual(mg2.calls, []string{"clearGlass", "glass"}) {
		t.Fatalf("macOS 26 calls mv=%v mg=%v", mv2.calls, mg2.calls)
	}
	// Clear nil config
	mv3 := &fakeMV{ver: 2685}
	mg3 := &fakeMG{ver: 2685}
	_ = SetWindowEffectsMacOS(mv3, mg3, hM, nil)
	if !reflect.DeepEqual(mv3.calls, []string{"clearVib"}) || !reflect.DeepEqual(mg3.calls, []string{"clearGlass"}) {
		t.Fatalf("macOS clear calls mv=%v mg=%v", mv3.calls, mg3.calls)
	}

	// Windows: apply + clear (3 clear calls, preserving quirk that clear_tabbed is omitted).
	wv := &fakeWV{ver: windowvibrancy.WindowsVersion{Major: 10, Minor: 0, Build: 22523}}
	hW := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleWin32, HWND: 1}
	_ = SetWindowEffectsWindows(wv, hW, &WindowEffectsConfig{Effects: []Effect{EffectTabbedDark}})
	if !reflect.DeepEqual(wv.calls, []string{"dwm", "dwm"}) {
		t.Fatalf("ApplyTabbedDark calls = %v", wv.calls)
	}
	wv.calls = nil
	_ = SetWindowEffectsWindows(wv, hW, nil)
	// clear_blur (swca), clear_acrylic (dwm), clear_mica (dwm) -> 3 calls total.
	if !reflect.DeepEqual(wv.calls, []string{"swca", "dwm", "dwm"}) {
		t.Fatalf("ClearEffectsWindows calls = %v", wv.calls)
	}

	// Cover every macOS Effect mapping and every Windows Effect arm.
	macEffects := []struct {
		e    Effect
		want windowvibrancy.NSVisualEffectMaterial
		ok   bool
	}{
		{EffectAppearanceBased, windowvibrancy.MaterialAppearanceBased, true},
		{EffectLight, windowvibrancy.MaterialLight, true},
		{EffectDark, windowvibrancy.MaterialDark, true},
		{EffectMediumLight, windowvibrancy.MaterialMediumLight, true},
		{EffectUltraDark, windowvibrancy.MaterialUltraDark, true},
		{EffectTitlebar, windowvibrancy.MaterialTitlebar, true},
		{EffectSelection, windowvibrancy.MaterialSelection, true},
		{EffectMenu, windowvibrancy.MaterialMenu, true},
		{EffectPopover, windowvibrancy.MaterialPopover, true},
		{EffectSidebar, windowvibrancy.MaterialSidebar, true},
		{EffectHeaderView, windowvibrancy.MaterialHeaderView, true},
		{EffectSheet, windowvibrancy.MaterialSheet, true},
		{EffectWindowBackground, windowvibrancy.MaterialWindowBackground, true},
		{EffectHudWindow, windowvibrancy.MaterialHudWindow, true},
		{EffectFullScreenUI, windowvibrancy.MaterialFullScreenUI, true},
		{EffectTooltip, windowvibrancy.MaterialTooltip, true},
		{EffectContentBackground, windowvibrancy.MaterialContentBackground, true},
		{EffectUnderWindowBackground, windowvibrancy.MaterialUnderWindowBackground, true},
		{EffectUnderPageBackground, windowvibrancy.MaterialUnderPageBackground, true},
		{EffectMica, 0, false},
	}
	for _, tc := range macEffects {
		got, ok := mapMacOSMaterial(tc.e)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("mapMacOSMaterial(%q) = (%v, %v), want (%v, %v)", tc.e, got, ok, tc.want, tc.ok)
		}
	}
	for _, e := range []Effect{EffectBlur, EffectAcrylic, EffectMica, EffectMicaDark, EffectMicaLight, EffectTabbed, EffectTabbedLight} {
		wv.calls = nil
		_ = SetWindowEffectsWindows(wv, hW, &WindowEffectsConfig{Effects: []Effect{EffectAppearanceBased, e}})
		if len(wv.calls) == 0 {
			t.Fatalf("expected Windows call for effect %q", e)
		}
	}
}
