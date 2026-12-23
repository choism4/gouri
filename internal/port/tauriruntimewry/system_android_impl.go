//go:build android

// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"os"
	"syscall"

	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	jni "github.com/choism4/gouri/internal/port/wry/android"
)

// NativeSystem takes the loop already attached by the mobile entry point.
// Construct and run the runtime on that same locked thread.
func NativeSystem(backend *a.Backend, loop *a.EventLoop, pipe *jni.MainPipe) System {
	return &androidSystem{backend: backend, attached: loop, pipe: pipe, thread: func() uint64 { return uint64(syscall.Gettid()) }, exit: os.Exit}
}
