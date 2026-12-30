//go:build !darwin || ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/desktop.rs.

package tauripluginbiometric

const unsupported = "Biometric authentication is not supported on this platform"

func (desktop) status() Status {
	return (&failure{Message: unsupported, Code: notAvailable}).unavailable(0)
}

func (desktop) authenticate(string, AuthOptions) *failure {
	return &failure{Message: unsupported, Code: notAvailable, unavailableDevice: true}
}
