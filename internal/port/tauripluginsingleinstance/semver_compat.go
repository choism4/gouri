// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-single-instance 2.5.5, src/semver_compat.rs.

package tauripluginsingleinstance

import (
	"fmt"
	"strings"
)

// SemverCompatString mirrors semver_compat::semver_compat_string.
func SemverCompatString(version string) string {
	// Pre-release versions always isolate each version separately.
	base, _, _ := strings.Cut(version, "+")
	if strings.Contains(base, "-") {
		return strings.NewReplacer(".", "_", "-", "_").Replace(version)
	}
	parts := strings.Split(base, ".")
	if len(parts) < 3 {
		return strings.ReplaceAll(version, ".", "_")
	}
	major, minor, patch := parts[0], parts[1], parts[2]
	if major == "0" {
		if minor == "0" {
			return fmt.Sprintf("0_0_%s", patch)
		}
		return fmt.Sprintf("0_%s_x", minor)
	}
	return fmt.Sprintf("%s_x_x", major)
}
