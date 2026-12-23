//go:build ios && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package main

/*
#cgo LDFLAGS: -framework Foundation -framework UIKit
#include <stdint.h>
#include <stdlib.h>
void *gouri_sr_string(const char *, intptr_t);
void gouri_sr_release(void *);
int gouri_has_register(void);
int gouri_run_plugin(int32_t,void *,void *,void *);
void gouri_register_plugin(void *,uintptr_t,void *,uintptr_t);
int gouri_webview_created(uintptr_t,uintptr_t);
int gouri_plugin_log(void);
int gouri_multiple_scenes(void);
*/
import "C"
import (
	"log/slog"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tauri"
)

func init() {
	tauri.InstallIOSBridge(tauri.SwiftBridge[unsafe.Pointer]{
		String:  swiftString,
		Release: func(p unsafe.Pointer) { C.gouri_sr_release(p) },
		Run: func(id int32, name, cmd, data unsafe.Pointer) bool {
			return C.gouri_run_plugin(C.int32_t(id), name, cmd, data) != 0
		},
		HasRegister: func() bool { return C.gouri_has_register() != 0 },
		Register: func(name unsafe.Pointer, plugin uintptr, config unsafe.Pointer, view uintptr) {
			C.gouri_register_plugin(name, C.uintptr_t(plugin), config, C.uintptr_t(view))
		},
		Created: func(view, controller uintptr) bool {
			return C.gouri_webview_created(C.uintptr_t(view), C.uintptr_t(controller)) != 0
		},
		Log:    func() bool { return C.gouri_plugin_log() != 0 },
		Scenes: func() bool { return C.gouri_multiple_scenes() != 0 },
	})
}

// The SwiftRs constructor returns an autoreleased object. The C adapter
// retains it before draining its pool. Keep that retain through the Swift call.
func swiftString(s string) (unsafe.Pointer, error) {
	bytes := C.CString(s)
	defer C.free(unsafe.Pointer(bytes))
	v := C.gouri_sr_string(bytes, C.intptr_t(len(s)))
	if v == nil {
		return nil, tauri.MissingSliceError{Slice: "SwiftRs string_from_bytes"}
	}
	return v, nil
}
func protectSwift() {
	if recover() != nil {
		slog.Error("panic in Swift plugin callback")
	}
}

//export GouriPluginReply
func GouriPluginReply(id C.intptr_t, ok C.int, data *C.char) {
	defer protectSwift()
	tauri.HandleIOSPluginResponse(int32(id), int32(ok), C.GoString(data))
}

//export GouriChannelData
func GouriChannelData(id C.uint64_t, data *C.char) {
	defer protectSwift()
	if err := tauri.SendChannelData(uint64(id), C.GoString(data)); err != nil {
		slog.Error("Swift plugin channel", "error", err)
	}
}
