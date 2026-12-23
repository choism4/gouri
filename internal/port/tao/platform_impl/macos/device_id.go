// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/mod.rs (device ID only).
package macos

import "github.com/choism4/gouri/internal/port/tao"

// DeviceId is the single placeholder of macos/mod.rs.
type DeviceId struct{}

func (DeviceId) String() string { return "DeviceId" }

func (DeviceId) Equal(o tao.PlatformDeviceId) bool { _, ok := o.(DeviceId); return ok }

func (DeviceId) Compare(o tao.PlatformDeviceId) int {
	if (DeviceId{}).Equal(o) {
		return 0
	}
	return -1
}
