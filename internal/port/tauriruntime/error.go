// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/lib.rs (the Error enum).
//
// Upstream marks Error as #[non_exhaustive]. FailedToRemoveDataStore exists only on macOS and iOS
// there, here always. Infallible cannot be made there, so it is left out.
//
// The errors at the end are not in upstream: they are for mistakes that Rust refuses to compile.

package tauriruntime

import "errors"

// Error is the sealed interface for the errors of a runtime. Variants without a cause are
// comparable, so errors.Is(err, WindowNotFoundError{}) works.
type Error interface {
	error
	runtimeError()
}

func withCause(text string, cause error) string {
	if cause == nil {
		return text
	}
	return text + cause.Error()
}

// CreateWebviewError is Error::CreateWebview.
type CreateWebviewError struct{ Err error }

func (CreateWebviewError) runtimeError()   {}
func (e CreateWebviewError) Unwrap() error { return e.Err }
func (e CreateWebviewError) Error() string { return withCause("failed to create webview: ", e.Err) }

// CreateWindowError is Error::CreateWindow. Upstream has no cause.
type CreateWindowError struct{}

func (CreateWindowError) runtimeError() {}
func (CreateWindowError) Error() string { return "failed to create window" }

// InvalidWindowLabelError is Error::InvalidWindowLabel.
type InvalidWindowLabelError struct{}

func (InvalidWindowLabelError) runtimeError() {}
func (InvalidWindowLabelError) Error() string {
	return "Window labels must only include alphanumeric characters, `-`, `/`, `:` and `_`."
}

// FailedToSendMessageError is Error::FailedToSendMessage: the loop has ended, so the call was never
// carried out and never will be.
type FailedToSendMessageError struct{}

func (FailedToSendMessageError) runtimeError() {}
func (FailedToSendMessageError) Error() string { return "failed to send message to the webview" }

// FailedToReceiveMessageError is Error::FailedToReceiveMessage: there is no answer, because the
// window or webview is gone or the loop ended meanwhile.
type FailedToReceiveMessageError struct{}

func (FailedToReceiveMessageError) runtimeError() {}
func (FailedToReceiveMessageError) Error() string { return "failed to receive message from webview" }

// JSONError is Error::Json.
type JSONError struct{ Err error }

func (JSONError) runtimeError()   {}
func (e JSONError) Unwrap() error { return e.Err }
func (e JSONError) Error() string { return withCause("JSON error: ", e.Err) }

// InvalidIconError is Error::InvalidIcon.
type InvalidIconError struct{ Err error }

func (InvalidIconError) runtimeError()   {}
func (e InvalidIconError) Unwrap() error { return e.Err }
func (e InvalidIconError) Error() string { return withCause("invalid icon: ", e.Err) }

// FailedToGetMonitorError is Error::FailedToGetMonitor.
type FailedToGetMonitorError struct{}

func (FailedToGetMonitorError) runtimeError() {}
func (FailedToGetMonitorError) Error() string { return "failed to get monitor" }

// FailedToGetCursorPositionError is Error::FailedToGetCursorPosition.
type FailedToGetCursorPositionError struct{}

func (FailedToGetCursorPositionError) runtimeError() {}
func (FailedToGetCursorPositionError) Error() string { return "failed to get cursor position" }

// InvalidHeaderNameError is Error::InvalidHeaderName.
type InvalidHeaderNameError struct{ Err error }

func (InvalidHeaderNameError) runtimeError()   {}
func (e InvalidHeaderNameError) Unwrap() error { return e.Err }
func (e InvalidHeaderNameError) Error() string { return withCause("Invalid header name: ", e.Err) }

// InvalidHeaderValueError is Error::InvalidHeaderValue.
type InvalidHeaderValueError struct{ Err error }

func (InvalidHeaderValueError) runtimeError()   {}
func (e InvalidHeaderValueError) Unwrap() error { return e.Err }
func (e InvalidHeaderValueError) Error() string { return withCause("Invalid header value: ", e.Err) }

// InvalidStatusCodeError is Error::InvalidStatusCode.
type InvalidStatusCodeError struct{ Err error }

func (InvalidStatusCodeError) runtimeError()   {}
func (e InvalidStatusCodeError) Unwrap() error { return e.Err }
func (e InvalidStatusCodeError) Error() string { return withCause("Invalid status code: ", e.Err) }

// InvalidMethodError is Error::InvalidMethod.
type InvalidMethodError struct{ Err error }

func (InvalidMethodError) runtimeError()   {}
func (e InvalidMethodError) Unwrap() error { return e.Err }
func (e InvalidMethodError) Error() string { return withCause("Invalid method: ", e.Err) }

// EventLoopClosedError is Error::EventLoopClosed, the answer of an EventLoopProxy after the end.
type EventLoopClosedError struct{}

func (EventLoopClosedError) runtimeError() {}
func (EventLoopClosedError) Error() string { return "the event loop has been closed" }

// InvalidProxyURLError is Error::InvalidProxyUrl.
type InvalidProxyURLError struct{}

func (InvalidProxyURLError) runtimeError() {}
func (InvalidProxyURLError) Error() string { return "Invalid proxy url" }

// WindowNotFoundError is Error::WindowNotFound.
type WindowNotFoundError struct{}

func (WindowNotFoundError) runtimeError() {}
func (WindowNotFoundError) Error() string { return "window not found" }

// FailedToRemoveDataStoreError is Error::FailedToRemoveDataStore (macOS and iOS).
type FailedToRemoveDataStoreError struct{}

func (FailedToRemoveDataStoreError) runtimeError() {}
func (FailedToRemoveDataStoreError) Error() string { return "failed to remove data store" }

// ProfileInUseError identifies the live WebView2 instance using a profile.
type ProfileInUseError struct{ Label string }

func (ProfileInUseError) runtimeError()   {}
func (e ProfileInUseError) Error() string { return "profile is in use by webview `" + e.Label + "`" }

// FailedToRemoveProfileError reports a failed profile directory rename.
type FailedToRemoveProfileError struct{ Err error }

func (FailedToRemoveProfileError) runtimeError()   {}
func (e FailedToRemoveProfileError) Unwrap() error { return e.Err }
func (e FailedToRemoveProfileError) Error() string {
	return withCause("failed to remove profile: ", e.Err)
}

// WebviewRuntimeNotInstalledError is Error::WebviewRuntimeNotInstalled.
type WebviewRuntimeNotInstalledError struct{}

func (WebviewRuntimeNotInstalledError) runtimeError() {}
func (WebviewRuntimeNotInstalledError) Error() string {
	return "Could not find the webview runtime, make sure it is installed"
}

// WrongThreadError is not in upstream, where Runtime is not Send: a method of a Runtime was called
// from another thread than the one that made it. Use its Handle there.
type WrongThreadError struct{}

func (WrongThreadError) runtimeError() {}
func (WrongThreadError) Error() string { return "the runtime belongs to another thread" }

// AlreadyUsedError is not in upstream, where the value has been moved: a pending window or webview,
// a window builder or a runtime was used after it was given away or closed.
type AlreadyUsedError struct{ What string }

func (AlreadyUsedError) runtimeError()   {}
func (e AlreadyUsedError) Error() string { return "the " + e.What + " has been used already" }

// InvalidArgumentError is not in upstream, where the type rules it out: an argument is nil that
// must not be, or was made by another runtime.
type InvalidArgumentError struct{ What string }

func (InvalidArgumentError) runtimeError()   {}
func (e InvalidArgumentError) Error() string { return "invalid argument: " + e.What }

// UnsupportedError is not in upstream, where the method does not exist on this system: it should
// have returned a value, and there is none.
type UnsupportedError struct{}

func (UnsupportedError) runtimeError() {}
func (UnsupportedError) Error() string { return errors.ErrUnsupported.Error() }

// Is makes errors.Is(err, errors.ErrUnsupported) work.
func (UnsupportedError) Is(target error) bool { return target == errors.ErrUnsupported }
