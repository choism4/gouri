// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import "math"

// setDouble calls a method with one double. syscall.SyscallN copies the first four
// arguments to the floating point registers too.
func (o comObject) setDouble(slot uintptr, value float64) error {
	return o.call(slot, uintptr(math.Float64bits(value)))
}
