// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/ffi.rs.
// Only 64-bit Apple targets are supported. Native calls bind in the app package.
package ios

import (
	p "github.com/choism4/gouri/internal/port/tao/platform"
	"strings"
)

type ID = uintptr
type BOOL = bool

const (
	YES = true
	NO  = false
)

type CGFloat = float64
type NSInteger = int
type NSUInteger = uint
type NSOperatingSystemVersion struct{ Major, Minor, Patch NSInteger }
type CGPoint struct{ X, Y CGFloat }
type CGSize struct{ Width, Height CGFloat }

func NewCGSize(width, height float64) CGSize { return CGSize{width, height} }

type CGRect struct {
	Origin CGPoint
	Size   CGSize
}

func NewCGRect(origin CGPoint, size CGSize) CGRect { return CGRect{origin, size} }

type UIEdgeInsets struct{ Top, Left, Bottom, Right CGFloat }

type UITouchPhase NSInteger

const (
	Began UITouchPhase = iota
	Moved
	Stationary
	Ended
	Cancelled
)

type UIForceTouchCapability NSInteger

const (
	Unknown UIForceTouchCapability = iota
	Unavailable
	Available
)

type UITouchType NSInteger

const (
	Direct UITouchType = iota
	Indirect
	Pencil
)

type UIUserInterfaceIdiom NSInteger

const (
	Unspecified UIUserInterfaceIdiom = iota - 1
	Phone
	Pad
	TV
	CarPlay
)

func FromIdiom(i p.Idiom) UIUserInterfaceIdiom {
	if i > p.CarPlay {
		panic("invalid Idiom")
	}
	return UIUserInterfaceIdiom(i) - 1
}
func (i UIUserInterfaceIdiom) Idiom() p.Idiom {
	if i < Unspecified || i > CarPlay {
		panic("unreachable UIUserInterfaceIdiom")
	}
	return p.Idiom(i + 1)
}

type UIInterfaceOrientationMask NSUInteger

const (
	Portrait           UIInterfaceOrientationMask = 1 << 1
	PortraitUpsideDown UIInterfaceOrientationMask = 1 << 2
	LandscapeLeft      UIInterfaceOrientationMask = 1 << 4
	LandscapeRight     UIInterfaceOrientationMask = 1 << 3
	Landscape                                     = LandscapeLeft | LandscapeRight
	AllButUpsideDown                              = Landscape | Portrait
	All                                           = AllButUpsideDown | PortraitUpsideDown
)

func FromValidOrientationsIdiom(o p.ValidOrientations, i p.Idiom) UIInterfaceOrientationMask {
	switch o {
	case p.LandscapeAndPortrait:
		if i == p.Phone {
			return AllButUpsideDown
		}
		return All
	case p.Landscape:
		return Landscape
	case p.Portrait:
		if i == p.Phone {
			return Portrait
		}
		return Portrait | PortraitUpsideDown
	default:
		panic("invalid ValidOrientations")
	}
}

type UIRectEdge NSUInteger

func FromScreenEdge(e p.ScreenEdge) UIRectEdge {
	if e & ^p.EdgeAll != 0 {
		panic("invalid ScreenEdge")
	}
	return UIRectEdge(e)
}
func (e UIRectEdge) ScreenEdge() p.ScreenEdge {
	if e > 255 {
		panic("invalid UIRectEdge")
	}
	if e & ^UIRectEdge(p.EdgeAll) != 0 {
		panic("invalid ScreenEdge")
	}
	return p.ScreenEdge(e)
}

type UIScreenOverscanCompensation NSInteger

const (
	Scale UIScreenOverscanCompensation = iota
	InsetBounds
	None
)

// ObjC type encodings on both supported 64-bit ABIs.
const (
	NSIntegerEncoding  = "q"
	NSUIntegerEncoding = "Q"
	VersionEncoding    = "{?=qqq}"
	PointEncoding      = "{CGPoint=dd}"
	SizeEncoding       = "{CGSize=dd}"
	RectEncoding       = "{CGRect={CGPoint=dd}{CGSize=dd}}"
	InsetsEncoding     = "{UIEdgeInsets=dddd}"
)

type Boolean = uint8
type CFAllocatorRef = uintptr
type CFRunLoopRef = uintptr
type CFStringRef = uintptr
type CFRunLoopMode = CFStringRef
type CFRunLoopObserverRef = uintptr
type CFRunLoopTimerRef = uintptr
type CFRunLoopSourceRef = uintptr
type CFHashCode = uint
type CFIndex = int
type CFOptionFlags = uint
type CFRunLoopActivity = CFOptionFlags
type CFTimeInterval = float64
type CFAbsoluteTime = CFTimeInterval

const (
	// Upstream uses zero even though Apple's entry flag is nonzero.
	RunLoopEntry         CFRunLoopActivity = 0
	RunLoopBeforeWaiting CFRunLoopActivity = 1 << 5
	RunLoopAfterWaiting  CFRunLoopActivity = 1 << 6
	RunLoopExit          CFRunLoopActivity = 1 << 7
)

// All callback slots hold native function addresses. Info is native storage or
// an opaque token. No Go pointer may be retained by CoreFoundation.
type CFRunLoopSourceContext struct {
	Version                                                                        CFIndex
	Info, Retain, Release, CopyDescription, Equal, Hash, Schedule, Cancel, Perform uintptr
}
type CFRunLoopObserverContext = uintptr
type CFRunLoopTimerContext = uintptr
type CFRunLoopObserverCallBack = func(CFRunLoopObserverRef, CFRunLoopActivity, uintptr)
type CFRunLoopTimerCallBack = func(CFRunLoopTimerRef, uintptr)
type Frameworks struct {
	DefaultMode, CommonModes      CFRunLoopMode
	UIApplicationMain             func(int32, uintptr, ID, ID) int32
	CFRunLoopGetMain              func() CFRunLoopRef
	CFRunLoopWakeUp               func(CFRunLoopRef)
	CFRunLoopObserverCreate       func(CFAllocatorRef, CFOptionFlags, Boolean, CFIndex, uintptr, CFRunLoopObserverContext) CFRunLoopObserverRef
	CFRunLoopAddObserver          func(CFRunLoopRef, CFRunLoopObserverRef, CFRunLoopMode)
	CFRunLoopTimerCreate          func(CFAllocatorRef, CFAbsoluteTime, CFTimeInterval, CFOptionFlags, CFIndex, uintptr, CFRunLoopTimerContext) CFRunLoopTimerRef
	CFRunLoopAddTimer             func(CFRunLoopRef, CFRunLoopTimerRef, CFRunLoopMode)
	CFRunLoopTimerSetNextFireDate func(CFRunLoopTimerRef, CFAbsoluteTime)
	CFRunLoopTimerInvalidate      func(CFRunLoopTimerRef)
	CFRunLoopSourceCreate         func(CFAllocatorRef, CFIndex, *CFRunLoopSourceContext) CFRunLoopSourceRef
	CFRunLoopAddSource            func(CFRunLoopRef, CFRunLoopSourceRef, CFRunLoopMode)
	CFRunLoopSourceInvalidate     func(CFRunLoopSourceRef)
	CFRunLoopSourceSignal         func(CFRunLoopSourceRef)
	CFAbsoluteTimeGetCurrent      func() CFAbsoluteTime
	CFRelease                     func(uintptr)
}

// NSStringRust keeps tao's name to avoid an ambiguous NSString in Xcode.
type NSStringRust struct {
	Alloc                   func() ID
	InitWithUTF8String      func(ID, string) ID
	StringByAppendingString func(ID, ID) ID
	UTF8String              func(ID) string
}

func (s NSStringRust) InitStr(receiver ID, value string) ID {
	if strings.IndexByte(value, 0) >= 0 {
		panic("interior NUL")
	}
	return s.InitWithUTF8String(receiver, value)
}
