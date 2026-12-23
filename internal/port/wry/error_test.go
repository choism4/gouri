// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests written for the Go translation of src/error.rs; upstream has none.

package wry

import (
	"errors"
	"testing"
)

func TestErrorMessages(t *testing.T) {
	base := errors.New("boom")
	cases := []struct {
		name string
		err  Error
		want string
	}{
		{"GlibError", GlibError{Err: base}, "boom"},
		{"GlibError nil", GlibError{}, ""},
		{"GlibBoolError", GlibBoolError{Err: base}, "boom"},
		{"MissingManagerError", MissingManagerError{}, "Fail to fetch security manager"},
		{"X11DisplayNotFoundError", X11DisplayNotFoundError{}, "Couldn't find X11 Display"},
		{"XlibError", XlibError{Err: base}, "boom"},
		{"InitScriptError", InitScriptError{}, "Failed to initialize the script"},
		// Upstream quirk: literal "((1))" instead of "{1}".
		{"RPCScriptError quirk", RPCScriptError{First: "alpha", Second: "beta"}, "Bad RPC request: alpha ((1))"},
		{"NulError", NulError{Err: base}, "boom"},
		{"ReceiverError", ReceiverError{Err: base}, "boom"},
		{"ReceiverTimeoutError", ReceiverTimeoutError{Err: base}, "boom"},
		{"SenderError", SenderError{Err: base}, "boom"},
		{"MessageSenderError", MessageSenderError{}, "Failed to send the message"},
		{"IOError", IOError{Err: base}, "IO error: boom"},
		{"WebView2Error", WebView2Error{Err: base}, "WebView2 error: boom"},
		{"HTTPError", HTTPError{Err: base}, "boom"},
		{"InfallibleError", InfallibleError{Err: base}, "Infallible error, something went really wrong: boom"},
		{"JniError", JniError{Err: base}, "boom"},
		{"ProxyEndpointCreationFailedError", ProxyEndpointCreationFailedError{}, "Failed to create proxy endpoint"},
		{"WindowHandleError", WindowHandleError{Err: base}, "boom"},
		{"UnsupportedWindowHandleError", UnsupportedWindowHandleError{}, "the window handle kind is not supported"},
		{"Utf8Error", Utf8Error{Err: base}, "boom"},
		{"CrossBeamRecvError", CrossBeamRecvError{Err: base}, "boom"},
		{"NotMainThreadError", NotMainThreadError{}, "not on the main thread"},
		{"CustomProtocolTaskInvalidError", CustomProtocolTaskInvalidError{}, "Custom protocol task is invalid."},
		{
			"URLSchemeRegisterError",
			URLSchemeRegisterError{Scheme: "app"},
			"Failed to register URL scheme: app, could be due to invalid URL scheme or the scheme is already registered.",
		},
		{
			"DuplicateCustomProtocolError",
			DuplicateCustomProtocolError{Name: "wry"},
			"Duplicate custom protocol 'wry' registered on the WebViewBuilder",
		},
		{
			"ContextDuplicateCustomProtocolError",
			ContextDuplicateCustomProtocolError{Name: "wry"},
			"Duplicate custom protocol 'wry' registered on the same web context on Linux",
		},
		{"URLParseError", URLParseError{Err: base}, "boom"},
		{"DataStoreInUseError", DataStoreInUseError{}, "data store is currently opened"},
		{"ActivityNotFoundError", ActivityNotFoundError{}, "Activity not found"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.err.Error(); got != tc.want {
				t.Fatalf("Error() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestErrorUnwrap(t *testing.T) {
	sentinel := errors.New("inner")
	wrapped := []error{
		GlibError{Err: sentinel},
		GlibBoolError{Err: sentinel},
		XlibError{Err: sentinel},
		NulError{Err: sentinel},
		ReceiverError{Err: sentinel},
		ReceiverTimeoutError{Err: sentinel},
		SenderError{Err: sentinel},
		IOError{Err: sentinel},
		WebView2Error{Err: sentinel},
		HTTPError{Err: sentinel},
		InfallibleError{Err: sentinel},
		JniError{Err: sentinel},
		WindowHandleError{Err: sentinel},
		Utf8Error{Err: sentinel},
		CrossBeamRecvError{Err: sentinel},
		URLParseError{Err: sentinel},
	}
	for _, err := range wrapped {
		if !errors.Is(err, sentinel) {
			t.Fatalf("expected errors.Is(%T, sentinel) to be true", err)
		}
	}
}
