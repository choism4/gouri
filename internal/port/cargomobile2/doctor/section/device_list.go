// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/section/device_list.rs.
// M2 (Android adb) and M3 (Apple simctl/devicectl/ios-deploy) plug in list funcs.

package section

import "fmt"

// CheckDeviceList mirrors doctor::section::device_list::check.
func CheckDeviceList(appleDevices func() ([]string, error), androidDevices func() ([]string, error)) *Section {
	sec := NewSection("Connected devices")
	if appleDevices != nil {
		list, err := appleDevices()
		if err != nil {
			sec.WithFailure(fmt.Sprintf("Failed to get iOS device list: %v", err))
		} else {
			sec.WithVictories(list)
		}
	}
	if androidDevices != nil {
		list, err := androidDevices()
		if err != nil {
			sec.WithFailure(fmt.Sprintf("Failed to get Android device list: %v", err))
		} else {
			sec.WithVictories(list)
		}
	}
	if sec.IsEmpty() {
		sec.WithVictory("No connected devices were found")
	}
	return sec
}
