// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform_impl/ios/mod.rs.
// I2 owns the modules re-exported by mod.rs.
package ios

type KeyEventExtra struct{}
type DeviceID struct{ UIScreen uintptr }

func DummyDeviceID() DeviceID { return DeviceID{} }

// The Rust enum has no variants. No implementation is supplied.
type OsError interface {
	error
	iosError()
}

func AssertMainThread(main bool, message string) {
	if !main {
		panic(message)
	}
}
