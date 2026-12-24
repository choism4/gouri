// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform/run_return.rs.

package platform

import (
	"errors"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
)

// ErrRunReturnUnsupported is returned by RunReturnLoop when the wrapped
// PlatformEventLoop does not implement RunReturn.
var ErrRunReturnUnsupported = errors.New("tao/platform: event loop does not support RunReturn")

// EventLoopExtRunReturn mirrors tao::platform::run_return::EventLoopExtRunReturn
// (src/platform/run_return.rs:13-38).
//
// macOS, Windows, and Linux EventLoop implementations satisfy this interface
// directly. Android's EventLoop returns (int32, error) so looper/backend errors
// are surfaced instead of panicking; use RunReturnLoop or android.EventLoop.RunReturn
// to handle Android errors.
type EventLoopExtRunReturn interface {
	RunReturn(handler tao.EventHandler) int32
}

// Compile-time checks matching impl EventLoopExtRunReturn for EventLoop.
var (
	_ EventLoopExtRunReturn = (*macos.EventLoop)(nil)
	_ EventLoopExtRunReturn = (*windows.EventLoop)(nil)
	_ EventLoopExtRunReturn = (*linux.EventLoop)(nil)
)

// RunReturn calls loop.RunReturn(handler), matching
// <EventLoop as EventLoopExtRunReturn>::run_return (src/platform/run_return.rs:44).
func RunReturn(loop EventLoopExtRunReturn, handler tao.EventHandler) int32 {
	return loop.RunReturn(handler)
}

// RunReturnLoop dispatches RunReturn on a shared tao.EventLoop wrapping macOS,
// Windows, Linux, or Android.
func RunReturnLoop(loop tao.EventLoop, handler tao.EventHandler) (int32, error) {
	switch p := loop.Platform().(type) {
	case EventLoopExtRunReturn:
		return p.RunReturn(handler), nil
	case *android.EventLoop:
		return p.RunReturn(handler)
	default:
		return 0, ErrRunReturnUnsupported
	}
}
