// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/document_title_changed_observer.rs.

package wkwebview

type documentTitleChangedObserverIvars struct {
	object  ID // the web view, retained
	handler func(string)

	observing bool // not in upstream: init has not failed
}

// titleObserveValue is observeValueForKeyPath:ofObject:change:context:.
func titleObserveValue(self ID, keyPath string, object ID) {
	enterObject(titleObservers, self, "observeValueForKeyPath", func(o *documentTitleChangedObserverIvars) {
		if keyPath == "title" && object != 0 {
			o.handler(sys.WebViewTitle(object))
		}
	})
}

// newDocumentTitleChangedObserver returns an owned object, or 0.
func newDocumentTitleChangedObserver(webview ID, handler func(string)) ID {
	ivars := &documentTitleChangedObserverIvars{object: sys.Retain(webview), handler: handler}
	observer := newObject(titleObservers, ivars, sys.AllocDocumentTitleChangedObserver, sys.InitObject,
		func() { sys.Release(webview) })
	if observer == 0 {
		return 0
	}
	ivars.observing = true
	sys.WebViewObserveTitle(webview, observer)
	return observer
}

// drop is Drop. self is being deallocated.
func (o *documentTitleChangedObserverIvars) drop(self ID) {
	if o.observing {
		sys.WebViewRemoveTitleObserver(o.object, self)
	}
	sys.Release(o.object)
}
