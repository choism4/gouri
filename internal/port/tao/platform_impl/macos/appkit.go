// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Not in upstream: the system calls the translated files make, behind one interface.

package macos

// appkit is what the translation needs from the Objective-C runtime, AppKit,
// Core Graphics and Core Video. Each method is one native call, or one with the
// strings and arrays it takes.
//
// A method that returns an ID returns a reference the caller owns and must Release,
// or 0. This is what Retained is in objc2, also for getters. No method keeps an ID it
// is given unless it says so.
//
// Everything about windows, views, screens and the application is for the main thread
// only. Retain, Release, RunOnMain, ExecAsync, PerformThemeChangeOnMainThread and the
// Display and CGDisplayMode functions work on every thread.
type appkit interface {
	Retain(ID) ID
	Release(ID) // nothing for 0
	AutoreleasePool(func())

	IsMainThread() bool
	// RunOnMain runs fn on the main thread in an autorelease pool and waits for it. The
	// error is ErrThreadGone if fn has not run and never will.
	RunOnMain(fn func()) error
	// ExecAsync queues fn for the main thread, in an autorelease pool. It never runs it
	// at once. With an error, fn will not run.
	ExecAsync(fn func()) error

	// The classes of this package. Init consumes the reference from Alloc, as in
	// Objective-C, and returns the one to use instead, or 0.
	AllocTaoWindow() ID
	InitTaoWindow(window ID, contentRect NSRect, style NSWindowStyleMask) ID
	AllocTaoView() ID
	InitTaoView(ID) ID
	AllocTaoWindowDelegate() ID
	InitTaoWindowDelegate(ID) ID

	// TaoWindow's calls to super.
	WindowSuperSetStyleMask(window ID, mask NSWindowStyleMask)
	WindowSuperSendEvent(window, event ID)
	WindowSuperClose(window ID)

	WindowSetReleasedWhenClosed(window ID, on bool)
	WindowSetTitle(window ID, title string)
	WindowTitle(window ID) string
	WindowSetAcceptsMouseMovedEvents(window ID, on bool)
	WindowSetTitlebarAppearsTransparent(window ID, on bool)
	WindowSetTitleVisibility(window ID, visibility int)
	WindowStandardWindowButton(window ID, button NSWindowButton) ID
	WindowSetMovableByWindowBackground(window ID, on bool)
	WindowIsMovableByWindowBackground(window ID) bool
	WindowPerformWindowDrag(window, event ID)
	WindowSetLevel(window ID, level int)
	WindowLevel(window ID) int
	WindowSetSharingType(window ID, sharing int)
	WindowSetResizeIncrements(window ID, size NSSize)
	WindowAddChildWindow(parent, child ID, ordered int)
	SetAllowsAutomaticWindowTabbing(on bool)
	AllowsAutomaticWindowTabbing() bool
	WindowSetTabbingIdentifier(window ID, identifier string)
	WindowTabbingIdentifier(window ID) string
	WindowSetHasShadow(window ID, on bool)
	WindowHasShadow(window ID) bool
	WindowCenter(window ID)
	WindowSetContentView(window, view ID) // the window retains the view
	WindowContentView(window ID) ID
	WindowSetInitialFirstResponder(window, view ID)
	WindowMakeFirstResponder(window, view ID)
	WindowBackingScaleFactor(window ID) float64
	WindowSetOpaque(window ID, on bool)
	WindowSetBackgroundColor(window, color ID) // the window retains the colour
	WindowRegisterForDraggedFilenames(window ID)
	WindowSetDelegate(window, delegate ID) // weak
	WindowMakeKeyAndOrderFront(window ID)
	WindowOrderFront(window ID)
	WindowOrderOut(window ID)
	WindowClose(window ID)
	WindowSetStyleMask(window ID, mask NSWindowStyleMask)
	WindowStyleMask(window ID) NSWindowStyleMask
	WindowIsMiniaturized(window ID) bool
	WindowIsVisible(window ID) bool
	WindowIsKeyWindow(window ID) bool
	WindowIsZoomed(window ID) bool
	WindowZoom(window ID)
	WindowToggleFullScreen(window ID)
	// WindowToggleFullScreenAfterDelay retains the window until it has toggled it.
	WindowToggleFullScreenAfterDelay(window ID, seconds float64)
	WindowCancelToggleFullScreen(window ID) // what is still waiting
	WindowFrame(window ID) NSRect
	WindowContentRectForFrameRect(window ID, frame NSRect) NSRect
	WindowSetFrameTopLeftPoint(window ID, point NSPoint)
	WindowSetContentSize(window ID, size NSSize)
	WindowSetMinSize(window ID, size NSSize)
	WindowSetMaxSize(window ID, size NSSize)
	WindowSetFrameDisplay(window ID, frame NSRect, display bool)
	WindowSetFrameDisplayAnimate(window ID, frame NSRect, display, animate bool)
	WindowInvalidateCursorRectsForView(window, view ID)
	WindowSetIgnoresMouseEvents(window ID, on bool)
	WindowScreen(window ID) ID
	WindowMiniaturize(window, sender ID)
	WindowDeminiaturize(window, sender ID)
	WindowIsResizable(window ID) bool
	WindowIsMiniaturizable(window ID) bool
	WindowHasCloseBox(window ID) bool
	WindowCollectionBehavior(window ID) uint
	WindowSetCollectionBehavior(window ID, behavior uint)
	WindowSetMovable(window ID, on bool)
	WindowSetDocumentEdited(window ID, on bool)
	WindowIsDocumentEdited(window ID) bool

	ViewSetWantsBestResolutionOpenGLSurface(view ID, on bool)
	ViewSetWantsLayer(view ID, on bool)
	ViewSetPostsFrameChangedNotifications(view ID, on bool)
	// ViewObserveFrameChanges calls frameDidChange: on the view. The centre does not
	// retain it.
	ViewObserveFrameChanges(view ID)
	ViewFrame(view ID) NSRect
	ViewSetFrame(view ID, frame NSRect)
	ViewSetFrameOrigin(view ID, origin NSPoint)
	ViewSuperview(view ID) ID
	ViewSetHidden(view ID, on bool)
	ViewVisibleRect(view ID) NSRect
	ViewBounds(view ID) NSRect
	ViewAddTrackingRect(view ID, rect NSRect) int
	ViewRemoveTrackingRect(view ID, tag int)
	ViewAddCursorRect(view ID, rect NSRect, cursor ID)
	ControlSetEnabled(control ID, on bool)
	ControlIsEnabled(control ID) bool

	AppPresentationOptions() NSApplicationPresentationOptions
	AppSetPresentationOptions(NSApplicationPresentationOptions)
	AppActivateIgnoringOtherApps(on bool)
	AppCurrentEvent() ID
	AppRequestUserAttention(kind int)
	AppRespondsToEffectiveAppearance() bool
	// AppBestMatchForEffectiveAppearance is "" if nothing matches.
	AppBestMatchForEffectiveAppearance(names []string) string
	AppSetAppearanceNamed(name string) // "" for the one of the system
	AppSetDockBadgeLabel(label *string)
	AppOrderFrontCharacterPalette()
	AppKitVersionNumber() float64

	EventType(event ID) int
	// EventLeftMouseDownFrom makes a left mouse down at the pointer with the modifiers,
	// time and window number of event.
	EventLeftMouseDownFrom(event ID) ID
	EventMouseLocation() NSPoint

	Screens() []ID // each one owned by the caller
	MainScreen() ID
	ScreenFrame(screen ID) NSRect
	ScreenVisibleFrame(screen ID) NSRect
	ScreenBackingScaleFactor(screen ID) float64
	// ScreenNumber is NSScreenNumber in the device description, false if it has none.
	ScreenNumber(screen ID) (uint32, bool)
	IsEqual(a, b ID) bool

	ColorWithRGBA(r, g, b, a float64) ID
	ColorClear() ID

	NewInputContext(view ID) ID
	InputContextInvalidateCharacterCoordinates(context ID)

	// ObserveThemeChanges calls effectiveAppearanceDidChange: on the delegate. The centre
	// does not retain it.
	ObserveThemeChanges(delegate ID)
	// PerformThemeChangeOnMainThread queues effectiveAppearanceDidChangedOnMainThread:. The
	// delegate is retained until it has run.
	PerformThemeChangeOnMainThread(delegate ID)

	// DraggingFilenames is empty if the pasteboard carries no files.
	DraggingFilenames(sender ID) []string

	CursorRespondsTo(selector string) bool
	CursorNamed(selector string) ID
	CursorWithImage(image ID, hotSpot NSPoint) ID
	ImageByReferencingFile(path string) ID
	ImageWithData(data []byte) ID
	// PlistNumbers reads numbers from a property list. Missing ones are 0; false means there
	// is no such file.
	PlistNumbers(path string, keys ...string) ([]float64, bool)

	DisplayMain() uint32
	DisplaysActive() (ids []uint32, cgError int32)
	DisplayPixelsHigh(display uint32) uint
	DisplayPixelsWide(display uint32) uint
	DisplayBounds(display uint32) NSRect
	DisplayModelNumber(display uint32) uint32
	// DisplayUUID is false if there is no such display.
	DisplayUUID(display uint32) ([16]byte, bool)
	DisplayCapture(display uint32) int32
	DisplayRelease(display uint32) int32
	DisplayRestorePermanentConfiguration()
	DisplaySetMode(display uint32, mode CGDisplayModeRef) int32
	DisplayAcquireFadeReservation(seconds float32) (token uint32, cgError int32)
	DisplayFade(token uint32, duration, startBlend, endBlend float32, synchronous bool)
	DisplayReleaseFadeReservation(token uint32)
	DisplayShieldingWindowLevel() int32
	DisplayAssociateMouseAndCursorPosition(on bool) int32
	DisplayWarpMouseCursorPosition(point NSPoint) int32

	// DisplayCopyAllModes returns an array the caller owns; its elements belong to it.
	DisplayCopyAllModes(display uint32) ID
	ArrayCount(array ID) int
	ArrayMode(array ID, index int) CGDisplayModeRef
	CFRelease(ID)
	ModeRetain(CGDisplayModeRef)
	ModeRelease(CGDisplayModeRef)
	ModePixelWidth(CGDisplayModeRef) uint
	ModePixelHeight(CGDisplayModeRef) uint
	ModeRefreshRate(CGDisplayModeRef) float64
	ModePixelEncoding(CGDisplayModeRef) string

	DisplayLinkCreate(display uint32) (link uintptr, cvReturn int32)
	DisplayLinkNominalRefreshPeriod(link uintptr) CVTime
	DisplayLinkRelease(link uintptr)
}

// sys is replaced in tests.
var sys appkit = native()
