// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/macos/liquid_glass.rs.
//
// Ownership contract (critical):
//   - `nsView` (container) and `opts.ContentView` are borrowed; never released.
//   - When opts.Opaque is true, createBackgroundBox returns an owned NSBox (+1).
//     We add it to `nsView`, associate it with OBJC_ASSOCIATION_RETAIN (0x301),
//     and always Release our local ref via defer (also on any early return).
//     So the superview and the association own it. ClearLiquidGlassMacOS takes both
//     away, and so does the runtime when `nsView` is deallocated with its window.
//   - Upstream quirk: a second apply without a clear replaces the association, but the
//     first box and glass stay subviews. A clear removes the last pair only. tauri
//     always clears first.
//   - InitGlassEffectView returns an owned NSGlassEffectViewTagged (+1). We
//     always Release our local ref via defer after adding it as a subview.
//   - Moved content view is stored with OBJC_ASSOCIATION_ASSIGN (0x0) (borrowed).

package windowvibrancy

import "math"

const (
	// NSViewTagGlassView mirrors NS_VIEW_TAG_GLASS_VIEW.
	NSViewTagGlassView int64 = 96945937
	// MinAppKitVersionLiquidGlass mirrors MIN_APPKIT_VERSION_LIQUID_GLASS (macOS 26.0+).
	MinAppKitVersionLiquidGlass float64 = 2685.0

	MovedContentKey   = "WindowVibrancyMovedContentKey"
	BackgroundViewKey = "WindowVibrancyBackgroundViewKey"

	ObjCAssociationAssign uintptr = 0x0
	ObjCAssociationRetain uintptr = 0x301

	// NSBoxCustom is NSBoxType::Custom.
	NSBoxCustom uint64 = 4
)

// LiquidGlassOptions mirrors window_vibrancy::LiquidGlassOptions.
type LiquidGlassOptions struct {
	Style       NSGlassEffectViewStyle
	TintColor   *Color
	Radius      *float64
	Opaque      *bool
	Interactive *bool
	ContentView uintptr
}

// DefaultLiquidGlassOptions mirrors LiquidGlassOptions::default().
func DefaultLiquidGlassOptions() LiquidGlassOptions {
	return LiquidGlassOptions{Style: GlassRegular}
}

// MacOSLiquidGlassSys abstracts AppKit and ObjC runtime calls for liquid_glass.rs.
type MacOSLiquidGlassSys interface {
	IsMainThread() bool
	AppKitVersion() float64
	Bounds(nsView uintptr) NSRect
	// ColorRGBA returns an autoreleased (borrowed) NSColor handle; callers must NOT release it.
	ColorRGBA(r, g, b, a float64) uintptr
	// InitBox creates an owned NSBox (+1 retain).
	InitBox(bounds NSRect) uintptr
	SetBoxType(box uintptr, boxType uint64)
	SetTransparent(box uintptr, transparent bool)
	SetBorderWidth(box uintptr, width float64)
	// WindowBackgroundColor returns an autoreleased (borrowed) NSColor handle.
	WindowBackgroundColor() uintptr
	SetFillColor(box, nsColor uintptr)
	// InitGlassEffectView creates an owned NSGlassEffectViewTagged (+1 retain).
	InitGlassEffectView(bounds NSRect, tag int64) uintptr
	SetGlassStyle(glass uintptr, style NSGlassEffectViewStyle)
	SetCornerRadius(view uintptr, radius float64)
	SetTintColor(glass, nsColor uintptr)
	SetEffectIsInteractive(glass uintptr, interactive bool) bool
	SetAutoresizingMask(view uintptr, mask uint64)
	SetFrame(view uintptr, frame NSRect)
	GlassContentView(glass uintptr) uintptr // borrowed NSView (0 if nil)
	HasLayer(view uintptr) bool
	SetWantsLayer(view uintptr, wants bool)
	LayerCornerRadius(view uintptr) float64
	SetLayerCornerRadius(view uintptr, radius float64)
	LayerMasksToBounds(view uintptr) bool
	SetLayerMasksToBounds(view uintptr, masks bool)
	AddSubview(parent, child uintptr)
	AddSubviewPositionedRelativeTo(parent, child uintptr, mode int64, relativeTo uintptr)
	ViewWithTag(parent uintptr, tag int64) uintptr
	RemoveFromSuperview(view uintptr)
	// MovedContentKey uses OBJC_ASSOCIATION_ASSIGN (non-owning). Native adapters
	// must keep opts.ContentView retained locally across reentrant hierarchy
	// changes and until ClearLiquidGlassMacOS returns.
	SetAssociatedObject(obj uintptr, key string, value uintptr, policy uintptr)
	GetAssociatedObject(obj uintptr, key string) uintptr // borrowed
	Retain(obj uintptr)
	Release(obj uintptr)
}

func applyCornerRadiusLayer(sys MacOSLiquidGlassSys, view uintptr, radius float64) {
	if !sys.HasLayer(view) {
		sys.SetWantsLayer(view, true)
	}
	if !sys.HasLayer(view) {
		return
	}
	if math.Abs(sys.LayerCornerRadius(view)-radius) > 0.001 {
		sys.SetLayerCornerRadius(view, radius)
	}
	if !sys.LayerMasksToBounds(view) {
		sys.SetLayerMasksToBounds(view, true)
	}
}

// ApplyLiquidGlassMacOS mirrors macos::liquid_glass::apply_liquid_glass.
func ApplyLiquidGlassMacOS(sys MacOSLiquidGlassSys, nsView uintptr, opts LiquidGlassOptions) error {
	if !sys.IsMainThread() {
		return &Error{
			Kind:    ErrNotMainThread,
			Message: "apply_liquid_glass() can only be used on the main thread.",
		}
	}
	if sys.AppKitVersion() < MinAppKitVersionLiquidGlass {
		return &Error{
			Kind:    ErrUnsupportedPlatformVersion,
			Message: "apply_liquid_glass() is only available on macOS 26.0 or newer.",
		}
	}

	var tint uintptr
	if opts.TintColor != nil {
		c := *opts.TintColor
		tint = sys.ColorRGBA(float64(c.R)/255.0, float64(c.G)/255.0, float64(c.B)/255.0, float64(c.A)/255.0)
	}

	bounds := sys.Bounds(nsView)
	useOpaque := opts.Opaque != nil && *opts.Opaque
	radius := 0.0
	if opts.Radius != nil {
		radius = *opts.Radius
	}

	var bg uintptr
	if useOpaque {
		bg = createBackgroundBox(sys, bounds)
		if bg == 0 {
			return &Error{
				Kind:    ErrNoWindowHandle,
				Message: "failed to allocate opaque background box",
			}
		}
		defer sys.Release(bg)
		if radius > 0.0 {
			applyCornerRadiusLayer(sys, bg, radius)
		}
		sys.AddSubviewPositionedRelativeTo(nsView, bg, NSWindowOrderingBelow, 0)
	}

	glass := sys.InitGlassEffectView(bounds, NSViewTagGlassView)
	if glass == 0 {
		if bg != 0 {
			sys.RemoveFromSuperview(bg)
		}
		return &Error{
			Kind:    ErrNoWindowHandle,
			Message: "failed to allocate NSGlassEffectView",
		}
	}
	defer sys.Release(glass)

	sys.SetGlassStyle(glass, opts.Style)
	sys.SetCornerRadius(glass, radius)
	sys.SetTintColor(glass, tint)
	if opts.Interactive != nil {
		_ = sys.SetEffectIsInteractive(glass, *opts.Interactive)
	}
	sys.SetAutoresizingMask(glass, NSViewWidthSizable|NSViewHeightSizable)

	movePrimaryContentView(sys, nsView, opts.ContentView, glass, radius)

	if bg != 0 {
		sys.AddSubviewPositionedRelativeTo(nsView, glass, NSWindowOrderingAbove, bg)
		associateBackgroundView(sys, nsView, bg)
	} else {
		sys.AddSubviewPositionedRelativeTo(nsView, glass, NSWindowOrderingBelow, 0)
	}
	return nil
}

// ClearLiquidGlassMacOS mirrors macos::liquid_glass::clear_liquid_glass. Upstream has no
// check for the main thread, as its caller has to be on it.
func ClearLiquidGlassMacOS(sys MacOSLiquidGlassSys, nsView uintptr) (bool, error) {
	if !sys.IsMainThread() {
		return false, &Error{
			Kind:    ErrNotMainThread,
			Message: "clear_liquid_glass() can only be used on the main thread.",
		}
	}
	glass := sys.ViewWithTag(nsView, NSViewTagGlassView)
	if glass == 0 {
		return false, nil
	}
	sys.Retain(glass)
	defer sys.Release(glass)
	restorePrimaryContentView(sys, nsView)
	sys.RemoveFromSuperview(glass)
	if bg := getAssociatedBackgroundView(sys, nsView); bg != 0 {
		defer sys.Release(bg)
		sys.RemoveFromSuperview(bg)
		clearAssociatedBackground(sys, nsView)
	}
	return true, nil
}

func movePrimaryContentView(sys MacOSLiquidGlassSys, container, content, glass uintptr, radius float64) {
	if content == 0 {
		return
	}
	target := sys.GlassContentView(glass)
	if target == 0 {
		target = glass
	}
	// Moving content can run code of the application that gives the glass another content view.
	sys.Retain(target)
	defer sys.Release(target)
	if radius > 0.0 {
		applyCornerRadiusLayer(sys, target, radius)
	}
	sys.RemoveFromSuperview(content)
	sys.AddSubview(target, content)
	sys.SetFrame(content, sys.Bounds(target))
	sys.SetAutoresizingMask(content, NSViewWidthSizable|NSViewHeightSizable)
	sys.SetAssociatedObject(container, MovedContentKey, content, ObjCAssociationAssign)
}

func restorePrimaryContentView(sys MacOSLiquidGlassSys, container uintptr) {
	moved := sys.GetAssociatedObject(container, MovedContentKey)
	if moved == 0 {
		return
	}
	sys.RemoveFromSuperview(moved)
	sys.AddSubview(container, moved)
	sys.SetFrame(moved, sys.Bounds(container))
	sys.SetAutoresizingMask(moved, NSViewWidthSizable|NSViewHeightSizable)
	sys.SetAssociatedObject(container, MovedContentKey, 0, ObjCAssociationAssign)
}

// createBackgroundBox mirrors create_background_box. The caller owns the box; 0 if there is none.
func createBackgroundBox(sys MacOSLiquidGlassSys, bounds NSRect) uintptr {
	box := sys.InitBox(bounds)
	if box == 0 {
		return 0
	}
	sys.SetBoxType(box, NSBoxCustom)
	sys.SetTransparent(box, false)
	sys.SetBorderWidth(box, 0.0)
	sys.SetFillColor(box, sys.WindowBackgroundColor())
	sys.SetWantsLayer(box, true)
	sys.SetAutoresizingMask(box, NSViewWidthSizable|NSViewHeightSizable)
	return box
}

// associateBackgroundView mirrors associate_background_view. The container retains
// background, and releases the one it had.
func associateBackgroundView(sys MacOSLiquidGlassSys, container, background uintptr) {
	sys.SetAssociatedObject(container, BackgroundViewKey, background, ObjCAssociationRetain)
}

// getAssociatedBackgroundView mirrors get_associated_background_view. The caller owns the
// result, as removing it from its superview can run code of the application.
func getAssociatedBackgroundView(sys MacOSLiquidGlassSys, container uintptr) uintptr {
	background := sys.GetAssociatedObject(container, BackgroundViewKey)
	if background != 0 {
		sys.Retain(background)
	}
	return background
}

// clearAssociatedBackground mirrors clear_associated_background.
func clearAssociatedBackground(sys MacOSLiquidGlassSys, container uintptr) {
	sys.SetAssociatedObject(container, BackgroundViewKey, 0, ObjCAssociationRetain)
}
