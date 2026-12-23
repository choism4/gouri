// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in upstream, which knows the sender of a request only from its URL and its headers.

package wry

// RequestSender says which document sent a message to IPCHandler. The web view says so at the delivery, not the page.
// A backend that knows it puts it into the Extensions of the request; a request without it comes from an unknown
// sender. WebKit does not name the frame of a request to a custom protocol in its public API, so those have none.
type RequestSender struct {
	// URL is the address of the document that is loaded in the frame, never of one that the frame navigates to.
	URL string
	// ThisWebView is true for a frame of the web view that the handler was given to. It is false for one of another
	// web view with the same handlers, as a window that the page has opened, also after this web view is closed.
	ThisWebView bool
	// MainFrame is true only for the main frame of ThisWebView.
	MainFrame bool
}
