// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Not in upstream, where the objc2 crates and the extern blocks of ffi.rs do this: the real
// system calls. No decision is made here, so that everything else runs in tests.

//go:build darwin && !ios

package macos

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

// cocoa is the real appkit. Nothing is loaded before its first use.
type cocoa struct{}

func native() appkit { return cocoa{} }

func obj(id ID) pureobjc.ID { return pureobjc.ID(id) }

// send sends a message whose result, if it has one, is an object that is not owned.
func send(to ID, sel string, args ...any) pureobjc.ID {
	return pureobjc.Send[pureobjc.ID](obj(to), objc.Sel(sel), args...)
}

func get[T any](to ID, sel string, args ...any) T {
	return pureobjc.Send[T](obj(to), objc.Sel(sel), args...)
}

// owned makes the result of a getter a reference of the caller.
func owned(id pureobjc.ID) ID { return ID(objc.Retain(id)) }

func class(name string) ID { return ID(objc.Class(name)) }

func app() ID { return ID(send(class("NSApplication"), "sharedApplication")) }

func (cocoa) Retain(id ID) ID          { return owned(obj(id)) }
func (cocoa) Release(id ID)            { objc.Release(obj(id)) }
func (cocoa) AutoreleasePool(f func()) { objc.AutoreleasePool(f) }
func (cocoa) IsMainThread() bool       { return objc.IsMainThread() }

// RunOnMain waits, like upstream, also when the loop of the main thread has ended and fn will
// never run. Only the event loop (slice M2) can know that and return ErrThreadGone.
func (cocoa) RunOnMain(fn func()) error {
	if err := objc.LoadFrameworks(); err != nil {
		return fmt.Errorf("%w: %w", ErrThreadGone, err)
	}
	objc.DispatchMainSync(fn)
	return nil
}

func (cocoa) ExecAsync(fn func()) error {
	if err := objc.LoadFrameworks(); err != nil {
		return err
	}
	objc.DispatchMainAsync(fn)
	return nil
}

// classes are registered once, with the first object.
var classes = sync.OnceValue(func() (c struct {
	window, view, delegate pureobjc.Class
	err                    error
}) {
	type id = pureobjc.ID
	type sel = pureobjc.SEL
	if c.err = objc.LoadFrameworks(); c.err != nil {
		return c
	}
	register := func(name, super string, dealloc func(ID), protocols []string, methods ...pureobjc.MethodDef) pureobjc.Class {
		superclass := objc.Class(super)
		methods = append(methods, pureobjc.MethodDef{Cmd: objc.Sel("dealloc"), Fn: func(self id, cmd sel) {
			dealloc(ID(self))
			objc.SendSuperVoid(self, superclass, cmd)
		}})
		var adopted []*pureobjc.Protocol
		for _, p := range protocols {
			if protocol := pureobjc.GetProtocol(p); protocol != nil {
				adopted = append(adopted, protocol)
			}
		}
		cls, err := pureobjc.RegisterClass(name, superclass, adopted, nil, methods)
		c.err = errors.Join(c.err, err)
		return cls
	}
	method := func(name string, fn any) pureobjc.MethodDef {
		return pureobjc.MethodDef{Cmd: objc.Sel(name), Fn: fn}
	}
	// notified is for the methods that take one object and do not look at it.
	notified := func(name string, fn func(ID)) pureobjc.MethodDef {
		return method(name, func(self id, _ sel, _ id) { fn(ID(self)) })
	}

	c.window = register("TaoWindow", "NSWindow", deallocWindow, nil,
		method("setStyleMask:", func(self id, _ sel, mask uint) { windowSetStyleMask(ID(self), NSWindowStyleMask(mask)) }),
		method("canBecomeMainWindow", func(self id, _ sel) bool { return windowCanBecomeMain(ID(self)) }),
		method("canBecomeKeyWindow", func(self id, _ sel) bool { return windowCanBecomeKey(ID(self)) }),
		method("close", func(self id, _ sel) { windowClose(ID(self)) }),
		method("sendEvent:", func(self id, _ sel, event id) { windowSendEvent(ID(self), ID(event)) }),
	)
	// These come from a key, from the emoji palette or from dictation. Slice M5 handles them.
	ignored := method
	c.view = register("TaoView", "NSView", deallocView, []string{"NSTextInputClient"},
		method("viewDidMoveToWindow", func(self id, _ sel) { viewDidMoveToWindow(ID(self)) }),
		notified("frameDidChange:", viewFrameDidChange),
		method("drawRect:", func(self id, _ sel, _ objc.NSRect) { viewDrawRect(ID(self)) }),
		method("acceptsFirstResponder", func(self id, _ sel) bool { return viewAcceptsFirstResponder(ID(self)) }),
		method("resetCursorRects", func(self id, _ sel) { viewResetCursorRects(ID(self)) }),
		method("selectedRange", func(self id, _ sel) NSRange { return viewSelectedRange(ID(self)) }),
		method("validAttributesForMarkedText", func(id, sel) id { return send(class("NSArray"), "array") }),
		method("attributedSubstringForProposedRange:actualRange:", func(_ id, _ sel, _ NSRange, _ uintptr) id { return 0 }),
		method("characterIndexForPoint:", func(self id, _ sel, p NSPoint) uint { return viewCharacterIndexForPoint(ID(self), p) }),
		method("firstRectForCharacterRange:actualRange:", func(self id, _ sel, _ NSRange, _ uintptr) NSRect {
			return viewFirstRectForCharacterRange(ID(self))
		}),
		ignored("hasMarkedText", func(id, sel) bool { return false }),
		ignored("markedRange", func(id, sel) NSRange { return emptyRange }),
		ignored("setMarkedText:selectedRange:replacementRange:", func(id, sel, id, NSRange, NSRange) {}),
		ignored("unmarkText", func(id, sel) {}),
		ignored("insertText:replacementRange:", func(id, sel, id, NSRange) {}),
		ignored("doCommandBySelector:", func(id, sel, sel) {}),
	)
	c.delegate = register("TaoWindowDelegate", "NSObject", deallocDelegate, []string{"NSWindowDelegate", "NSDraggingDestination"},
		method("windowShouldClose:", func(self id, _ sel, _ id) bool { return delegateWindowShouldClose(ID(self)) }),
		notified("windowWillClose:", delegateWindowWillClose),
		notified("windowDidResize:", delegateWindowDidResize),
		notified("windowDidMove:", delegateWindowDidMove),
		notified("windowDidChangeBackingProperties:", delegateWindowDidChangeBackingProperties),
		notified("windowDidBecomeKey:", delegateWindowDidBecomeKey),
		notified("windowDidResignKey:", delegateWindowDidResignKey),
		notified("windowWillEnterFullScreen:", delegateWindowWillEnterFullScreen),
		notified("windowWillExitFullScreen:", delegateWindowWillExitFullScreen),
		method("window:willUseFullScreenPresentationOptions:", func(self id, _ sel, _ id, options uint) uint {
			return uint(delegateWindowWillUseFullScreenPresentationOptions(ID(self), NSApplicationPresentationOptions(options)))
		}),
		notified("windowDidEnterFullScreen:", delegateWindowDidEnterFullScreen),
		notified("windowDidExitFullScreen:", delegateWindowDidExitFullScreen),
		notified("windowDidFailToEnterFullScreen:", delegateWindowDidFailToEnterFullScreen),
		method("draggingEntered:", func(self id, _ sel, sender id) uint { return delegateDraggingEntered(ID(self), ID(sender)) }),
		method("prepareForDragOperation:", func(self id, _ sel, _ id) bool { return delegatePrepareForDragOperation(ID(self)) }),
		method("performDragOperation:", func(self id, _ sel, sender id) bool { return delegatePerformDragOperation(ID(self), ID(sender)) }),
		notified("concludeDragOperation:", delegateConcludeDragOperation),
		notified("draggingExited:", delegateDraggingExited),
		method("markIsCheckingZoomedIn", func(self id, _ sel) { delegateMarkIsCheckingZoomedIn(ID(self)) }),
		method("clearIsCheckingZoomedIn", func(self id, _ sel) { delegateClearIsCheckingZoomedIn(ID(self)) }),
		notified("effectiveAppearanceDidChange:", delegateEffectiveAppearanceDidChange),
		notified("effectiveAppearanceDidChangedOnMainThread:", delegateEffectiveAppearanceDidChangedOnMainThread),
	)
	return c
})

func alloc(of func() (pureobjc.Class, error)) ID {
	cls, err := of()
	if err != nil {
		// Not a state of the window: the class is defined wrongly, or taken.
		panic(fmt.Sprintf("tao: classes not registered: %v", err))
	}
	return ID(send(ID(cls), "alloc"))
}

func (cocoa) AllocTaoWindow() ID {
	return alloc(func() (pureobjc.Class, error) { return classes().window, classes().err })
}

func (cocoa) InitTaoWindow(window ID, contentRect NSRect, style NSWindowStyleMask) ID {
	const NSBackingStoreBuffered = uint(2)
	return ID(send(window, "initWithContentRect:styleMask:backing:defer:", contentRect, style, NSBackingStoreBuffered, false))
}

func (cocoa) AllocTaoView() ID {
	return alloc(func() (pureobjc.Class, error) { return classes().view, classes().err })
}

func (cocoa) InitTaoView(view ID) ID { return ID(send(view, "init")) }

func (cocoa) AllocTaoWindowDelegate() ID {
	return alloc(func() (pureobjc.Class, error) { return classes().delegate, classes().err })
}

func (cocoa) InitTaoWindowDelegate(delegate ID) ID { return ID(send(delegate, "init")) }

func (cocoa) WindowSuperSetStyleMask(window ID, mask NSWindowStyleMask) {
	objc.SendSuperUintptrWithID(obj(window), objc.Class("NSWindow"), objc.Sel("setStyleMask:"), pureobjc.ID(mask))
}

func (cocoa) WindowSuperSendEvent(window, event ID) {
	objc.SendSuperUintptrWithID(obj(window), objc.Class("NSWindow"), objc.Sel("sendEvent:"), obj(event))
}

func (cocoa) WindowSuperClose(window ID) {
	objc.SendSuperVoid(obj(window), objc.Class("NSWindow"), objc.Sel("close"))
}

// These are one message each.

func (cocoa) WindowSetReleasedWhenClosed(window ID, on bool) {
	send(window, "setReleasedWhenClosed:", on)
}
func (cocoa) WindowSetAcceptsMouseMovedEvents(window ID, on bool) {
	send(window, "setAcceptsMouseMovedEvents:", on)
}
func (cocoa) WindowSetTitlebarAppearsTransparent(window ID, on bool) {
	send(window, "setTitlebarAppearsTransparent:", on)
}
func (cocoa) WindowSetTitleVisibility(window ID, visibility int) {
	send(window, "setTitleVisibility:", visibility)
}
func (cocoa) WindowSetMovableByWindowBackground(window ID, on bool) {
	send(window, "setMovableByWindowBackground:", on)
}
func (cocoa) WindowPerformWindowDrag(window, event ID) {
	send(window, "performWindowDragWithEvent:", obj(event))
}
func (cocoa) WindowSetLevel(window ID, level int)         { send(window, "setLevel:", level) }
func (cocoa) WindowSetSharingType(window ID, sharing int) { send(window, "setSharingType:", sharing) }
func (cocoa) WindowSetResizeIncrements(window ID, size NSSize) {
	send(window, "setResizeIncrements:", size)
}
func (cocoa) WindowAddChildWindow(parent, child ID, ordered int) {
	send(parent, "addChildWindow:ordered:", obj(child), ordered)
}
func (cocoa) WindowSetHasShadow(window ID, on bool) { send(window, "setHasShadow:", on) }
func (cocoa) WindowCenter(window ID)                { send(window, "center") }
func (cocoa) WindowSetContentView(window, view ID)  { send(window, "setContentView:", obj(view)) }
func (cocoa) WindowSetInitialFirstResponder(window, view ID) {
	send(window, "setInitialFirstResponder:", obj(view))
}
func (cocoa) WindowMakeFirstResponder(window, view ID) {
	send(window, "makeFirstResponder:", obj(view))
}
func (cocoa) WindowSetOpaque(window ID, on bool) { send(window, "setOpaque:", on) }
func (cocoa) WindowSetBackgroundColor(window, color ID) {
	send(window, "setBackgroundColor:", obj(color))
}
func (cocoa) WindowSetDelegate(window, delegate ID) { send(window, "setDelegate:", obj(delegate)) }
func (cocoa) WindowMakeKeyAndOrderFront(window ID)  { send(window, "makeKeyAndOrderFront:", obj(0)) }
func (cocoa) WindowOrderFront(window ID)            { send(window, "orderFront:", obj(0)) }
func (cocoa) WindowOrderOut(window ID)              { send(window, "orderOut:", obj(0)) }
func (cocoa) WindowClose(window ID)                 { send(window, "close") }
func (cocoa) WindowSetStyleMask(window ID, mask NSWindowStyleMask) {
	send(window, "setStyleMask:", mask)
}
func (cocoa) WindowZoom(window ID)             { send(window, "zoom:", obj(0)) }
func (cocoa) WindowToggleFullScreen(window ID) { send(window, "toggleFullScreen:", obj(0)) }
func (cocoa) WindowSetFrameTopLeftPoint(window ID, point NSPoint) {
	send(window, "setFrameTopLeftPoint:", point)
}
func (cocoa) WindowSetContentSize(window ID, size NSSize) { send(window, "setContentSize:", size) }
func (cocoa) WindowSetMinSize(window ID, size NSSize)     { send(window, "setMinSize:", size) }
func (cocoa) WindowSetMaxSize(window ID, size NSSize)     { send(window, "setMaxSize:", size) }
func (cocoa) WindowSetFrameDisplay(window ID, frame NSRect, display bool) {
	send(window, "setFrame:display:", frame, display)
}
func (cocoa) WindowSetFrameDisplayAnimate(window ID, frame NSRect, display, animate bool) {
	send(window, "setFrame:display:animate:", frame, display, animate)
}
func (cocoa) WindowInvalidateCursorRectsForView(window, view ID) {
	send(window, "invalidateCursorRectsForView:", obj(view))
}
func (cocoa) WindowSetIgnoresMouseEvents(window ID, on bool) {
	send(window, "setIgnoresMouseEvents:", on)
}
func (cocoa) WindowMiniaturize(window, sender ID)   { send(window, "miniaturize:", obj(sender)) }
func (cocoa) WindowDeminiaturize(window, sender ID) { send(window, "deminiaturize:", obj(sender)) }
func (cocoa) WindowSetCollectionBehavior(window ID, behavior uint) {
	send(window, "setCollectionBehavior:", behavior)
}
func (cocoa) WindowSetMovable(window ID, on bool)        { send(window, "setMovable:", on) }
func (cocoa) WindowSetDocumentEdited(window ID, on bool) { send(window, "setDocumentEdited:", on) }
func (cocoa) ViewSetWantsBestResolutionOpenGLSurface(view ID, on bool) {
	send(view, "setWantsBestResolutionOpenGLSurface:", on)
}
func (cocoa) ViewSetWantsLayer(view ID, on bool) { send(view, "setWantsLayer:", on) }
func (cocoa) ViewSetPostsFrameChangedNotifications(view ID, on bool) {
	send(view, "setPostsFrameChangedNotifications:", on)
}
func (cocoa) ViewSetFrame(view ID, frame NSRect)         { send(view, "setFrame:", frame) }
func (cocoa) ViewSetFrameOrigin(view ID, origin NSPoint) { send(view, "setFrameOrigin:", origin) }
func (cocoa) ViewSetHidden(view ID, on bool)             { send(view, "setHidden:", on) }
func (cocoa) ViewRemoveTrackingRect(view ID, tag int)    { send(view, "removeTrackingRect:", tag) }
func (cocoa) ViewAddCursorRect(view ID, rect NSRect, cursor ID) {
	send(view, "addCursorRect:cursor:", rect, obj(cursor))
}
func (cocoa) ControlSetEnabled(control ID, on bool) { send(control, "setEnabled:", on) }
func (cocoa) InputContextInvalidateCharacterCoordinates(context ID) {
	send(context, "invalidateCharacterCoordinates")
}
func (cocoa) WindowStandardWindowButton(window ID, button NSWindowButton) ID {
	return owned(send(window, "standardWindowButton:", button))
}
func (cocoa) WindowIsMovableByWindowBackground(window ID) bool {
	return get[bool](window, "isMovableByWindowBackground")
}
func (cocoa) WindowLevel(window ID) int      { return get[int](window, "level") }
func (cocoa) WindowHasShadow(window ID) bool { return get[bool](window, "hasShadow") }
func (cocoa) WindowContentView(window ID) ID { return owned(send(window, "contentView")) }
func (cocoa) WindowBackingScaleFactor(window ID) float64 {
	return get[float64](window, "backingScaleFactor")
}
func (cocoa) WindowStyleMask(window ID) NSWindowStyleMask {
	return get[NSWindowStyleMask](window, "styleMask")
}
func (cocoa) WindowIsMiniaturized(window ID) bool { return get[bool](window, "isMiniaturized") }
func (cocoa) WindowIsVisible(window ID) bool      { return get[bool](window, "isVisible") }
func (cocoa) WindowIsKeyWindow(window ID) bool    { return get[bool](window, "isKeyWindow") }
func (cocoa) WindowIsZoomed(window ID) bool       { return get[bool](window, "isZoomed") }
func (cocoa) WindowFrame(window ID) NSRect        { return get[NSRect](window, "frame") }
func (cocoa) WindowContentRectForFrameRect(window ID, frame NSRect) NSRect {
	return get[NSRect](window, "contentRectForFrameRect:", frame)
}
func (cocoa) WindowScreen(window ID) ID               { return owned(send(window, "screen")) }
func (cocoa) WindowIsResizable(window ID) bool        { return get[bool](window, "isResizable") }
func (cocoa) WindowIsMiniaturizable(window ID) bool   { return get[bool](window, "isMiniaturizable") }
func (cocoa) WindowHasCloseBox(window ID) bool        { return get[bool](window, "hasCloseBox") }
func (cocoa) WindowCollectionBehavior(window ID) uint { return get[uint](window, "collectionBehavior") }
func (cocoa) WindowIsDocumentEdited(window ID) bool   { return get[bool](window, "isDocumentEdited") }
func (cocoa) ViewFrame(view ID) NSRect                { return get[NSRect](view, "frame") }
func (cocoa) ViewSuperview(view ID) ID                { return owned(send(view, "superview")) }
func (cocoa) ViewVisibleRect(view ID) NSRect          { return get[NSRect](view, "visibleRect") }
func (cocoa) ViewBounds(view ID) NSRect               { return get[NSRect](view, "bounds") }
func (cocoa) ControlIsEnabled(control ID) bool        { return get[bool](control, "isEnabled") }
func (cocoa) EventType(event ID) int                  { return get[int](event, "type") }
func (cocoa) ScreenFrame(screen ID) NSRect            { return get[NSRect](screen, "frame") }
func (cocoa) ScreenVisibleFrame(screen ID) NSRect     { return get[NSRect](screen, "visibleFrame") }
func (cocoa) ScreenBackingScaleFactor(screen ID) float64 {
	return get[float64](screen, "backingScaleFactor")
}

// These have strings, class methods or more than one message.

func (cocoa) WindowSetTitle(window ID, title string) { send(window, "setTitle:", objc.NSString(title)) }
func (cocoa) WindowTitle(window ID) string           { return objc.GoString(send(window, "title")) }

func (cocoa) SetAllowsAutomaticWindowTabbing(on bool) {
	send(class("NSWindow"), "setAllowsAutomaticWindowTabbing:", on)
}

func (cocoa) AllowsAutomaticWindowTabbing() bool {
	return get[bool](class("NSWindow"), "allowsAutomaticWindowTabbing")
}

func (cocoa) WindowSetTabbingIdentifier(window ID, identifier string) {
	send(window, "setTabbingIdentifier:", objc.NSString(identifier))
}

func (cocoa) WindowTabbingIdentifier(window ID) string {
	return objc.GoString(send(window, "tabbingIdentifier"))
}

const filenamesPboardType = "NSFilenamesPboardType"

func (cocoa) WindowRegisterForDraggedFilenames(window ID) {
	send(window, "registerForDraggedTypes:", objc.NSArray(objc.NSString(filenamesPboardType)))
}

func (cocoa) WindowToggleFullScreenAfterDelay(window ID, seconds float64) {
	send(window, "performSelector:withObject:afterDelay:", objc.Sel("toggleFullScreen:"), obj(0), seconds)
}

func (cocoa) WindowCancelToggleFullScreen(window ID) {
	send(class("NSObject"), "cancelPreviousPerformRequestsWithTarget:selector:object:", obj(window), objc.Sel("toggleFullScreen:"), obj(0))
}

func (cocoa) ViewObserveFrameChanges(view ID) {
	send(ID(send(class("NSNotificationCenter"), "defaultCenter")), "addObserver:selector:name:object:",
		obj(view), objc.Sel("frameDidChange:"), objc.NSString("NSViewFrameDidChangeNotification"), obj(view))
}

func (cocoa) ViewAddTrackingRect(view ID, rect NSRect) int {
	return get[int](view, "addTrackingRect:owner:userData:assumeInside:", rect, obj(view), uintptr(0), false)
}

func (cocoa) AppPresentationOptions() NSApplicationPresentationOptions {
	return get[NSApplicationPresentationOptions](app(), "presentationOptions")
}

func (cocoa) AppSetPresentationOptions(options NSApplicationPresentationOptions) {
	send(app(), "setPresentationOptions:", options)
}

func (cocoa) AppActivateIgnoringOtherApps(on bool) {
	send(app(), "activateIgnoringOtherApps:", on)
}

func (cocoa) AppCurrentEvent() ID { return owned(send(app(), "currentEvent")) }

func (cocoa) AppRequestUserAttention(kind int) { send(app(), "requestUserAttention:", kind) }

func (cocoa) AppRespondsToEffectiveAppearance() bool {
	return objc.RespondsToSelector(obj(app()), objc.Sel("effectiveAppearance"))
}

func (cocoa) AppBestMatchForEffectiveAppearance(names []string) string {
	items := make([]pureobjc.ID, len(names))
	for i, name := range names {
		items[i] = objc.NSString(name)
	}
	return objc.GoString(send(ID(send(app(), "effectiveAppearance")), "bestMatchFromAppearancesWithNames:", objc.NSArray(items...)))
}

func (cocoa) AppSetAppearanceNamed(name string) {
	var appearance pureobjc.ID
	if name != "" {
		appearance = send(class("NSAppearance"), "appearanceNamed:", objc.NSString(name))
	}
	send(app(), "setAppearance:", appearance)
}

func (cocoa) AppSetDockBadgeLabel(label *string) {
	var native pureobjc.ID
	if label != nil {
		native = objc.NSString(*label)
	}
	send(ID(send(app(), "dockTile")), "setBadgeLabel:", native)
}

func (cocoa) AppOrderFrontCharacterPalette() { send(app(), "orderFrontCharacterPalette:", obj(0)) }

func (cocoa) AppKitVersionNumber() float64 { return *cg().appKitVersionNumber }

func (cocoa) EventLeftMouseDownFrom(event ID) ID {
	return owned(send(class("NSEvent"),
		"mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:",
		NSEventTypeLeftMouseDown,
		get[NSPoint](class("NSEvent"), "mouseLocation"),
		get[uint](event, "modifierFlags"),
		get[float64](event, "timestamp"),
		get[int](event, "windowNumber"),
		obj(0),
		0, // NSEventSubtypeWindowExposed
		1,
		float32(1),
	))
}

func (cocoa) EventMouseLocation() NSPoint { return get[NSPoint](class("NSEvent"), "mouseLocation") }

func (cocoa) Screens() []ID {
	array := ID(send(class("NSScreen"), "screens"))
	screens := make([]ID, get[uint](array, "count"))
	for i := range screens {
		screens[i] = owned(send(array, "objectAtIndex:", uint(i)))
	}
	return screens
}

func (cocoa) MainScreen() ID { return owned(send(class("NSScreen"), "mainScreen")) }

func (cocoa) ScreenNumber(screen ID) (uint32, bool) {
	number := ID(send(ID(send(screen, "deviceDescription")), "objectForKey:", objc.NSString("NSScreenNumber")))
	if number == 0 {
		return 0, false
	}
	return get[uint32](number, "unsignedIntValue"), true
}

func (cocoa) IsEqual(a, b ID) bool { return get[bool](a, "isEqual:", obj(b)) }

func (cocoa) ColorWithRGBA(r, g, b, a float64) ID {
	return owned(send(class("NSColor"), "colorWithRed:green:blue:alpha:", r, g, b, a))
}

func (cocoa) ColorClear() ID { return owned(send(class("NSColor"), "clearColor")) }

func (cocoa) NewInputContext(view ID) ID {
	return ID(send(ID(send(class("NSTextInputContext"), "alloc")), "initWithClient:", obj(view)))
}

func (cocoa) ObserveThemeChanges(delegate ID) {
	send(ID(send(class("NSDistributedNotificationCenter"), "defaultCenter")), "addObserver:selector:name:object:",
		obj(delegate), objc.Sel("effectiveAppearanceDidChange:"), objc.NSString("AppleInterfaceThemeChangedNotification"), obj(0))
}

func (cocoa) PerformThemeChangeOnMainThread(delegate ID) {
	send(delegate, "performSelectorOnMainThread:withObject:waitUntilDone:",
		objc.Sel("effectiveAppearanceDidChangedOnMainThread:"), obj(0), false)
}

func isKind(id pureobjc.ID, of string) bool {
	return id != 0 && objc.IsKindOfClass(id, objc.Class(of))
}

func (cocoa) DraggingFilenames(sender ID) []string {
	list := send(ID(send(sender, "draggingPasteboard")), "propertyListForType:", objc.NSString(filenamesPboardType))
	if !isKind(list, "NSArray") {
		return nil
	}
	var paths []string
	for i := range get[uint](ID(list), "count") {
		if path := send(ID(list), "objectAtIndex:", i); isKind(path, "NSString") {
			paths = append(paths, objc.GoString(path))
		}
	}
	return paths
}

func (cocoa) CursorRespondsTo(selector string) bool {
	return objc.RespondsToSelector(obj(class("NSCursor")), objc.Sel(selector))
}

func (cocoa) CursorNamed(selector string) ID { return owned(send(class("NSCursor"), selector)) }

func (cocoa) CursorWithImage(image ID, hotSpot NSPoint) ID {
	return ID(send(ID(send(class("NSCursor"), "alloc")), "initWithImage:hotSpot:", obj(image), hotSpot))
}

func (cocoa) ImageByReferencingFile(path string) ID {
	return ID(send(ID(send(class("NSImage"), "alloc")), "initByReferencingFile:", objc.NSString(path)))
}

func (cocoa) ImageWithData(data []byte) ID {
	return ID(send(ID(send(class("NSImage"), "alloc")), "initWithData:", objc.NSData(data)))
}

func (cocoa) PlistNumbers(path string, keys ...string) ([]float64, bool) {
	info := ID(send(class("NSDictionary"), "dictionaryWithContentsOfFile:", objc.NSString(path)))
	if info == 0 {
		return nil, false
	}
	values := make([]float64, len(keys))
	for i, key := range keys {
		if number := send(info, "objectForKey:", objc.NSString(key)); isKind(number, "NSNumber") {
			values[i] = get[float64](ID(number), "doubleValue")
		}
	}
	return values, true
}

// uuidBytes is CFUUIDBytes. 16 bytes come back in the same two registers either way.
type uuidBytes struct{ low, high uint64 }

// coreGraphics are the C functions, from Core Graphics, Core Foundation and Core Video.
type coreGraphics struct {
	appKitVersionNumber *float64

	mainDisplayID                         func() uint32
	getActiveDisplayList                  func(max uint32, displays *uint32, count *uint32) int32
	displayPixelsHigh, displayPixelsWide  func(uint32) uint
	displayBounds                         func(uint32) NSRect
	displayModelNumber                    func(uint32) uint32
	createUUIDFromDisplayID               func(uint32) ID
	uuidGetUUIDBytes                      func(ID) uuidBytes
	displayCapture, displayRelease        func(uint32) int32
	restorePermanentDisplayConfiguration  func()
	displaySetDisplayMode                 func(display uint32, mode CGDisplayModeRef, options uintptr) int32
	acquireDisplayFadeReservation         func(seconds float32, token *uint32) int32
	displayFade                           func(token uint32, duration, start, end, r, g, b float32, synchronous int32) int32
	releaseDisplayFadeReservation         func(uint32) int32
	shieldingWindowLevel                  func() int32
	associateMouseAndMouseCursorPosition  func(int32) int32
	warpMouseCursorPosition               func(NSPoint) int32
	displayCopyAllDisplayModes            func(display uint32, options uintptr) ID
	arrayGetCount                         func(ID) int
	arrayGetValueAtIndex                  func(ID, int) CGDisplayModeRef
	release                               func(ID)
	modeRetain                            func(CGDisplayModeRef) CGDisplayModeRef
	modeRelease                           func(CGDisplayModeRef)
	modeGetPixelWidth, modeGetPixelHeight func(CGDisplayModeRef) uint
	modeGetRefreshRate                    func(CGDisplayModeRef) float64
	modeCopyPixelEncoding                 func(CGDisplayModeRef) ID
	displayLinkCreateWithCGDisplay        func(display uint32, link *uintptr) int32
	displayLinkGetNominalPeriod           func(uintptr) CVTime
	displayLinkRelease                    func(uintptr)
}

var cg = sync.OnceValue(func() *coreGraphics {
	if err := objc.LoadFrameworks(); err != nil {
		panic(err)
	}
	open := func(path string) uintptr {
		lib, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			panic(err)
		}
		return lib
	}
	const frameworks = "/System/Library/Frameworks/"
	// `CGDisplayCreateUUIDFromDisplayID` comes from the `ColorSync` framework, which has
	// always been available as a subframework of `ApplicationServices`.
	services := open(frameworks + "ApplicationServices.framework/ApplicationServices")
	foundation := open(frameworks + "CoreFoundation.framework/CoreFoundation")
	video := open(frameworks + "CoreVideo.framework/CoreVideo")
	kit := open(frameworks + "AppKit.framework/AppKit")

	f := &coreGraphics{}
	version, err := purego.Dlsym(kit, "NSAppKitVersionNumber")
	if err != nil {
		panic(err)
	}
	f.appKitVersionNumber = *(**float64)(unsafe.Pointer(&version))

	for _, fn := range []struct {
		ptr  any
		lib  uintptr
		name string
	}{
		{&f.mainDisplayID, services, "CGMainDisplayID"},
		{&f.getActiveDisplayList, services, "CGGetActiveDisplayList"},
		{&f.displayPixelsHigh, services, "CGDisplayPixelsHigh"},
		{&f.displayPixelsWide, services, "CGDisplayPixelsWide"},
		{&f.displayBounds, services, "CGDisplayBounds"},
		{&f.displayModelNumber, services, "CGDisplayModelNumber"},
		{&f.createUUIDFromDisplayID, services, "CGDisplayCreateUUIDFromDisplayID"},
		{&f.uuidGetUUIDBytes, foundation, "CFUUIDGetUUIDBytes"},
		{&f.displayCapture, services, "CGDisplayCapture"},
		{&f.displayRelease, services, "CGDisplayRelease"},
		{&f.restorePermanentDisplayConfiguration, services, "CGRestorePermanentDisplayConfiguration"},
		{&f.displaySetDisplayMode, services, "CGDisplaySetDisplayMode"},
		{&f.acquireDisplayFadeReservation, services, "CGAcquireDisplayFadeReservation"},
		{&f.displayFade, services, "CGDisplayFade"},
		{&f.releaseDisplayFadeReservation, services, "CGReleaseDisplayFadeReservation"},
		{&f.shieldingWindowLevel, services, "CGShieldingWindowLevel"},
		{&f.associateMouseAndMouseCursorPosition, services, "CGAssociateMouseAndMouseCursorPosition"},
		{&f.warpMouseCursorPosition, services, "CGWarpMouseCursorPosition"},
		{&f.displayCopyAllDisplayModes, services, "CGDisplayCopyAllDisplayModes"},
		{&f.arrayGetCount, foundation, "CFArrayGetCount"},
		{&f.arrayGetValueAtIndex, foundation, "CFArrayGetValueAtIndex"},
		{&f.release, foundation, "CFRelease"},
		{&f.modeRetain, services, "CGDisplayModeRetain"},
		{&f.modeRelease, services, "CGDisplayModeRelease"},
		{&f.modeGetPixelWidth, services, "CGDisplayModeGetPixelWidth"},
		{&f.modeGetPixelHeight, services, "CGDisplayModeGetPixelHeight"},
		{&f.modeGetRefreshRate, services, "CGDisplayModeGetRefreshRate"},
		{&f.modeCopyPixelEncoding, services, "CGDisplayModeCopyPixelEncoding"},
		{&f.displayLinkCreateWithCGDisplay, video, "CVDisplayLinkCreateWithCGDisplay"},
		{&f.displayLinkGetNominalPeriod, video, "CVDisplayLinkGetNominalOutputVideoRefreshPeriod"},
		{&f.displayLinkRelease, video, "CVDisplayLinkRelease"},
	} {
		purego.RegisterLibFunc(fn.ptr, fn.lib, fn.name)
	}
	return f
})

func boolean(on bool) int32 { // boolean_t
	if on {
		return 1
	}
	return 0
}

func (cocoa) DisplayMain() uint32 { return cg().mainDisplayID() }

func (cocoa) DisplaysActive() ([]uint32, int32) {
	var count uint32
	if code := cg().getActiveDisplayList(0, nil, &count); code != kCGErrorSuccess || count == 0 {
		return nil, code
	}
	displays := make([]uint32, count)
	code := cg().getActiveDisplayList(count, &displays[0], &count)
	return displays[:min(int(count), len(displays))], code
}

func (cocoa) DisplayPixelsHigh(display uint32) uint    { return cg().displayPixelsHigh(display) }
func (cocoa) DisplayPixelsWide(display uint32) uint    { return cg().displayPixelsWide(display) }
func (cocoa) DisplayBounds(display uint32) NSRect      { return cg().displayBounds(display) }
func (cocoa) DisplayModelNumber(display uint32) uint32 { return cg().displayModelNumber(display) }
func (cocoa) DisplayCapture(display uint32) int32      { return cg().displayCapture(display) }
func (cocoa) DisplayRelease(display uint32) int32      { return cg().displayRelease(display) }
func (cocoa) DisplayRestorePermanentConfiguration()    { cg().restorePermanentDisplayConfiguration() }
func (cocoa) DisplayReleaseFadeReservation(tok uint32) { cg().releaseDisplayFadeReservation(tok) }
func (cocoa) DisplayShieldingWindowLevel() int32       { return cg().shieldingWindowLevel() }

func (cocoa) DisplayUUID(display uint32) (bytes [16]byte, ok bool) {
	uuid := cg().createUUIDFromDisplayID(display)
	if uuid == 0 {
		return bytes, false
	}
	defer cg().release(uuid)
	v := cg().uuidGetUUIDBytes(uuid)
	binary.LittleEndian.PutUint64(bytes[:8], v.low)
	binary.LittleEndian.PutUint64(bytes[8:], v.high)
	return bytes, true
}

func (cocoa) DisplaySetMode(display uint32, mode CGDisplayModeRef) int32 {
	return cg().displaySetDisplayMode(display, mode, 0)
}

func (cocoa) DisplayAcquireFadeReservation(seconds float32) (token uint32, code int32) {
	code = cg().acquireDisplayFadeReservation(seconds, &token)
	return token, code
}

func (cocoa) DisplayFade(token uint32, duration, startBlend, endBlend float32, synchronous bool) {
	cg().displayFade(token, duration, startBlend, endBlend, 0, 0, 0, boolean(synchronous))
}

func (cocoa) DisplayAssociateMouseAndCursorPosition(on bool) int32 {
	return cg().associateMouseAndMouseCursorPosition(boolean(on))
}

func (cocoa) DisplayWarpMouseCursorPosition(point NSPoint) int32 {
	return cg().warpMouseCursorPosition(point)
}

func (cocoa) DisplayCopyAllModes(display uint32) ID {
	return cg().displayCopyAllDisplayModes(display, 0)
}

func (cocoa) ArrayCount(array ID) int { return cg().arrayGetCount(array) }
func (cocoa) ArrayMode(array ID, index int) CGDisplayModeRef {
	return cg().arrayGetValueAtIndex(array, index)
}
func (cocoa) CFRelease(ref ID)                              { cg().release(ref) }
func (cocoa) ModeRetain(mode CGDisplayModeRef)              { cg().modeRetain(mode) }
func (cocoa) ModeRelease(mode CGDisplayModeRef)             { cg().modeRelease(mode) }
func (cocoa) ModePixelWidth(mode CGDisplayModeRef) uint     { return cg().modeGetPixelWidth(mode) }
func (cocoa) ModePixelHeight(mode CGDisplayModeRef) uint    { return cg().modeGetPixelHeight(mode) }
func (cocoa) ModeRefreshRate(mode CGDisplayModeRef) float64 { return cg().modeGetRefreshRate(mode) }

func (cocoa) ModePixelEncoding(mode CGDisplayModeRef) (encoding string) {
	native := cg().modeCopyPixelEncoding(mode)
	if native == 0 {
		return ""
	}
	defer cg().release(native)
	objc.AutoreleasePool(func() { encoding = objc.GoString(obj(native)) })
	return encoding
}

func (cocoa) DisplayLinkCreate(display uint32) (link uintptr, code int32) {
	code = cg().displayLinkCreateWithCGDisplay(display, &link)
	return link, code
}

func (cocoa) DisplayLinkNominalRefreshPeriod(link uintptr) CVTime {
	return cg().displayLinkGetNominalPeriod(link)
}

func (cocoa) DisplayLinkRelease(link uintptr) { cg().displayLinkRelease(link) }
