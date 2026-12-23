// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view.rs, iOS.

package wkwebview

import (
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/wkwebview/ios"
)

// Store the builder on the existing ivar lifetime. Deallocation removes
// it even when init fails and UIKit reuses the address immediately.
type accessoryState struct {
	Delegates
	builder wry.InputAccessoryViewBuilder
}

// UIKitAccessory transfers a +1 result to the native getter. A builder
// returning nil explicitly suppresses the superclass accessory.
func UIKitAccessory(self ID) (result ID, useSuper bool) {
	enterObject(webviews, self, "inputAccessoryView", func(w *WryWebViewIvars) {
		state := w.delegates.(accessoryState)
		if state.builder == nil {
			useSuper = true
			return
		}
		value := state.builder(ios.WKWebView(self))
		if value == nil {
			return
		}
		owned := value.(Owned)
		result = owned.Get()
		if result != 0 {
			owned.id = 0
		}
	})
	return
}
func UIKitChild(self ID) bool { v := webviews[self]; return v != nil && v.IsChild }

// Fixed native callbacks forward to the same maps and handlers as AppKit.
func UIKitDealloc(id ID)                       { deallocObject(id) }
func UIKitMessage(self, message ID)            { messageDidReceive(self, message) }
func UIKitObserve(self, object ID, key string) { titleObserveValue(self, key, object) }
func UIKitStart(self, view, task ID)           { startTask(self, view, task) }
func UIKitStop(self, task ID)                  { stopTask(self, task) }

// UIKitTaskFailed invalidates a response after WebKit rejected a native send.
func UIKitTaskFailed(task ID) {
	if t := schemeTasks[task]; t != nil {
		t.forget()
	}
}
