// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// WebKit entry points for the sample archive.
package main

/*
#include <stdint.h>
void gouri_sample(uintptr_t,int);
*/
import "C"

import (
	"log/slog"
	"runtime"
	"runtime/cgo"

	wk "github.com/choism4/gouri/internal/port/wry/wkwebview"
)

func reportWebKitPanic() {
	if p := recover(); p != nil {
		slog.Error("wry: WebKit callback failed", "panic", p)
		C.gouri_sample(0, 4)
	}
}

//export wkEvent
func wkEvent(kind C.int, a, b, c C.uintptr_t) C.uintptr_t {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer reportWebKitPanic()
	self := webID(a)
	switch kind {
	case 0:
		wk.UIKitDealloc(self)
	case 1:
		v, super := wk.UIKitAccessory(self)
		if super {
			return ^C.uintptr_t(0)
		}
		return C.uintptr_t(v)
	case 2:
		if wk.UIKitChild(self) {
			return 1
		}
	case 3:
		wk.UIKitMessage(self, webID(b))
	case 4:
		wk.UIKitObserve(self, webID(b), textID(c))
	case 5:
		wk.UIKitStart(self, webID(b), webID(c))
	case 6:
		wk.UIKitStop(self, webID(b))
	}
	return 0
}

//export wkResult
func wkResult(token, value C.uintptr_t) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer reportWebKitPanic()
	cgo.Handle(token).Value().(func(webID))(webID(value))
}

//export wkDispose
func wkDispose(token C.uintptr_t) {
	defer reportWebKitPanic()
	cgo.Handle(token).Delete()
}
