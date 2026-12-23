// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in upstream.

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

// senderOf reads who sends a request from frame, a WKFrameInfo. webview is the one that the handler belongs to.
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
	return &wry.RequestSender{URL: url, MainFrame: from != 0 && from == webview && sys.FrameIsMain(frame)}
}
