// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/mod.rs (DeviceId, WindowId,
// DEVICE_ID, wrap_device_id). Parent and PlatformSpecificWindowBuilderAttributes are in
// window_create.go, KeyEventExtra is in keyboard.go. The OsError conversions are Rust
// only.

package windows

import (
	"cmp"
	"fmt"

	"github.com/choism4/gouri/internal/port/tao"
)

// DeviceID is DeviceId: the raw input handle of a device, 0 if unknown.
type DeviceID uintptr

// PersistentIdentifier is DeviceId::persistent_identifier.
func (d DeviceID) PersistentIdentifier() (string, bool) {
	if d == 0 {
		return "", false
	}
	return getRawInputDeviceName(uintptr(d))
}

func (d DeviceID) String() string { return fmt.Sprintf("DeviceId(%d)", int64(d)) }

// Equal implements tao.PlatformDeviceId.
func (d DeviceID) Equal(other tao.PlatformDeviceId) bool {
	o, ok := other.(DeviceID)
	return ok && d == o
}

// Compare implements tao.PlatformDeviceId.
func (d DeviceID) Compare(other tao.PlatformDeviceId) int {
	o, ok := other.(DeviceID)
	if !ok {
		return -1
	}
	return cmp.Compare(int64(d), int64(o))
}

// deviceID is DEVICE_ID. Constant device ID, to be removed when this backend is updated
// to report real device IDs.
var deviceID = wrapDeviceID(0)

func wrapDeviceID(id uintptr) tao.DeviceId { return tao.NewDeviceId(DeviceID(id)) }

func (w WindowID) String() string { return fmt.Sprintf("WindowId(%d)", int64(w)) }

// Equal implements tao.PlatformWindowId.
func (w WindowID) Equal(other tao.PlatformWindowId) bool {
	o, ok := other.(WindowID)
	return ok && w == o
}

// Compare implements tao.PlatformWindowId.
func (w WindowID) Compare(other tao.PlatformWindowId) int {
	o, ok := other.(WindowID)
	if !ok {
		return -1
	}
	return cmp.Compare(int64(w), int64(o))
}

// rootWindowID is RootWindowId(WindowId(window.0 as _)).
func rootWindowID(window HWND) tao.WindowId { return tao.NewWindowId(WindowID(window)) }

// hwndOf is the window a tao.WindowId of this backend stands for, 0 for another one.
func hwndOf(id tao.WindowId) HWND {
	w, _ := id.Inner().(WindowID)
	return HWND(w)
}
