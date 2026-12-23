// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/os/macos/info.rs.

package osutil

import (
	"regexp"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

var macOSVersionRe = regexp.MustCompile(`macOS (?P<version>.*)`)

// CheckMacOSInfo mirrors src/os/macos/info.rs::check using runner.
func CheckMacOSInfo(runner util.Runner) (Info, error) {
	return util.RunAndSearch(
		runner,
		util.Command{Program: "system_profiler", Args: []string{"SPSoftwareDataType"}},
		macOSVersionRe,
		func(_ string, caps []string) (Info, error) {
			return Info{Name: "macOS", Version: caps[1]}, nil
		},
	)
}
