// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"math"

	"github.com/choism4/gouri/internal/port/sys/win32"
)

var callDoubleAddress uintptr // of callDouble in double_windows_arm64.s

// setDouble calls a method with one double.
func (o comObject) setDouble(slot uintptr, value float64) error {
	r, _, _ := win32.ComSyscall(callDoubleAddress, uintptr(o.pointer), uintptr(math.Float64bits(value)), o.method(slot))
	return NativeSys{}.check(HRESULT(r))
}
