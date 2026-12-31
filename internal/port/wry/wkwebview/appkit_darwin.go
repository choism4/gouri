// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where the objc2 crates do this: the real calls to AppKit.

//go:build darwin && !ios

package wkwebview

import (
	"log/slog"
	"sync"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

func nativeAppKit() appkit { return cocoa{} }
func nativeUIKit() uikit   { return nil }

const parentSuperclass = "NSView"

// webviewMethods, parentMethods and uiMethods are the methods that the classes have on macOS only.
func webviewMethods() []pureobjc.MethodDef {
	return []pureobjc.MethodDef{
		method("acceptsFirstMouse:", func(self objcID, _ selector, _ objcID) bool { return webviewAcceptsFirstMouse(ID(self)) }),
		method("draggingEntered:", func(self objcID, _ selector, info objcID) uint { return webviewDraggingEntered(ID(self), ID(info)) }),
		method("draggingUpdated:", func(self objcID, _ selector, info objcID) uint { return webviewDraggingUpdated(ID(self), ID(info)) }),
		method("performDragOperation:", func(self objcID, _ selector, info objcID) bool {
			return webviewPerformDragOperation(ID(self), ID(info))
		}),
		method("draggingExited:", func(self objcID, _ selector, info objcID) { webviewDraggingExited(ID(self), ID(info)) }),
		method("otherMouseDown:", func(self objcID, _ selector, event objcID) { webviewOtherMouseDown(ID(self), ID(event)) }),
		method("otherMouseUp:", func(self objcID, _ selector, event objcID) { webviewOtherMouseUp(ID(self), ID(event)) }),
	}
}

func parentMethods() []pureobjc.MethodDef {
	return []pureobjc.MethodDef{
		method("keyDown:", func(self objcID, _ selector, event objcID) { parentKeyDown(ID(self), ID(event)) }),
		method("drawRect:", func(self objcID, _ selector, _ objc.NSRect) { parentDrawRect(ID(self)) }),
	}
}

func uiMethods() []pureobjc.MethodDef {
	return []pureobjc.MethodDef{
		method("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:",
			func(self objcID, _ selector, _, params, _, handler objcID) {
				uiRunOpenPanel(ID(self), ID(params), ID(handler))
			}),
		method("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:",
			func(self objcID, _ selector, webview, config, action, features objcID) objcID {
				return obj(uiCreateWebView(ID(self), ID(webview), ID(config), ID(action), ID(features)))
			}),
	}
}

// windowDelegateClass is registered with the first window.
var windowDelegateClass = sync.OnceValue(func() pureobjc.Class {
	if objc.LoadFrameworks() != nil {
		return 0
	}
	cls, err := registerClass("WryNSWindowDelegate", "NSObject", []string{"NSWindowDelegate", "WKUIDelegate"},
		method("webViewDidClose:", func(self objcID, _ selector, webview objcID) {
			popupDidClose(ID(self), ID(webview))
		}),
		method("applicationWillTerminate:", func(self objcID, _ selector, _ objcID) {
			enterObject(windowDelegates, ID(self), "applicationWillTerminate", func(d *wryNSWindowDelegateIvars) { d.entry.close() })
		}),
		method("windowWillClose:", func(self objcID, _ selector, notification objcID) {
			popupWillClose(ID(self), ID(send(ID(notification), "object")))
		}),
	)
	if err != nil {
		slog.Error("wry: WryNSWindowDelegate cannot be registered", "err", err)
	}
	return cls
})

func (cocoa) WindowBackingScaleFactor(window ID) float64 {
	return get[float64](window, "backingScaleFactor")
}
func (cocoa) WindowRespondsToSetTitlebarSeparatorStyle(window ID) bool {
	return responds(window, "setTitlebarSeparatorStyle:")
}
func (cocoa) WindowSetTitlebarSeparatorStyleNone(window ID) {
	const NSTitlebarSeparatorStyleNone = 1
	send(window, "setTitlebarSeparatorStyle:", NSTitlebarSeparatorStyleNone)
}
func (cocoa) WindowSetContentView(window, view ID) { send(window, "setContentView:", obj(view)) }
func (cocoa) WindowContentView(window ID) ID       { return retained(send(window, "contentView")) }
func (cocoa) WindowMakeFirstResponder(window, view ID) {
	send(window, "makeFirstResponder:", obj(view))
}
func (cocoa) WindowStandardWindowButton(window ID, button NSWindowButton) ID {
	return retained(send(window, "standardWindowButton:", button))
}
func (cocoa) WindowFrame(window ID) NSRect { return get[NSRect](window, "frame") }

func (cocoa) ViewIsFlipped(view ID) bool            { return get[bool](view, "isFlipped") }
func (cocoa) ViewSetFrame(view ID, frame NSRect)    { send(view, "setFrame:", frame) }
func (cocoa) ViewSetFrameOrigin(view ID, o NSPoint) { send(view, "setFrameOrigin:", o) }

func (cocoa) WebViewSetAllowsBackForwardNavigationGestures(webview ID, on bool) {
	send(webview, "setAllowsBackForwardNavigationGestures:", on)
}
func (cocoa) WebViewSetUnderPageBackgroundColor(webview ID, r, g, b, a float64) {
	send(webview, "setUnderPageBackgroundColor:", objc.NSColorSRGB(r, g, b, a))
}
func (cocoa) WebViewRespondsToPrintOperation(webview ID) bool {
	return responds(webview, "printOperationWithPrintInfo:")
}

func sharedPrintInfo() ID { return ID(send(class("NSPrintInfo"), "sharedPrintInfo")) }

func (cocoa) SharedPrintInfoSetMargins(top, right, bottom, left float64) {
	info := sharedPrintInfo()
	send(info, "setTopMargin:", top)
	send(info, "setRightMargin:", right)
	send(info, "setBottomMargin:", bottom)
	send(info, "setLeftMargin:", left)
}
func (cocoa) WebViewRunPrintOperation(webview, window ID) {
	operation := ID(send(webview, "printOperationWithPrintInfo:", obj(sharedPrintInfo())))
	// Allow the modal to detach from the current thread and be non-blocker
	send(operation, "setCanSpawnSeparateThread:", true)
	send(operation, "runOperationModalForWindow:delegate:didRunSelector:contextInfo:", obj(window), objcID(0), selector(0), uintptr(0))
}
func (cocoa) WebViewInspector(webview ID) ID       { return retained(send(webview, "_inspector")) }
func (cocoa) InspectorShow(inspector ID)           { send(inspector, "show") }
func (cocoa) InspectorClose(inspector ID)          { send(inspector, "close") }
func (cocoa) InspectorIsVisible(inspector ID) bool { return get[bool](inspector, "isVisible") }

func (cocoa) AllocWryNSWindowDelegate() ID {
	return ID(send(ID(windowDelegateClass()), "alloc")) // 0 without the class
}
func (cocoa) NewWindow(frame NSRect, styleMask uint) ID {
	const NSBackingStoreBuffered = uint(2)
	window := ID(send(ID(send(class("NSWindow"), "alloc")), "initWithContentRect:styleMask:backing:defer:",
		frame, styleMask, NSBackingStoreBuffered, false))
	send(window, "setReleasedWhenClosed:", false)
	return window
}
func (cocoa) WindowClose(window ID) { send(window, "close") }
func (cocoa) WindowSetDelegate(window, delegate ID) {
	send(window, "setDelegate:", obj(delegate))
	// AppKit can terminate without returning to the runtime. The notification
	// center keeps a weak reference to this selector observer.
	send(ID(send(class("NSNotificationCenter"), "defaultCenter")), "addObserver:selector:name:object:",
		obj(delegate), objc.Sel("applicationWillTerminate:"), objc.NSString("NSApplicationWillTerminateNotification"), obj(0))
}
func (cocoa) WindowMakeKeyAndOrderFront(window ID) { send(window, "makeKeyAndOrderFront:", objcID(0)) }
func (cocoa) WindowScreenFrame(window ID) (NSRect, bool) {
	screen := send(window, "screen")
	if screen == 0 {
		return NSRect{}, false
	}
	return get[NSRect](ID(screen), "frame"), true
}
func (cocoa) NewWKWebView(frame NSRect, config ID) ID {
	return ID(send(ID(send(class("WKWebView"), "alloc")), "initWithFrame:configuration:", frame, obj(config)))
}
func (cocoa) IsWKWebView(object ID) bool {
	return get[bool](object, "isKindOfClass:", class("WKWebView"))
}

func numberOf[T any](object ID, sel, value string) *T {
	number := send(object, sel)
	if number == 0 {
		return nil
	}
	v := get[T](ID(number), value)
	return &v
}

func (cocoa) WindowFeaturesWidth(f ID) *float64 { return numberOf[float64](f, "width", "doubleValue") }
func (cocoa) WindowFeaturesHeight(f ID) *float64 {
	return numberOf[float64](f, "height", "doubleValue")
}
func (cocoa) WindowFeaturesX(f ID) *float64 { return numberOf[float64](f, "x", "doubleValue") }
func (cocoa) WindowFeaturesY(f ID) *float64 { return numberOf[float64](f, "y", "doubleValue") }
func (cocoa) WindowFeaturesAllowsResizing(f ID) *bool {
	return numberOf[bool](f, "allowsResizing", "boolValue")
}

func (cocoa) OpenPanel() ID { return retained(send(class("NSOpenPanel"), "openPanel")) }
func (cocoa) OpenPanelSetCanChooseFiles(panel ID, on bool) {
	send(panel, "setCanChooseFiles:", on)
}
func (cocoa) OpenPanelSetAllowsMultipleSelection(panel ID, on bool) {
	send(panel, "setAllowsMultipleSelection:", on)
}
func (cocoa) OpenPanelSetCanChooseDirectories(panel ID, on bool) {
	send(panel, "setCanChooseDirectories:", on)
}
func (cocoa) OpenPanelRunModal(panel ID) int { return get[int](panel, "runModal") }
func (cocoa) OpenPanelURLs(panel ID) ID      { return retained(send(panel, "URLs")) }
func (cocoa) OpenPanelParametersAllowsMultipleSelection(params ID) bool {
	return get[bool](params, "allowsMultipleSelection")
}
func (cocoa) OpenPanelParametersAllowsDirectories(params ID) bool {
	return get[bool](params, "allowsDirectories")
}

func (cocoa) DraggingFileURLPaths(info ID) []string {
	return fileURLPaths(ID(send(info, "draggingPasteboard")))
}

func fileURLPaths(pasteboard ID) (paths []string) {
	url := class("NSURL")
	items := send(pasteboard, "readObjectsForClasses:options:", objc.NSArray(obj(url)), objcID(0))
	for _, item := range elements(items) {
		if !get[bool](ID(item), "isKindOfClass:", obj(url)) || !get[bool](ID(item), "isFileURL") {
			continue
		}
		if path := send(ID(send(ID(item), "filePathURL")), "path"); path != 0 {
			paths = append(paths, text(path))
		}
	}
	return paths
}

func (cocoa) DraggingFilenames(info ID) []string {
	return filenames(ID(send(info, "draggingPasteboard")))
}

func filenames(pasteboard ID) (paths []string) {
	kind := stringConstant("NSFilenamesPboardType")
	if kind == 0 || send(pasteboard, "availableTypeFromArray:", objc.NSArray(kind)) == 0 {
		return nil
	}
	list := send(pasteboard, "propertyListForType:", kind)
	if list == 0 || !get[bool](ID(list), "isKindOfClass:", obj(class("NSArray"))) {
		return nil
	}
	for _, path := range elements(list) {
		if get[bool](ID(path), "isKindOfClass:", obj(class("NSString"))) {
			paths = append(paths, text(path))
		}
	}
	return paths
}

func (cocoa) DraggingLocation(info ID) NSPoint { return get[NSPoint](info, "draggingLocation") }
func (cocoa) WebViewSuperDraggingEntered(webview, info ID) uint {
	return uint(objc.SendSuperUintptrWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("draggingEntered:"), obj(info)))
}
func (cocoa) WebViewSuperDraggingUpdated(webview, info ID) uint {
	return uint(objc.SendSuperUintptrWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("draggingUpdated:"), obj(info)))
}
func (cocoa) WebViewSuperPerformDragOperation(webview, info ID) bool {
	return objc.SendSuperBoolWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("performDragOperation:"), obj(info))
}
func (cocoa) WebViewSuperDraggingExited(webview, info ID) {
	objc.SendSuperUintptrWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("draggingExited:"), obj(info)) // void
}

func (cocoa) EventType(event ID) uint                { return get[uint](event, "type") }
func (cocoa) EventButtonNumber(event ID) int         { return get[int](event, "buttonNumber") }
func (cocoa) EventClickCount(event ID) int           { return get[int](event, "clickCount") }
func (cocoa) EventModifierFlags(event ID) uint       { return get[uint](event, "modifierFlags") }
func (cocoa) EventLocationInWindow(event ID) NSPoint { return get[NSPoint](event, "locationInWindow") }
func (cocoa) PressedMouseButtons() uint              { return get[uint](class("NSEvent"), "pressedMouseButtons") }
func (cocoa) ViewConvertPointFromWindow(view ID, point NSPoint) NSPoint {
	return get[NSPoint](view, "convertPoint:fromView:", point, objcID(0))
}
func (cocoa) ViewMouseDown(view, event ID)       { send(view, "mouseDown:", obj(event)) }
func (cocoa) ViewMouseUp(view, event ID)         { send(view, "mouseUp:", obj(event)) }
func (cocoa) WebViewPageZoom(webview ID) float64 { return get[float64](webview, "pageZoom") }

func app() ID { return ID(send(class("NSApplication"), "sharedApplication")) }

func (cocoa) AppActivate()                  { send(app(), "activate") }
func (cocoa) AppActivateIgnoringOtherApps() { send(app(), "activateIgnoringOtherApps:", true) }
func (cocoa) MainMenuPerformKeyEquivalent(event ID) {
	send(ID(send(app(), "mainMenu")), "performKeyEquivalent:", obj(event))
}
