// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view_delegate.rs.

package wkwebview

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/wry"
)

const ipcMessageHandlerName = "ipc"

type wryWebViewDelegateIvars struct {
	controller ID // retained
	ipcHandler func(wry.Request[string])
}

// ipcControllers are the controllers that have a message handler of this package. Not in
// upstream, which catches the exception WebKit raises when it adds a second one. The handler
// retains the controller, so its address cannot be used again while it is in here. A handler
// that the application added to a controller of its own is not known.
var ipcControllers = map[ID]bool{}

// messageDidReceive is userContentController:didReceiveScriptMessage:.
//
// Upstream quirk: a message ends at its first NUL character.
func messageDidReceive(self, message ID) {
	enterObject(messageDelegates, self, "didReceiveScriptMessage", func(d *wryWebViewDelegateIvars) {
		js, ok := sys.MessageBody(message)
		if !ok {
			slog.Warn("wry: WebView received invalid IPC call.")
			return
		}
		url, ok := sys.MessageFrameURL(message)
		if !ok {
			slog.Warn("wry: WebView received an IPC call from a frame without a URL.")
			return
		}
		request, err := http.BuildRequest(http.NewRequestBuilder().URI(url), cString(js))
		if err != nil {
			slog.Warn("wry: WebView received invalid IPC request", "err", err)
			return
		}
		d.ipcHandler(request)
	})
}

// cString is what CStr::from_ptr sees of a string.
func cString(s string) string {
	for i := range len(s) {
		if s[i] == 0 {
			return s[:i]
		}
	}
	return s
}

// newWryWebViewDelegate returns an owned object, or 0. If the controller has a message handler
// already, the new one is made but gets no messages, as upstream.
func newWryWebViewDelegate(controller ID, ipcHandler func(wry.Request[string])) ID {
	ivars := &wryWebViewDelegateIvars{controller: sys.Retain(controller), ipcHandler: ipcHandler}
	delegate := newObject(messageDelegates, ivars, sys.AllocWryWebViewDelegate, sys.InitObject,
		func() { sys.Release(controller) })
	if delegate != 0 && !ipcControllers[controller] {
		ipcControllers[controller] = true
		// this will increase the retain count of the delegate
		sys.ControllerAddScriptMessageHandler(controller, delegate, ipcMessageHandlerName)
	}
	return delegate
}

// removeIPCHandler takes the handler off the controller, which releases it.
func removeIPCHandler(controller ID) {
	delete(ipcControllers, controller)
	sys.ControllerRemoveScriptMessageHandler(controller, ipcMessageHandlerName)
}
