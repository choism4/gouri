// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: the system calls the translated files make, behind two interfaces.

package wkwebview

// webkit is what the translation needs from the Objective-C runtime, Foundation and WebKit
// on both macOS and iOS. Each method is one native call, or one with the strings, arrays and
// blocks it takes.
//
// A method that returns an ID returns a reference the caller owns and must Release, or 0.
// This is what Retained is in objc2, also for getters. No method keeps an ID it is given
// unless it says so. An ID that a callback gets is borrowed for the call.
//
// Everything is for the main thread only, except Retain, IsMainThread and ExecAsync.
type webkit interface {
	Retain(ID) ID
	Release(ID) // nothing for 0
	AutoreleasePool(func())
	IsMainThread() bool
	// ExecAsync queues fn for the main thread, in an autorelease pool. It never runs it at
	// once. With an error, fn will not run.
	ExecAsync(fn func()) error
	// RunLoopAcceptInput lets the main run loop work for at most the given time.
	RunLoopAcceptInput(seconds float64)
	OperatingSystemVersion() (major, minor, patch int)

	// The classes of this package. Init consumes the reference from Alloc, as in Objective-C, and
	// returns the same object, or 0 after releasing it.
	AllocWryWebView() ID
	InitWryWebView(webview ID, frame NSRect, config ID) ID // the web view copies config
	AllocWryWebViewParent() ID
	InitObject(ID) ID // for all but the web view
	AllocWryWebViewDelegate() ID
	AllocDocumentTitleChangedObserver() ID
	AllocURLSchemeHandler() ID

	NewConfiguration() ID
	ConfigurationWebsiteDataStore(config ID) ID
	ConfigurationSetWebsiteDataStore(config, store ID)
	// HandlesURLScheme says whether WebKit serves the scheme itself.
	HandlesURLScheme(scheme string) bool
	ConfigurationURLSchemeHandler(config ID, scheme string) ID
	// ConfigurationSetURLSchemeHandler retains handler. WebKit raises an exception, which
	// ends the program, if the scheme is not a valid one or has a handler.
	ConfigurationSetURLSchemeHandler(config, handler ID, scheme string)
	ConfigurationUserContentController(config ID) ID
	ConfigurationPreferences(config ID) ID
	// ConfigurationDisallowContentJavaScript is
	// config.defaultWebpagePreferences.allowsContentJavaScript = NO.
	ConfigurationDisallowContentJavaScript(config ID)
	ConfigurationSetMediaTypesRequiringUserActionForPlayback(config ID, types uint)
	PreferencesSetElementFullscreenEnabled(preferences ID, on bool)
	// SetBoolForKey and SetIntForKey are setValue:forKey: with an NSNumber.
	SetBoolForKey(object ID, key string, on bool)
	SetIntForKey(object ID, key string, value int32)

	DefaultDataStore() ID
	NonPersistentDataStore() ID
	DataStoreForIdentifier(uuid [16]byte) ID
	// DataStoreRemoveAllData is removeDataOfTypes: with all types since 1970, and an empty
	// completion handler.
	DataStoreRemoveAllData(store ID)
	// DataStoreManagesIdentifiers says whether the two functions below exist: macOS 14, iOS 17.
	DataStoreManagesIdentifiers() bool
	FetchAllDataStoreIdentifiers(done func([][16]byte))
	RemoveDataStoreForIdentifier(uuid [16]byte, done func(failed bool))

	// The cookie functions call done on the main thread, from the run loop.
	StoreGetAllCookies(store ID, done func([]nativeCookie))
	StoreSetCookie(store, cookie ID, done func())
	StoreDeleteCookie(store, cookie ID, done func())
	// CookieWithProperties is 0 if they do not make a cookie. The value of a property is a
	// string, or a float64 for the seconds since 1970 of a date.
	CookieWithProperties([]cookieProperty) ID

	ControllerAddUserScriptAtDocumentStart(controller ID, source string, forMainFrameOnly bool)
	// ControllerAddScriptMessageHandler retains handler. WebKit raises an exception, which
	// ends the program, if the name is taken.
	ControllerAddScriptMessageHandler(controller, handler ID, name string)
	ControllerRemoveScriptMessageHandler(controller ID, name string)

	WebViewSetHidden(webview ID, on bool)
	WebViewRespondsToSetInspectable(webview ID) bool
	WebViewSetInspectable(webview ID, on bool)
	WebViewSetNavigationDelegate(webview, delegate ID) // weak
	WebViewSetUIDelegate(webview, delegate ID)         // weak
	WebViewSetAllowsLinkPreview(webview ID, on bool)
	WebViewSetCustomUserAgent(webview ID, userAgent string)
	WebViewSetPageZoom(webview ID, factor float64)
	WebViewConfiguration(webview ID) ID
	// WebViewEvaluateJavaScript calls done, if it is not nil, once, on the main thread. value is
	// 0 if there is none or the script failed.
	WebViewEvaluateJavaScript(webview ID, js string, done func(value ID))
	WebViewLoadRequest(webview, request ID)
	WebViewLoadHTMLString(webview ID, html string)
	WebViewReload(webview ID)
	WebViewGoBack(webview ID)
	WebViewGoForward(webview ID)
	WebViewCanGoBack(webview ID) bool
	WebViewCanGoForward(webview ID) bool
	WebViewURL(webview ID) ID
	WebViewTitle(webview ID) string
	// WebViewObserveTitle does not retain the observer.
	WebViewObserveTitle(webview, observer ID)
	WebViewRemoveTitleObserver(webview, observer ID)

	ViewAddSubview(view, subview ID) // retains subview
	ViewRemoveFromSuperview(view ID)
	ViewSuperview(view ID) ID
	ViewWindow(view ID) ID
	ViewFrame(view ID) NSRect
	ViewSetAutoresizingMask(view ID, mask uint)

	// URLWithString is 0 if s is not a URL.
	URLWithString(s string) ID
	// URLAbsoluteString is false if there is none.
	URLAbsoluteString(url ID) (string, bool)
	RequestWithURL(url ID) ID
	RequestAddHeader(request ID, name, value string)
	RequestURL(request ID) ID
	RequestHTTPMethod(request ID) (string, bool)
	RequestHeaders(request ID) [][2]string
	RequestHTTPBody(request ID) ([]byte, bool)
	RequestHTTPBodyStream(request ID) ID
	StreamOpen(stream ID)
	StreamHasBytesAvailable(stream ID) bool
	// StreamRead is 0 at the end and negative for an error.
	StreamRead(stream ID, buf []byte) int
	StreamClose(stream ID)

	TaskRequest(task ID) ID
	// The three messages that answer a task. WebKit raises an exception, which ends the
	// program, if the task has been stopped or they come in another order.
	TaskDidReceiveResponse(task, response ID)
	TaskDidReceiveData(task ID, data []byte)
	TaskDidFinish(task ID)
	// NewHTTPURLResponse is 0 if it cannot be made. headers may be nil.
	NewHTTPURLResponse(url ID, status int, version string, headers map[string]string) ID

	// MessageBody is false if the body is no string, or one without a form in UTF-8.
	MessageBody(message ID) (string, bool)
	// MessageFrameURL is the URL of the request of the frame that sent the message.
	MessageFrameURL(message ID) (string, bool)
	// JSON is false for a value that has no form in JSON, such as a date.
	JSON(value ID) (string, bool)

	// BundleVersion is CFBundleVersion of the bundle with the identifier.
	BundleVersion(identifier string) (string, error)
}

// appkit is what only macOS has.
type appkit interface {
	WindowBackingScaleFactor(window ID) float64
	WindowRespondsToSetTitlebarSeparatorStyle(window ID) bool
	WindowSetTitlebarSeparatorStyleNone(window ID)
	WindowSetContentView(window, view ID) // the window retains the view
	WindowContentView(window ID) ID
	WindowMakeFirstResponder(window, view ID)
	WindowStandardWindowButton(window ID, button NSWindowButton) ID
	WindowFrame(window ID) NSRect

	ViewIsFlipped(view ID) bool
	ViewSetFrame(view ID, frame NSRect)
	ViewSetFrameOrigin(view ID, origin NSPoint)

	WebViewSetAllowsBackForwardNavigationGestures(webview ID, on bool)
	WebViewSetUnderPageBackgroundColor(webview ID, r, g, b, a float64)
	// WebViewSuperPerformKeyEquivalent is the call to super.
	WebViewSuperPerformKeyEquivalent(webview, event ID) bool
	WebViewRespondsToPrintOperation(webview ID) bool
	// SharedPrintInfoSetMargins changes the print settings of the whole application.
	SharedPrintInfoSetMargins(top, right, bottom, left float64)
	// WebViewRunPrintOperation makes a print operation with the shared settings that may use
	// a thread of its own, and runs it as a sheet of window.
	WebViewRunPrintOperation(webview, window ID)
	WebViewInspector(webview ID) ID // private API
	InspectorShow(inspector ID)
	InspectorClose(inspector ID)
	InspectorIsVisible(inspector ID) bool

	AppActivate() // macOS 14
	AppActivateIgnoringOtherApps()
	// MainMenuPerformKeyEquivalent does nothing without a main menu.
	MainMenuPerformKeyEquivalent(event ID)
}

// sys and mac are replaced in tests. mac is nil on iOS.
var (
	sys webkit = nativeWebKit()
	mac appkit = nativeAppKit()
)
