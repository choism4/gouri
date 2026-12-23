// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/error.rs.
//
// Upstream marks Error as #[non_exhaustive] and gates several variants with
// #[cfg(...)]. All variants are declared here without build tags; each variant
// notes its upstream cfg guard.

package wry

import "fmt"

// Error is the sealed interface for errors returned by wry.
type Error interface {
	error
	wryError()
}

// GlibError wraps gtk::glib::Error. Upstream cfg: gtk.
type GlibError struct{ Err error }

func (GlibError) wryError() {}
func (e GlibError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e GlibError) Unwrap() error { return e.Err }

// GlibBoolError wraps gtk::glib::BoolError. Upstream cfg: gtk.
type GlibBoolError struct{ Err error }

func (GlibBoolError) wryError() {}
func (e GlibBoolError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e GlibBoolError) Unwrap() error { return e.Err }

// MissingManagerError is Error::MissingManager. Upstream cfg: gtk.
type MissingManagerError struct{}

func (MissingManagerError) wryError()     {}
func (MissingManagerError) Error() string { return "Fail to fetch security manager" }

// X11DisplayNotFoundError is Error::X11DisplayNotFound. Upstream cfg: gtk.
type X11DisplayNotFoundError struct{}

func (X11DisplayNotFoundError) wryError()     {}
func (X11DisplayNotFoundError) Error() string { return "Couldn't find X11 Display" }

// XlibError wraps x11_dl::error::OpenError. Upstream cfg: all(gtk, feature = "x11").
type XlibError struct{ Err error }

func (XlibError) wryError() {}
func (e XlibError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e XlibError) Unwrap() error { return e.Err }

// InitScriptError is Error::InitScriptError.
type InitScriptError struct{}

func (InitScriptError) wryError()     {}
func (InitScriptError) Error() string { return "Failed to initialize the script" }

// RPCScriptError is Error::RpcScriptError(String, String).
//
// Upstream quirk: the format string is literally "Bad RPC request: {0} ((1))"
// (double parentheses instead of braces around 1), so Second is never formatted.
type RPCScriptError struct {
	First  string
	Second string
}

func (RPCScriptError) wryError()       {}
func (e RPCScriptError) Error() string { return fmt.Sprintf("Bad RPC request: %s ((1))", e.First) }

// NulError wraps std::ffi::NulError.
type NulError struct{ Err error }

func (NulError) wryError() {}
func (e NulError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e NulError) Unwrap() error { return e.Err }

// ReceiverError wraps std::sync::mpsc::RecvError.
type ReceiverError struct{ Err error }

func (ReceiverError) wryError() {}
func (e ReceiverError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e ReceiverError) Unwrap() error { return e.Err }

// ReceiverTimeoutError wraps crossbeam_channel::RecvTimeoutError.
// Upstream cfg: target_os = "android".
type ReceiverTimeoutError struct{ Err error }

func (ReceiverTimeoutError) wryError() {}
func (e ReceiverTimeoutError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e ReceiverTimeoutError) Unwrap() error { return e.Err }

// SenderError wraps std::sync::mpsc::SendError<String>.
type SenderError struct{ Err error }

func (SenderError) wryError() {}
func (e SenderError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e SenderError) Unwrap() error { return e.Err }

// MessageSenderError is Error::MessageSender.
type MessageSenderError struct{}

func (MessageSenderError) wryError()     {}
func (MessageSenderError) Error() string { return "Failed to send the message" }

// IOError wraps std::io::Error.
type IOError struct{ Err error }

func (IOError) wryError()       {}
func (e IOError) Error() string { return fmt.Sprintf("IO error: %v", e.Err) }
func (e IOError) Unwrap() error { return e.Err }

// WebView2Error wraps webview2_com::Error. Upstream cfg: target_os = "windows".
type WebView2Error struct{ Err error }

func (WebView2Error) wryError()       {}
func (e WebView2Error) Error() string { return fmt.Sprintf("WebView2 error: %v", e.Err) }
func (e WebView2Error) Unwrap() error { return e.Err }

// HTTPError wraps http::Error.
type HTTPError struct{ Err error }

func (HTTPError) wryError() {}
func (e HTTPError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e HTTPError) Unwrap() error { return e.Err }

// InfallibleError wraps std::convert::Infallible.
type InfallibleError struct{ Err error }

func (InfallibleError) wryError() {}
func (e InfallibleError) Error() string {
	return fmt.Sprintf("Infallible error, something went really wrong: %v", e.Err)
}
func (e InfallibleError) Unwrap() error { return e.Err }

// JniError wraps jni::errors::Error. Upstream cfg: target_os = "android".
type JniError struct{ Err error }

func (JniError) wryError() {}
func (e JniError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e JniError) Unwrap() error { return e.Err }

// ProxyEndpointCreationFailedError is Error::ProxyEndpointCreationFailed.
type ProxyEndpointCreationFailedError struct{}

func (ProxyEndpointCreationFailedError) wryError() {}
func (ProxyEndpointCreationFailedError) Error() string {
	return "Failed to create proxy endpoint"
}

// WindowHandleError wraps raw_window_handle::HandleError.
type WindowHandleError struct{ Err error }

func (WindowHandleError) wryError() {}
func (e WindowHandleError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e WindowHandleError) Unwrap() error { return e.Err }

// UnsupportedWindowHandleError is Error::UnsupportedWindowHandle.
type UnsupportedWindowHandleError struct{}

func (UnsupportedWindowHandleError) wryError() {}
func (UnsupportedWindowHandleError) Error() string {
	return "the window handle kind is not supported"
}

// Utf8Error wraps std::str::Utf8Error.
type Utf8Error struct{ Err error }

func (Utf8Error) wryError() {}
func (e Utf8Error) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e Utf8Error) Unwrap() error { return e.Err }

// CrossBeamRecvError wraps crossbeam_channel::RecvError.
// Upstream cfg: target_os = "android".
type CrossBeamRecvError struct{ Err error }

func (CrossBeamRecvError) wryError() {}
func (e CrossBeamRecvError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e CrossBeamRecvError) Unwrap() error { return e.Err }

// NotMainThreadError is Error::NotMainThread.
type NotMainThreadError struct{}

func (NotMainThreadError) wryError()     {}
func (NotMainThreadError) Error() string { return "not on the main thread" }

// CustomProtocolTaskInvalidError is Error::CustomProtocolTaskInvalid.
type CustomProtocolTaskInvalidError struct{}

func (CustomProtocolTaskInvalidError) wryError() {}
func (CustomProtocolTaskInvalidError) Error() string {
	return "Custom protocol task is invalid."
}

// URLSchemeRegisterError is Error::UrlSchemeRegisterError(String).
type URLSchemeRegisterError struct{ Scheme string }

func (URLSchemeRegisterError) wryError() {}
func (e URLSchemeRegisterError) Error() string {
	return fmt.Sprintf(
		"Failed to register URL scheme: %s, could be due to invalid URL scheme or the scheme is already registered.",
		e.Scheme,
	)
}

// DuplicateCustomProtocolError is Error::DuplicateCustomProtocol(String).
type DuplicateCustomProtocolError struct{ Name string }

func (DuplicateCustomProtocolError) wryError() {}
func (e DuplicateCustomProtocolError) Error() string {
	return fmt.Sprintf("Duplicate custom protocol '%s' registered on the WebViewBuilder", e.Name)
}

// ContextDuplicateCustomProtocolError is Error::ContextDuplicateCustomProtocol(String).
type ContextDuplicateCustomProtocolError struct{ Name string }

func (ContextDuplicateCustomProtocolError) wryError() {}
func (e ContextDuplicateCustomProtocolError) Error() string {
	return fmt.Sprintf(
		"Duplicate custom protocol '%s' registered on the same web context on Linux",
		e.Name,
	)
}

// URLParseError wraps url::ParseError.
// Upstream cfg: any(target_os = "macos", target_os = "ios").
type URLParseError struct{ Err error }

func (URLParseError) wryError() {}
func (e URLParseError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}
func (e URLParseError) Unwrap() error { return e.Err }

// DataStoreInUseError is Error::DataStoreInUse.
// Upstream cfg: any(target_os = "macos", target_os = "ios").
type DataStoreInUseError struct{}

func (DataStoreInUseError) wryError()     {}
func (DataStoreInUseError) Error() string { return "data store is currently opened" }

// ActivityNotFoundError is Error::ActivityNotFound.
// Upstream cfg: target_os = "android".
type ActivityNotFoundError struct{}

func (ActivityNotFoundError) wryError()     {}
func (ActivityNotFoundError) Error() string { return "Activity not found" }
