// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import "github.com/ebitengine/purego"

// setDouble calls a method with one double. On arm64 a double belongs in a floating point
// register, which syscall.SyscallN does not fill; purego does. Both go through
// runtime.cgocall, so the method may call back into Go.
func (o comObject) setDouble(slot uintptr, value float64) error {
	var method func(object uintptr, value float64) uintptr
	purego.RegisterFunc(&method, o.method(slot))
	return NativeSys{}.check(HRESULT(method(uintptr(o.pointer), value)))
}
