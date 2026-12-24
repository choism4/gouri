// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: the types it takes from the objc2 crates.

package wkwebview

// ID is an Objective-C object; 0 is nil.
type ID uintptr

// NSPoint, NSSize and NSRect are in points.
type (
	NSPoint struct{ X, Y float64 }
	NSSize  struct{ Width, Height float64 }
	NSRect  struct {
		Origin NSPoint
		Size   NSSize
	}
)

// Bits of NSAutoresizingMaskOptions and UIViewAutoresizing.
const (
	nsViewWidthSizable  uint = 1 << 1
	nsViewMinYMargin    uint = 1 << 3
	nsViewHeightSizable uint = 1 << 4

	uiViewFlexibleWidth  uint = 1 << 1
	uiViewFlexibleHeight uint = 1 << 4
)

// NSWindowButton names a title bar button.
type NSWindowButton uint

const (
	nsWindowCloseButton       NSWindowButton = 0
	nsWindowMiniaturizeButton NSWindowButton = 1
	nsWindowZoomButton        NSWindowButton = 2
)

// WKInactiveSchedulingPolicy says what happens to a web view that is not in a window.
const (
	wkInactiveSchedulingPolicySuspend  = 0
	wkInactiveSchedulingPolicyThrottle = 1
	wkInactiveSchedulingPolicyNone     = 2
)

// WKNavigationActionPolicy and WKNavigationResponsePolicy.
const (
	wkNavigationActionPolicyCancel   = 0
	wkNavigationActionPolicyAllow    = 1
	wkNavigationActionPolicyDownload = 2

	wkNavigationResponsePolicyCancel   = 0
	wkNavigationResponsePolicyAllow    = 1
	wkNavigationResponsePolicyDownload = 2
)

// WKPermissionDecision and WKMediaCaptureType.
const (
	wkPermissionDecisionPrompt = 0
	wkPermissionDecisionGrant  = 1
	wkPermissionDecisionDeny   = 2

	wkMediaCaptureTypeCamera              = 0
	wkMediaCaptureTypeMicrophone          = 1
	wkMediaCaptureTypeCameraAndMicrophone = 2
)

const (
	nsDragOperationNone uint = 0
	nsDragOperationCopy uint = 1

	nsModalResponseOK = 1

	nsEventTypeOtherMouseDown uint = 25
	nsEventTypeOtherMouseUp   uint = 26

	nsEventModifierFlagShift   uint = 1 << 17
	nsEventModifierFlagControl uint = 1 << 18
	nsEventModifierFlagOption  uint = 1 << 19
	nsEventModifierFlagCommand uint = 1 << 20

	nsWindowStyleMaskTitled         uint = 1 << 0
	nsWindowStyleMaskClosable       uint = 1 << 1
	nsWindowStyleMaskMiniaturizable uint = 1 << 2
	nsWindowStyleMaskResizable      uint = 1 << 3
)

// windowFeatures are the WKWindowFeatures this package reads. nil is what the page did not say.
type windowFeatures struct {
	X, Y, Width, Height *float64
	AllowsResizing      *bool
}

// AppKitWindowHandle is raw_window_handle::AppKitWindowHandle: what
// wry.HasWindowHandle.WindowHandle returns on macOS. The view is borrowed.
type AppKitWindowHandle struct{ NSView ID }

// UIKitWindowHandle is raw_window_handle::UiKitWindowHandle: the same on iOS. The view is borrowed.
type UIKitWindowHandle struct{ UIView ID }

// Owned is one reference to a native object: a Retained<T> that leaves this package or comes
// into it. Copies are the same reference, and Release gives it back once. Main thread only.
type Owned struct{ *owned }

type owned struct{ id ID }

// NewOwned takes over a reference that the caller owns.
func NewOwned(id ID) Owned { return Owned{&owned{id}} }

// Get returns the object, borrowed, or 0 after Release.
func (o Owned) Get() ID {
	if o.owned == nil {
		return 0
	}
	return o.id
}

// Clone returns another reference to the same object. It is empty if this one is.
func (o Owned) Clone() Owned { return NewOwned(sys.Retain(o.Get())) }

// take hands the reference over to the caller. o is empty after that, as after Release.
func (o Owned) take() ID {
	id := o.Get()
	if id != 0 {
		o.id = 0
	}
	return id
}

// Release gives the reference back. Later calls do nothing.
func (o Owned) Release() {
	if id := o.Get(); id != 0 {
		o.id = 0
		sys.Release(id)
	}
}
