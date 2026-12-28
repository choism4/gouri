// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package wry

// Extension is what the engines tell and wry drops. Not part of wry. A backend that does not know a
// thing never calls the function for it, and a nil function is one that nobody wants. All of them are
// called on the thread of the web view.
type Extension struct {
	// Wry058 selects the window ownership rules used by Tauri 2.13 (wry 0.58.2).
	Wry058 bool
	// WebKitGlobals holds the origin-checked, main-frame-only declarations of
	// the imported app. WebKit enumerates global variables before window.ipc.
	WebKitGlobals string
	// WebKitViewHandlers keeps the callbacks of a Tauri window bound to
	// its own WKWebView when WebKit supplies its opener's configuration.
	WebKitViewHandlers bool
	// Navigating has the details of the navigation that NavigationHandler or NewWindowReqHandler is
	// asked about next.
	Navigating func(Navigation)
	// Unreadable decides about a navigation to something that is no URL for the handler of Tauri, which
	// is not asked then. Without it the navigation is allowed, as in Tauri.
	Unreadable func(url string) bool
	// NavigationStarted and NavigationCommitted say when a navigation of the page itself, not of a frame, starts
	// and when it has replaced the document, before the OnPageLoadHandler does. The id is that of WebView2, always 0
	// for WebKitGTK, which has none, and the address of the WKNavigation for WebKit of macOS. That has no
	// NavigationStarted: the method that loads returns the WKNavigation. On Windows both need the NavigationHandler
	// and the OnPageLoadHandler. On Linux about:blank can also be that of a frame.
	NavigationStarted   func(id uint64, url string)
	NavigationCommitted func(id uint64)
	// PageLoadFailed says that a page did not load. A navigation that was cancelled, by a handler or by
	// the next navigation, is not a failure.
	PageLoadFailed func(PageLoadFailure)
	// DownloadFailed has the reason, before DownloadCompletedHandler is called without success.
	DownloadFailed func(url, message string)
	// OwnDownloads gives the handlers of downloads those of this web view only, and saves what it cannot
	// show, as on the other systems. On Linux wry gives them the downloads of every web view of the
	// context, and drops what WebKitGTK cannot show.
	OwnDownloads bool
	// PageDrags leaves a drag without files to the page and does not report it, as on the other systems. On macOS wry
	// takes every drag while there is a DragDropHandler that says so, and drag and drop inside the page does not work.
	PageDrags bool
	// Schemes are the custom protocols that WebView2 gets as schemes: a page has the address gouri://localhost, as on
	// the other systems, and http://gouri.localhost, the only one of wry, goes on working. All web views of a data
	// directory need the same names, in small letters.
	Schemes []string
	// ProcessTerminated says that the web process is gone, where wry does not tell: on Windows and Linux.
	ProcessTerminated func()
}

// Navigation describes a navigation.
type Navigation struct {
	SubFrame  bool // in a frame of the page
	NewWindow bool // it asks for a window of its own
	Type      NavigationType
}

// NavigationType is what caused a navigation.
type NavigationType int

const (
	NavigationOther NavigationType = iota
	NavigationLinkClicked
	NavigationFormSubmitted
	NavigationBackForward
	NavigationReload
	NavigationFormResubmitted
)

// PageLoadFailure is why a page did not load.
type PageLoadFailure struct {
	URL     string
	Message string
	Code    int // of the engine
}

// WithExtension sets the Extension.
func (b *WebViewBuilder) WithExtension(e Extension) *WebViewBuilder {
	if b.consumed {
		return b
	}
	b.attrs.Extension = e
	return b
}
