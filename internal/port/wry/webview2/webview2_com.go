// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The errors, wait_with_pump and the completion handlers of webview2-com 0.39.1
// (src/lib.rs and src/callback.rs), written after the originals.

package webview2

import (
	"errors"
	"fmt"

	"github.com/choism4/gouri/internal/port/wry"
)

// WindowsError is webview2_com::Error::WindowsError with its windows::core::Error.
type WindowsError struct {
	Code    HRESULT
	Message string
}

// Error prints what the Display of webview2_com::Error does, which is its Debug.
func (e WindowsError) Error() string {
	return fmt.Sprintf("WindowsError(Error { code: HRESULT(0x%08X), message: %q })", uint32(e.Code), e.Message)
}

// TaskCanceledError is webview2_com::Error::TaskCanceled.
type TaskCanceledError struct{}

func (TaskCanceledError) Error() string { return "TaskCanceled" }

// ErrWebViewClosed is returned by an operation on a closed web view, or whose web view
// or window was closed while it ran. Upstream has neither case.
var ErrWebViewClosed = errors.New("the web view or its window was closed")

func windowsError(sys Sys, code HRESULT) error {
	return WindowsError{Code: code, Message: sys.ErrorMessage(code)}
}

// intoError is From<webview2_com::Error> and From<windows::core::Error> for
// wry::Error (mod.rs:50, 56). Errors that are not from the system pass unchanged.
func intoError(err error) error {
	switch err.(type) {
	case WindowsError, TaskCanceledError:
		return wry.WebView2Error{Err: err}
	}
	return err
}

func isNoInterface(err error) bool {
	var native WindowsError
	return errors.As(err, &native) && native.Code == E_NOINTERFACE
}

// waitWithPump is wait_with_pump (lib.rs:60). ready is rx.try_recv.
//
// Upstream quirk: a WM_QUIT is taken from the queue and not posted again.
//
// Not upstream: the wait ends when the web view is not wanted anymore. The answer may
// then come late or, if the window is gone, never.
func waitWithPump(sys Sys, ready, stopped func() bool) error {
	var msg MSG
	for {
		if ready() {
			return nil
		}
		if stopped() {
			return ErrWebViewClosed
		}
		switch result, err := sys.GetMessageA(&msg); result {
		case -1:
			return err
		case 0:
			return TaskCanceledError{}
		default:
			sys.TranslateMessage(&msg)
			sys.DispatchMessageA(&msg)
		}
	}
}

// completion is a completion handler together with the channel upstream sends its
// result through. Invoke belongs to WebView2, the rest to the function that waits.
type completion[T COMObject] struct {
	sys     Sys
	invoked bool // the FnOnce is used up
	dropped bool // the receiver is gone
	sent    bool // a result is in the channel
	value   Owned[T]
	err     error
}

// invoke is Invoke of the handler. object is borrowed and may be nil.
func (c *completion[T]) invoke(errorCode HRESULT, object T) HRESULT {
	if c.invoked {
		return S_OK
	}
	c.invoked = true
	if c.dropped {
		return E_UNEXPECTED
	}
	switch {
	case errorCode < 0:
		c.err = windowsError(c.sys, errorCode)
	case any(object) == nil:
		c.err = windowsError(c.sys, E_POINTER)
	default:
		c.value = Retain(object)
	}
	c.sent = true
	return S_OK
}

func (c *completion[T]) ready() bool { return c.sent }

// receive moves the result out of the channel.
func (c *completion[T]) receive() (Owned[T], error) {
	value, err := c.value, c.err
	c.value, c.err, c.sent = Owned[T]{}, nil, false
	return value, err
}

// drop drops the receiver, with the result if nobody has received it.
func (c *completion[T]) drop() {
	c.dropped = true
	value, _ := c.receive()
	value.Release()
}

// reply is completion for an answer that is not an object: a completion handler that
// makes a value inside Invoke, and the channel it sends it through.
//
// Not upstream: wait_for_async_operation panics on an answer after the wait has ended.
type reply[T any] struct {
	invoked, dropped, sent bool
	value                  T
	err                    error
}

// invoke is Invoke of the handler. result has the borrowed arguments.
func (r *reply[T]) invoke(result func() (T, error)) HRESULT {
	if r.invoked {
		return S_OK
	}
	r.invoked = true
	if r.dropped {
		return E_UNEXPECTED
	}
	value, err := result()
	if r.dropped { // the wait ended inside result
		return E_UNEXPECTED
	}
	r.value, r.err, r.sent = value, err, true
	return S_OK
}

func (r *reply[T]) wait(sys Sys, stopped func() bool) (T, error) {
	if err := waitWithPump(sys, func() bool { return r.sent }, stopped); err != nil {
		var none T
		return none, err
	}
	return r.value, r.err
}

func (r *reply[T]) drop() { r.dropped = true }
