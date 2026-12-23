// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/macos/vibrancy.rs.
//
// Ownership contract (critical):
//   - `view` (ns_view) is borrowed from the caller; never released.
//   - InitVisualEffectView returns an owned NSVisualEffectViewTagged (+1 retain
//     count). ApplyVibrancyMacOS always calls Release(blurredView) via defer
//     after adding it as a subview (AppKit retains it as a subview).
//   - ViewWithTag returns a borrowed NSView; ClearVibrancyMacOS calls
//     RemoveFromSuperview without releasing it.
//
// Upstream quirk preserved verbatim:
//   - The version error message says "macOS 10.0 or newer." while checking
//     NSAppKitVersionNumber < NSAppKitVersionNumber10_10 (1343.0).

package windowvibrancy

const (
	// NSViewTagBlurView mirrors NS_VIEW_TAG_BLUR_VIEW.
	NSViewTagBlurView int64 = 91376254

	NSAppKitVersion10_10 float64 = 1343.0
	NSAppKitVersion10_11 float64 = 1404.0
	NSAppKitVersion10_14 float64 = 1671.0

	NSVisualEffectBlendingBehindWindow uint64 = 0
	NSWindowOrderingBelow              int64  = -1
	NSWindowOrderingAbove              int64  = 1
	NSViewWidthSizable                 uint64 = 2
	NSViewHeightSizable                uint64 = 16
)

// NSRect mirrors AppKit NSRect.
type NSRect struct {
	X, Y, Width, Height float64
}

// MacOSVibrancySys abstracts AppKit calls for src/macos/vibrancy.rs.
type MacOSVibrancySys interface {
	IsMainThread() bool
	AppKitVersion() float64
	Bounds(nsView uintptr) NSRect
	// InitVisualEffectView creates an owned NSVisualEffectViewTagged (+1 retain).
	InitVisualEffectView(bounds NSRect, tag int64) uintptr
	SetMaterial(view uintptr, material NSVisualEffectMaterial)
	SetCornerRadius(view uintptr, radius float64)
	SetBlendingMode(view uintptr, mode uint64)
	SetState(view uintptr, state NSVisualEffectState)
	SetAutoresizingMask(view uintptr, mask uint64)
	AddSubviewPositionedRelativeTo(parent, child uintptr, mode int64, relativeTo uintptr)
	ViewWithTag(parent uintptr, tag int64) uintptr
	RemoveFromSuperview(view uintptr)
	Release(obj uintptr)
}

// ApplyVibrancyMacOS mirrors macos::vibrancy::apply_vibrancy.
func ApplyVibrancyMacOS(sys MacOSVibrancySys, nsView uintptr, appearance NSVisualEffectMaterial, state *NSVisualEffectState, radius *float64) error {
	if !sys.IsMainThread() {
		return &Error{
			Kind:    ErrNotMainThread,
			Message: `"apply_vibrancy()" can only be used on the main thread.`,
		}
	}
	ver := sys.AppKitVersion()
	if ver < NSAppKitVersion10_10 {
		return &Error{
			Kind:    ErrUnsupportedPlatformVersion,
			Message: `"apply_vibrancy()" is only available on macOS 10.0 or newer.`,
		}
	}
	m := appearance
	if (uint32(appearance) > 9 && ver < NSAppKitVersion10_14) ||
		(uint32(appearance) > 4 && ver < NSAppKitVersion10_11) {
		m = MaterialAppearanceBased
	}
	bounds := sys.Bounds(nsView)
	blurred := sys.InitVisualEffectView(bounds, NSViewTagBlurView)
	if blurred == 0 {
		return &Error{
			Kind:    ErrNoWindowHandle,
			Message: "failed to allocate NSVisualEffectView",
		}
	}
	defer sys.Release(blurred)

	sys.SetMaterial(blurred, m)
	r := 0.0
	if radius != nil {
		r = *radius
	}
	sys.SetCornerRadius(blurred, r)
	sys.SetBlendingMode(blurred, NSVisualEffectBlendingBehindWindow)
	st := StateFollowsWindowActiveState
	if state != nil {
		st = *state
	}
	sys.SetState(blurred, st)
	sys.SetAutoresizingMask(blurred, NSViewWidthSizable|NSViewHeightSizable)
	sys.AddSubviewPositionedRelativeTo(nsView, blurred, NSWindowOrderingBelow, 0)
	return nil
}

// ClearVibrancyMacOS mirrors macos::vibrancy::clear_vibrancy.
func ClearVibrancyMacOS(sys MacOSVibrancySys, nsView uintptr) (bool, error) {
	blurred := sys.ViewWithTag(nsView, NSViewTagBlurView)
	if blurred != 0 {
		sys.RemoveFromSuperview(blurred)
		return true, nil
	}
	return false, nil
}
