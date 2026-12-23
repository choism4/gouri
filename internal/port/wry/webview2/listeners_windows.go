// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in wry: the three events that tauri-runtime-wry 2.12.5 (src/lib.rs, 5232 to 5262 and 5344
// to 5440) adds itself to the controller and the webview that wry gives it. WebView2 owns the
// handlers, and nothing removes them, as upstream.

//go:build windows

package webview2

import (
	"unsafe"

	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

const (
	slotControllerGotFocus                      = 15
	slotControllerLostFocus                     = 17
	slotWebViewContainsFullScreenElementChanged = 52
	slotWebViewContainsFullScreenElement        = 54
	focusChangedEventHandler                    = "{05EA24BD-6452-4926-9014-4B82B498135D}"
)

var iidFocusChangedHandler = win32.MustParseGUID(focusChangedEventHandler)

// AddGotFocus is add_GotFocus.
func (w InnerWebView) AddGotFocus(handler func()) error {
	return w.addFocusEvent(slotControllerGotFocus, handler)
}

// AddLostFocus is add_LostFocus.
func (w InnerWebView) AddLostFocus(handler func()) error {
	return w.addFocusEvent(slotControllerLostFocus, handler)
}

func (w InnerWebView) addFocusEvent(slot uintptr, handler func()) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	owned := w.Controller()
	defer owned.Release()
	native, ok := owned.Get().(controller)
	if !ok {
		return ErrWebViewClosed
	}
	return native.addEvent(slot, iidFocusChangedHandler, func(_, _ unsafe.Pointer) error {
		handler()
		return nil
	}, nil)
}

// AddContainsFullScreenElementChanged is add_ContainsFullScreenElementChanged. The handler gets
// ContainsFullScreenElement of the sender.
func (w InnerWebView) AddContainsFullScreenElementChanged(handler func(contains bool)) error {
	if w.IsClosed() {
		return ErrWebViewClosed
	}
	owned := w.WebView()
	defer owned.Release()
	native, ok := owned.Get().(webView2)
	if !ok {
		return ErrWebViewClosed
	}
	return native.addEvent(slotWebViewContainsFullScreenElementChanged,
		webview2sys.IIDCoreWebView2ContainsFullScreenElementChangedEventHandler,
		func(sender, _ unsafe.Pointer) error {
			if sender == nil {
				return WindowsError{}
			}
			var contains int32
			if err := (comObject{sender}).call(slotWebViewContainsFullScreenElement, uintptr(unsafe.Pointer(&contains))); err != nil {
				return err
			}
			handler(contains != 0)
			return nil
		}, nil)
}
