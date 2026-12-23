// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ios.rs.

package tauri

import (
	"errors"
	"runtime"
	"sync/atomic"
)

type PluginMessageCallback func(id, success int32, data string)
type ChannelSendDataCallback func(id uint64, data string) error

// IOSBridge borrows the WKWebView and UIViewController only inside WithWebview.
// Swift owns the registered plugin. Callbacks carry no Go pointers into Swift.
type IOSBridge interface {
	RunPluginCommand(int32, string, string, string, PluginMessageCallback, ChannelSendDataCallback) error
	RegisterPlugin(string, IOSPluginBinding, string, any) error
	OnWebviewCreated(view, controller any) error
	LogStdout() error
}

func HandleIOSPluginResponse(id, success int32, data string) {
	mobileCalls.answer(id, success == 1, data)
}

var nativeIOS atomic.Pointer[IOSBridge]

// InstallIOSBridge is called once by the generated iOS entry package.
// A context-specific bridge still takes precedence.
func InstallIOSBridge(b IOSBridge) {
	if b == nil || !nativeIOS.CompareAndSwap(nil, &b) {
		panic("invalid or duplicate iOS plugin bridge")
	}
}
func defaultIOSBridge() IOSBridge {
	if b := nativeIOS.Load(); b != nil {
		return *b
	}
	return nil
}

func (h *AppHandle) iosBridge() IOSBridge {
	if h != nil && h.core != nil && h.core.context != nil && h.core.context.IOS != nil {
		return h.core.context.IOS
	}
	return defaultIOSBridge()
}

// Each argument is retained exactly through the foreign call. Release in
// reverse order even if a later allocation or the call itself fails.
func withSwiftStrings[T any](makeString func(string) (T, error), release func(T), call func([]T) error, values ...string) error {
	args := make([]T, 0, len(values))
	for _, value := range values {
		arg, err := makeString(value)
		if err != nil {
			return err
		}
		defer release(arg)
		args = append(args, arg)
	}
	return call(args)
}

// SwiftBridge owns the SwiftRs string retains. T is an opaque reference.
// Native callbacks have process lifetime and route by call or channel ID.
type SwiftBridge[T any] struct {
	String      func(string) (T, error)
	Release     func(T)
	Run         func(int32, T, T, T) bool
	HasRegister func() bool
	Register    func(T, uintptr, T, uintptr)
	Created     func(uintptr, uintptr) bool
	Log         func() bool
	Scenes      func() bool
}

func (b SwiftBridge[T]) RunPluginCommand(id int32, name, cmd, data string, _ PluginMessageCallback, _ ChannelSendDataCallback) error {
	return withSwiftStrings(b.String, b.Release, func(args []T) error {
		if !b.Run(id, args[0], args[1], args[2]) {
			return MissingSliceError{"iOS run_plugin_command"}
		}
		return nil
	}, name, cmd, data)
}
func (b SwiftBridge[T]) RegisterPlugin(name string, init IOSPluginBinding, config string, view any) error {
	if !b.HasRegister() {
		return MissingSliceError{"iOS register_plugin"}
	}
	v, ok := view.(uintptr)
	if view != nil && (!ok || v == 0) {
		return errors.New("invalid WKWebView")
	}
	return withSwiftStrings(b.String, b.Release, func(args []T) error {
		// The borrowed result of the initializer cannot cross a thread hop
		// before the Swift plugin manager has retained it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		plugin := init()
		if plugin == 0 {
			return errors.New("iOS plugin initializer returned nil")
		}
		b.Register(args[0], plugin, args[1], v)
		return nil
	}, name, config)
}
func (b SwiftBridge[T]) OnWebviewCreated(view, controller any) error {
	v, _ := view.(uintptr)
	c, _ := controller.(uintptr)
	if v == 0 || c == 0 {
		return errors.New("missing iOS webview or view controller")
	}
	if !b.Created(v, c) {
		return MissingSliceError{"iOS on_webview_created"}
	}
	return nil
}
func (b SwiftBridge[T]) LogStdout() error {
	if !b.Log() {
		return MissingSliceError{"iOS log_stdout"}
	}
	return nil
}
func (b SwiftBridge[T]) SupportsMultipleScenes() bool { return b.Scenes() }
