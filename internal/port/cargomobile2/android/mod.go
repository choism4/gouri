// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/android/mod.rs.
// Also provides OS-parameterized consts mirroring src/os/{macos,linux,windows}/mod.rs::consts
// so cross-OS tests run on any host.

package android

import "runtime"

const (
	// Name mirrors cargo_mobile2::android::NAME.
	Name = "android"
	// DefaultActivity mirrors cargo_mobile2::android::DEFAULT_ACTIVITY.
	DefaultActivity = "android.app.NativeActivity"
	// DefaultThemeParent mirrors cargo_mobile2::android::DEFAULT_THEME_PARENT.
	DefaultThemeParent = "android:Theme.Material.Light.DarkActionBar"
)

// OSConsts mirrors cargo_mobile2::os::consts for a target GOOS.
type OSConsts struct {
	Clang    string
	Clangxx  string
	Ar       string
	Ld       string
	Readelf  string
	NdkStack string
}

// OSConstsForOS returns cargo_mobile2::os::consts for the given GOOS.
func OSConstsForOS(goos string) OSConsts {
	if goos == "windows" {
		return OSConsts{
			Clang:    "clang.cmd",
			Clangxx:  "clang++.cmd",
			Ar:       "ar.exe",
			Ld:       "ld.exe",
			Readelf:  "readelf.exe",
			NdkStack: "ndk-stack.cmd",
		}
	}
	return OSConsts{
		Clang:    "clang",
		Clangxx:  "clang++",
		Ar:       "ar",
		Ld:       "ld",
		Readelf:  "readelf",
		NdkStack: "ndk-stack",
	}
}

// HostOSConsts returns OSConsts for runtime.GOOS.
func HostOSConsts() OSConsts {
	return OSConstsForOS(runtime.GOOS)
}
