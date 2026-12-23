// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in upstream.

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

// senderOf reads who sends a message from frame, a WKFrameInfo. webview is the one that the handler belongs to.
// The result is nil without a frame or an address. It is a snapshot for the Extensions of the request.
func senderOf(frame, webview ID) *wry.RequestSender {
	if frame == 0 {
		return nil
	}
	url, ok := sys.FrameURL(frame)
	if !ok {
		return nil
	}
	from := sys.FrameWebView(frame)
	defer sys.Release(from)
	this := from != 0 && from == webview
	return &wry.RequestSender{URL: url, ThisWebView: this, MainFrame: this && sys.FrameIsMain(frame)}
}
