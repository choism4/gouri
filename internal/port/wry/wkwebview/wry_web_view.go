// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view.rs. The map of the task UUIDs is in url_scheme_handler.go.

package wkwebview

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/wry"
)

// wryWebViewIvars is the state of a web view.
type wryWebViewIvars struct {
	shared           *sharedViewHandlers
	isChild          bool
	dragDropHandler  func(wry.DragDropEvent) bool // never nil
	pageDrags        bool                         // see wry.Extension
	pageDrag         bool                         // the drag over the web view is one of those
	acceptFirstMouse bool

	inputAccessoryViewBuilder wry.InputAccessoryViewBuilder // iOS; nil without one
}

// webviewPerformKeyEquivalent is performKeyEquivalent:.
//
// This is a temporary workaround for https://github.com/tauri-apps/tauri/issues/9426
// FIXME: When the webview is a child webview, performKeyEquivalent always return YES
// and stop propagating the event to the window, hence the menu shortcut won't be
// triggered. However, overriding this method also means the cmd+key event won't be
// handled in webview, which means the key cannot be listened by JavaScript.
func webviewPerformKeyEquivalent(self, event ID) (handled bool) {
	enterObject(webviews, self, "performKeyEquivalent", func(w *wryWebViewIvars) {
		if !w.isChild {
			handled = sys.WebViewSuperPerformKeyEquivalent(self, event)
		}
	})
	return handled
}

// webviewInputAccessoryView is inputAccessoryView. The result is autoreleased. The builder gets the ID of the web
// view, borrowed, and returns an Owned, whose reference is used up, or nil to have no accessory view.
func webviewInputAccessoryView(self ID) ID {
	var view ID
	enterObject(webviews, self, "inputAccessoryView", func(w *wryWebViewIvars) {
		if w.inputAccessoryViewBuilder == nil {
			view = ui.WebViewSuperInputAccessoryView(self)
			return
		}
		switch built := w.inputAccessoryViewBuilder(self).(type) {
		case nil:
		case Owned:
			view = built.take()
		default:
			slog.Error("wry: the input accessory view must be a UIView in an Owned", "got", built)
		}
	})
	return sys.Autorelease(view)
}

// webviewAcceptsFirstMouse is acceptsFirstMouse:.
func webviewAcceptsFirstMouse(self ID) (accepts bool) {
	enterObject(webviews, self, "acceptsFirstMouse", func(w *wryWebViewIvars) { accepts = w.acceptFirstMouse })
	return accepts
}

// The methods of NSDraggingDestination. The operation is a set of NSDragOperation; a panic
// refuses the drag.

func webviewDraggingEntered(self, info ID) (operation uint) {
	enterObject(webviews, self, "draggingEntered", func(w *wryWebViewIvars) {
		operation = draggingEntered(self, w, info)
	})
	return operation
}

func webviewDraggingUpdated(self, info ID) (operation uint) {
	enterObject(webviews, self, "draggingUpdated", func(w *wryWebViewIvars) {
		operation = draggingUpdated(self, w, info)
	})
	return operation
}

func webviewPerformDragOperation(self, info ID) (done bool) {
	enterObject(webviews, self, "performDragOperation", func(w *wryWebViewIvars) {
		done = performDragOperation(self, w, info)
	})
	return done
}

func webviewDraggingExited(self, info ID) {
	enterObject(webviews, self, "draggingExited", func(w *wryWebViewIvars) { draggingExited(self, w, info) })
}

func webviewOtherMouseDown(self, event ID) {
	enterObject(webviews, self, "otherMouseDown", func(w *wryWebViewIvars) { otherMouseDown(self, event) })
}

func webviewOtherMouseUp(self, event ID) {
	enterObject(webviews, self, "otherMouseUp", func(w *wryWebViewIvars) { otherMouseUp(self, event) })
}
