// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: the system calls the translated files make, behind three interfaces.

package wkwebview

// webkit is what the translation needs from the Objective-C runtime, Foundation and WebKit
// on both macOS and iOS. Each method is one native call, or one with the strings, arrays and
// blocks it takes.
//
// A method that returns an ID returns a reference the caller owns and must Release, or 0.
// This is what Retained is in objc2, also for getters. No method keeps an ID it is given
// unless it says so. An ID that a callback gets is borrowed for the call.
//
// Calls are main-thread only except Retain, IsMainThread, ExecAsync, AutoreleasePool
// and sending a scheme response (creating and releasing the NSHTTPURLResponse, and
// the three TaskDid* messages). Task and URL references are released on the main thread.
type webkit interface {
	Retain(ID) ID
	Release(ID) // nothing for 0
	// Autorelease gives a reference to the innermost autorelease pool and returns id.
	Autorelease(ID) ID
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
	AllocWryNavigationDelegate() ID
	AllocWryDownloadDelegate() ID
	AllocWryWebViewUIDelegate() ID

	NewConfiguration() ID
	ConfigurationWebsiteDataStore(config ID) ID
	ConfigurationSetWebsiteDataStore(config, store ID)
	ConfigurationURLSchemeHandler(config ID, scheme string) ID
	// ConfigurationSetURLSchemeHandler retains handler. It is false if WebKit raises an exception: the
	// scheme is not a valid one, WebKit serves it itself, or it has a handler.
	ConfigurationSetURLSchemeHandler(config, handler ID, scheme string) bool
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
	// ControllerAddScriptMessageHandler retains handler. It is false if WebKit raises an exception: the
	// name is taken, also by a handler that this package does not know of.
	ControllerAddScriptMessageHandler(controller, handler ID, name string) bool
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
	// WebViewSuperPerformKeyEquivalent is the call to super. UIKit never asks for it.
	WebViewSuperPerformKeyEquivalent(webview, event ID) bool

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
	// The three messages that answer a task. They are false if WebKit raises an exception, as it
	// does if the task has been stopped or they come in another order.
	TaskDidReceiveResponse(task, response ID) bool
	TaskDidReceiveData(task ID, data []byte) bool
	TaskDidFinish(task ID) bool
	// NewHTTPURLResponse is 0 if it cannot be made. headers may be nil.
	NewHTTPURLResponse(url ID, status int, version string, headers map[string]string) ID

	// MessageBody is false if the body is no string, or one without a form in UTF-8.
	MessageBody(message ID) (string, bool)
	MessageFrame(message ID) ID
	// FrameURL is the URL of the request of the frame: the document that it shows.
	FrameURL(frame ID) (string, bool)
	FrameIsMain(frame ID) bool
	FrameWebView(frame ID) ID
	// JSON is false for a value that has no form in JSON, such as a date.
	JSON(value ID) (string, bool)

	// CallBlockInt and CallBlockID call a block that got from WebKit, with one argument. WebKit
	// raises an exception, which ends the program, if such a block is called twice or never.
	CallBlockInt(block ID, value int)
	CallBlockID(block, value ID)

	ActionRequest(action ID) ID
	ActionNavigationType(action ID) int                                 // a WKNavigationType
	ActionTarget(action ID) (mainFrame, ok bool)                        // not ok for a new window
	ErrorDetails(err ID) (domain string, code int, message, url string) // url is what did not load, or ""
	ActionRespondsToShouldPerformDownload(action ID) bool
	ActionShouldPerformDownload(action ID) bool
	NavigationResponseCanShowMIMEType(response ID) bool
	// NavigationResponseHeader is false if there is none, or the response is not an HTTP one.
	NavigationResponseHeader(response ID, name string) (string, bool)

	DownloadSetDelegate(download, delegate ID) // weak
	DownloadOriginalRequest(download ID) ID
	FileURLWithPath(path string) ID // of a file, not a directory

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

	// The class of the delegate for the windows that openWindow makes.
	AllocWryNSWindowDelegate() ID
	// NewWindow makes a buffered window that is not released when it is closed.
	NewWindow(frame NSRect, styleMask uint) ID
	WindowClose(window ID)
	WindowSetDelegate(window, delegate ID) // weak
	WindowMakeKeyAndOrderFront(window ID)
	// WindowScreenFrame is false if the window is on no screen.
	WindowScreenFrame(window ID) (NSRect, bool)
	// NewWKWebView makes a plain WKWebView, which copies config.
	NewWKWebView(frame NSRect, config ID) ID
	// IsWKWebView is isKindOfClass: with WKWebView.
	IsWKWebView(object ID) bool
	// These are nil if the page did not say.
	WindowFeaturesWidth(features ID) *float64
	WindowFeaturesHeight(features ID) *float64
	WindowFeaturesX(features ID) *float64
	WindowFeaturesY(features ID) *float64
	WindowFeaturesAllowsResizing(features ID) *bool

	OpenPanel() ID // 0 if AppKit cannot make one
	OpenPanelSetCanChooseFiles(panel ID, on bool)
	OpenPanelSetAllowsMultipleSelection(panel ID, on bool)
	OpenPanelSetCanChooseDirectories(panel ID, on bool)
	OpenPanelRunModal(panel ID) int // runs the loop
	OpenPanelURLs(panel ID) ID
	OpenPanelParametersAllowsMultipleSelection(params ID) bool
	OpenPanelParametersAllowsDirectories(params ID) bool

	// DraggingFileURLPaths are the paths of the NSURL objects on the pasteboard that are files. A
	// file reference URL is resolved, and left out if that fails.
	DraggingFileURLPaths(info ID) []string
	// DraggingFilenames is the older NSFilenamesPboardType.
	DraggingFilenames(info ID) []string
	DraggingLocation(info ID) NSPoint // in the window
	WebViewSuperDraggingEntered(webview, info ID) uint
	WebViewSuperDraggingUpdated(webview, info ID) uint
	WebViewSuperPerformDragOperation(webview, info ID) bool
	WebViewSuperDraggingExited(webview, info ID)

	EventType(event ID) uint
	EventButtonNumber(event ID) int
	EventClickCount(event ID) int
	EventModifierFlags(event ID) uint
	EventLocationInWindow(event ID) NSPoint
	PressedMouseButtons() uint
	ViewConvertPointFromWindow(view ID, point NSPoint) NSPoint
	ViewMouseDown(view, event ID)
	ViewMouseUp(view, event ID)
	WebViewPageZoom(webview ID) float64

	AppActivate() // macOS 14
	AppActivateIgnoringOtherApps()
	// MainMenuPerformKeyEquivalent does nothing without a main menu.
	MainMenuPerformKeyEquivalent(event ID)
}

// uikit is what only iOS has.
type uikit interface {
	ConfigurationSetLimitsNavigationsToAppBoundDomains(config ID, on bool)
	ColorWithRGBA(r, g, b, a float64) ID
	SystemBackgroundColor() ID
	ViewSetOpaque(view ID, on bool)
	ViewSetBackgroundColor(view, color ID)
	WebViewScrollView(webview ID) ID
	ScrollViewSetBounces(scrollView ID, on bool)
	WindowBecomeFirstResponder(window ID)
	// WebViewSuperInputAccessoryView is the call to super.
	WebViewSuperInputAccessoryView(webview ID) ID
}

// sys, mac and ui are replaced in tests. mac is nil on iOS and ui on macOS; all are nil on the other systems.
var (
	sys webkit = nativeWebKit()
	mac appkit = nativeAppKit()
	ui  uikit  = nativeUIKit()
)
