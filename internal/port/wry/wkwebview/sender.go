// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not in upstream.

package wkwebview

import "github.com/choism4/gouri/internal/port/wry"

// WebKit shares one message delegate and one handler per scheme across
// multiple windows on the same configuration. A Tauri popup has its own
// document, dispatcher and permissions. Keep its callbacks on the actual
// WKWebView. Both native objects below are borrowed from its configuration.
type sharedViewHandlers struct {
	id         string
	controller ID
	ipc        func(wry.Request[string])
	protocols  map[ID]wry.CustomProtocolHandler
}

// messageTarget selects the recipient using only WKFrameInfo. A frame
// must belong to the same controller, even after its opener closes.
func (d *wryWebViewDelegateIvars) messageTarget(frame ID, url string) (func(wry.Request[string]), wry.RequestSender) {
	from := sys.FrameWebView(frame)
	defer sys.Release(from)
	handler, owner := d.ipcHandler, d.webview
	if v := webviews[from]; v != nil && v.shared != nil {
		if v.shared.controller == 0 || v.shared.controller != d.controller {
			return nil, wry.RequestSender{}
		}
		handler, owner = v.shared.ipc, from
	}
	this := from != 0 && from == owner
	return handler, wry.RequestSender{URL: url, ThisWebView: this, MainFrame: this && sys.FrameIsMain(frame)}
}
