// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where the objc2 crates do this: the real calls to AppKit.

//go:build darwin && !ios

package wkwebview

import "github.com/choism4/gouri/pkg/runtime/darwin/objc"

func nativeAppKit() appkit { return cocoa{} }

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
func (cocoa) WebViewSuperPerformKeyEquivalent(webview, event ID) bool {
	return objc.SendSuperBoolWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("performKeyEquivalent:"), obj(event))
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

func app() ID { return ID(send(class("NSApplication"), "sharedApplication")) }

func (cocoa) AppActivate()                  { send(app(), "activate") }
func (cocoa) AppActivateIgnoringOtherApps() { send(app(), "activateIgnoringOtherApps:", true) }
func (cocoa) MainMenuPerformKeyEquivalent(event ID) {
	send(ID(send(app(), "mainMenu")), "performKeyEquivalent:", obj(event))
}
