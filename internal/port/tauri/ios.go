// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ios.rs.

package tauri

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

func iosPluginResponse(id, success int32, data string) { mobileCalls.answer(id, success == 1, data) }

var nativeIOS IOSBridge

func (h *AppHandle) iosBridge() IOSBridge {
	if h != nil && h.core != nil && h.core.context != nil && h.core.context.IOS != nil {
		return h.core.context.IOS
	}
	return nativeIOS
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
