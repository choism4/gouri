// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package testchild provides a headless, single-process fixture for testing
// interruption and reaping without relaunching the test binary.
package testchild

import "runtime"

// Sleep runs in the foreground with a bounded lifetime if the test fails.
func Sleep() (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 30"}
	}
	return "sleep", []string{"30"}
}
