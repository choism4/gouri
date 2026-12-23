// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/raw_input.rs.
//
// Departure from upstream: a device type Windows does not document gives no information.
// Upstream panics.

package windows

import (
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao"
)

func getRawInputDeviceList() ([]RAWINPUTDEVICELIST, bool) {
	numDevices, ok := sys.GetRawInputDeviceList(nil)
	if !ok {
		return nil, false
	}
	buffer := make([]RAWINPUTDEVICELIST, numDevices)
	numStored, ok := sys.GetRawInputDeviceList(buffer)
	if !ok {
		return nil, false
	}
	// A device can be unplugged between the two calls.
	return buffer[:min(numStored, numDevices)], true
}

// rawDeviceInfo is RawDeviceInfo: one of RID_DEVICE_INFO_MOUSE, RID_DEVICE_INFO_KEYBOARD
// and RID_DEVICE_INFO_HID.
type rawDeviceInfo interface{ isRawDeviceInfo() }

func (RID_DEVICE_INFO_MOUSE) isRawDeviceInfo()    {}
func (RID_DEVICE_INFO_KEYBOARD) isRawDeviceInfo() {}
func (RID_DEVICE_INFO_HID) isRawDeviceInfo()      {}

func rawDeviceInfoFrom(info *RID_DEVICE_INFO) (rawDeviceInfo, bool) {
	union := unsafe.Pointer(&info.Union)
	switch info.DwType {
	case RIM_TYPEMOUSE:
		return *(*RID_DEVICE_INFO_MOUSE)(union), true
	case RIM_TYPEKEYBOARD:
		return *(*RID_DEVICE_INFO_KEYBOARD)(union), true
	case RIM_TYPEHID:
		return *(*RID_DEVICE_INFO_HID)(union), true
	}
	return nil, false
}

func getRawInputDeviceInfo(handle uintptr) (rawDeviceInfo, bool) {
	info := RID_DEVICE_INFO{CbSize: uint32(unsafe.Sizeof(RID_DEVICE_INFO{}))}
	status := sys.GetRawInputDeviceInfo(handle, &info)
	if status == ^uint32(0) || status == 0 {
		return nil, false
	}
	return rawDeviceInfoFrom(&info)
}

func getRawInputDeviceName(handle uintptr) (string, bool) {
	minimumSize := uint32(0)
	if status := sys.GetRawInputDeviceName(handle, nil, &minimumSize); status != 0 {
		return "", false
	}
	name := make([]uint16, minimumSize)
	status := sys.GetRawInputDeviceName(handle, name, &minimumSize)
	if status == ^uint32(0) || status == 0 {
		return "", false
	}
	return wcharToString(name[:min(int(minimumSize), len(name))]), true
}

func registerAllMiceAndKeyboardsForRawInput(windowHandle HWND, filter tao.DeviceEventFilter) bool {
	// RIDEV_DEVNOTIFY: receive hotplug events
	// RIDEV_INPUTSINK: receive events even if we're not in the foreground
	// RIDEV_REMOVE: don't receive device events (requires NULL hwndTarget)
	var flags uint32
	switch filter {
	case tao.DeviceEventFilterAlways:
		windowHandle = 0
		flags = RIDEV_REMOVE
	case tao.DeviceEventFilterUnfocused:
		flags = RIDEV_DEVNOTIFY
	case tao.DeviceEventFilterNever:
		flags = RIDEV_DEVNOTIFY | RIDEV_INPUTSINK
	}

	return sys.RegisterRawInputDevices([]RAWINPUTDEVICE{
		{UsUsagePage: HID_USAGE_PAGE_GENERIC, UsUsage: HID_USAGE_GENERIC_MOUSE, DwFlags: flags, HwndTarget: windowHandle},
		{UsUsagePage: HID_USAGE_PAGE_GENERIC, UsUsage: HID_USAGE_GENERIC_KEYBOARD, DwFlags: flags, HwndTarget: windowHandle},
	})
}

func getRawInputData(handle uintptr) (*RAWINPUT, bool) {
	var data RAWINPUT
	status := sys.GetRawInputData(handle, &data)
	if status == ^uint32(0) || status == 0 {
		return nil, false
	}
	return &data, true
}

// buttonFlagsToElementState returns false if the button did not change.
func buttonFlagsToElementState(buttonFlags, downFlag, upFlag uint16) (tao.ElementState, bool) {
	// We assume the same button won't be simultaneously pressed and released.
	if buttonFlags&downFlag == downFlag {
		return tao.ElementStatePressed, true
	} else if buttonFlags&upFlag == upFlag {
		return tao.ElementStateReleased, true
	}
	return 0, false
}

// rawMouseButtonState returns the new state of the left, the middle and the right
// button, nil for one that did not change.
func rawMouseButtonState(buttonFlags uint16) (states [3]*tao.ElementState) {
	for i, flags := range [3][2]uint16{
		{RI_MOUSE_LEFT_BUTTON_DOWN, RI_MOUSE_LEFT_BUTTON_UP},
		{RI_MOUSE_MIDDLE_BUTTON_DOWN, RI_MOUSE_MIDDLE_BUTTON_UP},
		{RI_MOUSE_RIGHT_BUTTON_DOWN, RI_MOUSE_RIGHT_BUTTON_UP},
	} {
		if state, ok := buttonFlagsToElementState(buttonFlags, flags[0], flags[1]); ok {
			states[i] = &state
		}
	}
	return states
}
