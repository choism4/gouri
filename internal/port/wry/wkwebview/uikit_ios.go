// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where the objc2 crates do this: the real calls to UIKit.

package wkwebview

import (
	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/sys/objc"
)

func nativeAppKit() appkit     { return nil }
func nativeUIKit() uikit       { return cocoa{} }
func nativeHalf() platformHalf { return uiKit{} }

const parentSuperclass = "UIView"

// webviewMethods, parentMethods and uiMethods are the methods that the classes have on iOS only.
func webviewMethods() []pureobjc.MethodDef {
	return []pureobjc.MethodDef{
		method("inputAccessoryView", func(self objcID, _ selector) objcID { return obj(webviewInputAccessoryView(ID(self))) }),
	}
}
func parentMethods() []pureobjc.MethodDef { return nil }
func uiMethods() []pureobjc.MethodDef     { return nil }

func (cocoa) ConfigurationSetLimitsNavigationsToAppBoundDomains(config ID, on bool) {
	send(config, "setLimitsNavigationsToAppBoundDomains:", on)
}
func (cocoa) ColorWithRGBA(r, g, b, a float64) ID {
	return retained(send(class("UIColor"), "colorWithRed:green:blue:alpha:", r, g, b, a))
}
func (cocoa) SystemBackgroundColor() ID {
	return retained(send(class("UIColor"), "systemBackgroundColor"))
}
func (cocoa) ViewSetOpaque(view ID, on bool)        { send(view, "setOpaque:", on) }
func (cocoa) ViewSetBackgroundColor(view, color ID) { send(view, "setBackgroundColor:", obj(color)) }
func (cocoa) WebViewScrollView(webview ID) ID       { return retained(send(webview, "scrollView")) }
func (cocoa) ScrollViewSetBounces(scrollView ID, on bool) {
	send(scrollView, "setBounces:", on)
}
func (cocoa) WindowBecomeFirstResponder(window ID) { get[bool](window, "becomeFirstResponder") }
func (cocoa) WebViewSuperInputAccessoryView(webview ID) ID {
	// The method takes no argument and does not look at the nil.
	return retained(objcID(objc.SendSuperUintptrWithID(obj(webview), objc.Class("WKWebView"), objc.Sel("inputAccessoryView"), 0)))
}
