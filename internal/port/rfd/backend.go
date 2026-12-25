// SPDX-License-Identifier: MIT
//
// Translated from rfd 0.17.2, src/lib.rs, src/backend.rs and src/oneshot.rs.

// Package rfd translates rfd 0.17.2, the native dialogs of tauri-plugin-dialog, with the features that plugin
// asks for: gtk3 on Linux and common-controls-v6 on Windows. It is a leaf: nothing here knows of an application.
//
// Only what the plugin calls is translated, which is the asynchronous half. Blocking makes one of its dialogs behave
// as the types MessageDialog and FileDialog of upstream.
package rfd

import "runtime"

// RawWindowHandle is raw_window_handle::RawWindowHandle with the one field that the system has.
type RawWindowHandle struct {
	NSView uintptr // AppKit
	HWND   uintptr // Win32
}

// DialogFutureType is backend::DialogFutureType. Calling it is to wait for the answer, once, and on the thread of the
// event loop only after Blocking. On macOS and Linux the dialog is there as soon as the future is; on Windows, as
// upstream, waiting is what shows it.
type DialogFutureType[T any] func() T

// spawnThread is std::thread::spawn: fn gets a thread of its own, which ends with it. A goroutine that ends
// while it is locked to its thread takes the thread along. That matters on Windows, where a dialog attaches the
// input of its thread to that of its owner: a pooled thread would live on with a message queue nobody empties.
func spawnThread(fn func()) {
	go func() {
		runtime.LockOSThread()
		fn()
	}()
}

// onThread is the pair of a oneshot channel and a thread that upstream writes out at every use.
func onThread[T any](fn func() T) DialogFutureType[T] {
	return func() T {
		answer := make(chan T, 1)
		spawnThread(func() { answer <- fn() })
		return <-answer
	}
}
