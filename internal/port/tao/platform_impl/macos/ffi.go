// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/ffi.rs, and the AppKit types
// it takes from the objc2 crates. The keyboard layout functions are in event_key_sys.go.

package macos

import "math"

// ID is an Objective-C object or a Core Foundation reference; 0 is nil.
type ID uintptr

// NSPoint, NSSize and NSRect are in points, with y going up.
type (
	NSPoint struct{ X, Y float64 }
	NSSize  struct{ Width, Height float64 }
	NSRect  struct {
		Origin NSPoint
		Size   NSSize
	}
)

// NSRange is a range of characters.
type NSRange struct{ Location, Length uint }

// NSNotFound is NSIntegerMax.
const NSNotFound = math.MaxInt

// NSWindowStyleMask is a set of window styles.
type NSWindowStyleMask uint

const (
	NSWindowStyleMaskBorderless          NSWindowStyleMask = 0
	NSWindowStyleMaskTitled              NSWindowStyleMask = 1 << 0
	NSWindowStyleMaskClosable            NSWindowStyleMask = 1 << 1
	NSWindowStyleMaskMiniaturizable      NSWindowStyleMask = 1 << 2
	NSWindowStyleMaskResizable           NSWindowStyleMask = 1 << 3
	NSWindowStyleMaskFullSizeContentView NSWindowStyleMask = 1 << 15
)

// Contains reports whether all bits of o are set.
func (m NSWindowStyleMask) Contains(o NSWindowStyleMask) bool { return m&o == o }

// NSWindowButton names a title bar button.
type NSWindowButton uint

const (
	NSWindowCloseButton       NSWindowButton = 0
	NSWindowMiniaturizeButton NSWindowButton = 1
	NSWindowZoomButton        NSWindowButton = 2
	NSWindowFullScreenButton  NSWindowButton = 7
)

// NSApplicationPresentationOptions says what is hidden while the app is in front.
type NSApplicationPresentationOptions uint

const (
	NSApplicationPresentationAutoHideDock    NSApplicationPresentationOptions = 1 << 0
	NSApplicationPresentationHideDock        NSApplicationPresentationOptions = 1 << 1
	NSApplicationPresentationAutoHideMenuBar NSApplicationPresentationOptions = 1 << 2
	NSApplicationPresentationHideMenuBar     NSApplicationPresentationOptions = 1 << 3
	NSApplicationPresentationFullScreen      NSApplicationPresentationOptions = 1 << 10
)

const (
	NSWindowTitleHidden = 1

	NSWindowSharingNone     = 0
	NSWindowSharingReadOnly = 1

	NSWindowCollectionBehaviorCanJoinAllSpaces uint = 1 << 0

	NSWindowAbove = 1

	NSRequestUserAttentionCritical      = 0
	NSRequestUserAttentionInformational = 10

	NSEventTypeLeftMouseDown = 1
	nsEventTypeCustom        = 0x15 // what drag_window compares with

	NSDragOperationCopy uint = 1

	NSAppKitVersionNumber10_12 = 1504
)

const (
	kCGBaseWindowLevelKey        = 0
	kCGFloatingWindowLevelKey    = 5
	kCGTornOffMenuWindowLevelKey = 6
	kCGMainMenuWindowLevelKey    = 8
	kCGStatusWindowLevelKey      = 9
	kCGModalPanelWindowLevelKey  = 10
	kCGPopUpMenuWindowLevelKey   = 11
	kCGScreenSaverWindowLevelKey = 13
)

// NSWindowLevel is the level enum of ffi.rs. Upstream uses the keys of the levels as
// if they were the levels, so a floating window is on level 5 and not on 3.
type NSWindowLevel int

const (
	BelowNormalWindowLevel   NSWindowLevel = kCGBaseWindowLevelKey - 1
	NSNormalWindowLevel      NSWindowLevel = kCGBaseWindowLevelKey
	NSFloatingWindowLevel    NSWindowLevel = kCGFloatingWindowLevelKey
	NSTornOffMenuWindowLevel NSWindowLevel = kCGTornOffMenuWindowLevelKey
	NSModalPanelWindowLevel  NSWindowLevel = kCGModalPanelWindowLevelKey
	NSMainMenuWindowLevel    NSWindowLevel = kCGMainMenuWindowLevelKey
	NSStatusWindowLevel      NSWindowLevel = kCGStatusWindowLevelKey
	NSPopUpMenuWindowLevel   NSWindowLevel = kCGPopUpMenuWindowLevelKey
	NSScreenSaverWindowLevel NSWindowLevel = kCGScreenSaverWindowLevelKey
)

const (
	kCGErrorSuccess  = 0
	kCVReturnSuccess = 0

	kCGDisplayFadeReservationInvalidToken uint32 = 0

	kCGDisplayBlendNormal     float32 = 0
	kCGDisplayBlendSolidColor float32 = 1

	io16BitDirectPixels  = "-RRRRRGGGGGBBBBB"
	io32BitDirectPixels  = "--------RRRRRRRRGGGGGGGGBBBBBBBB"
	kIO30BitDirectPixels = "--RRRRRRRRRRGGGGGGGGGGBBBBBBBBBB"

	kCVTimeIsIndefinite int32 = 1 << 0
)

// CGDisplayModeRef is a retain counted display mode.
type CGDisplayModeRef uintptr

// CVTime is a time in units of 1/TimeScale seconds.
type CVTime struct {
	TimeValue int64
	TimeScale int32
	Flags     int32
}
