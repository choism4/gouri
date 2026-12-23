// SPDX-License-Identifier: Apache-2.0 OR MIT
//go:build !darwin && !windows

package helpers

import (
	"os"
	"strings"
)

func hostVersion() string {
	b, _ := os.ReadFile("/etc/os-release")
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "VERSION_ID="); ok {
			return strings.Trim(v, "\"'")
		}
	}
	return ""
}
