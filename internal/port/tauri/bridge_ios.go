//go:build ios && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauri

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
	"errors"
	"log/slog"
	"runtime"
	"unsafe"
)

type swiftBridge struct{}

func init() { nativeIOS = swiftBridge{} }

// The SwiftRs constructor returns an autoreleased object. The C adapter
// retains it before draining its pool. Keep that retain through the Swift call.
func swiftString(s string) (unsafe.Pointer, error) {
	bytes := C.CString(s)
	defer C.free(unsafe.Pointer(bytes))
	v := C.gouri_sr_string(bytes, C.intptr_t(len(s)))
	if v == nil {
		return nil, MissingSliceError{"SwiftRs string_from_bytes"}
	}
	return v, nil
}
func (swiftBridge) RunPluginCommand(id int32, name, cmd, data string, _ PluginMessageCallback, _ ChannelSendDataCallback) error {
	return withSwiftStrings(swiftString, releaseSwiftString, func(args []unsafe.Pointer) error {
		if C.gouri_run_plugin(C.int32_t(id), args[0], args[1], args[2]) == 0 {
			return MissingSliceError{"iOS run_plugin_command"}
		}
		return nil
	}, name, cmd, data)
}
func releaseSwiftString(p unsafe.Pointer) { C.gouri_sr_release(p) }
func (swiftBridge) RegisterPlugin(name string, init IOSPluginBinding, config string, view any) error {
	if C.gouri_has_register() == 0 {
		return MissingSliceError{"iOS register_plugin"}
	}
	v, ok := view.(uintptr)
	if view != nil && (!ok || v == 0) {
		return errors.New("invalid WKWebView")
	}
	return withSwiftStrings(swiftString, releaseSwiftString, func(args []unsafe.Pointer) error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		plugin := init()
		if plugin == 0 {
			return errors.New("iOS plugin initializer returned nil")
		}
		C.gouri_register_plugin(args[0], C.uintptr_t(plugin), args[1], C.uintptr_t(v))
		return nil
	}, name, config)
}
func (swiftBridge) OnWebviewCreated(view, controller any) error {
	v, _ := view.(uintptr)
	c, _ := controller.(uintptr)
	if v == 0 || c == 0 {
		return errors.New("missing iOS webview or view controller")
	}
	if C.gouri_webview_created(C.uintptr_t(v), C.uintptr_t(c)) == 0 {
		return MissingSliceError{"iOS on_webview_created"}
	}
	return nil
}
func (swiftBridge) LogStdout() error {
	if C.gouri_plugin_log() == 0 {
		return MissingSliceError{"iOS log_stdout"}
	}
	return nil
}
func (swiftBridge) SupportsMultipleScenes() bool { return C.gouri_multiple_scenes() != 0 }
func protectSwift() {
	if recover() != nil {
		slog.Error("panic in Swift plugin callback")
	}
}

//export GouriPluginReply
func GouriPluginReply(id C.intptr_t, ok C.int, data *C.char) {
	defer protectSwift()
	iosPluginResponse(int32(id), int32(ok), C.GoString(data))
}

//export GouriChannelData
func GouriChannelData(id C.uint64_t, data *C.char) {
	defer protectSwift()
	if err := SendChannelData(uint64(id), C.GoString(data)); err != nil {
		slog.Error("Swift plugin channel", "error", err)
	}
}
