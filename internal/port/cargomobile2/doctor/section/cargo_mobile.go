// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/section/cargo_mobile.rs.
//
// Explicitly retired (Rust-only; Go toolchain checks belong in M2/M3):
//   - check_rust (rustc version >= 1.49.0 check for iOS linking bug)

package section

import (
	"fmt"
	"os"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// CheckCargoMobile mirrors doctor::section::cargo_mobile::check without the
// retired rustc version check.
func CheckCargoMobile(installDir, home, goos string, osInfo func() (string, string, error)) *Section {
	sec := NewSection(fmt.Sprintf("cargo-mobile %s", util.VersionShort))
	if installDir == "" {
		sec.WithFailure(util.ErrNoHomeDir.Error())
	} else {
		msg, err := util.InstalledCommitMsgIn(installDir)
		if err != nil {
			sec.WithFailure(err.Error())
		} else if msg != nil {
			sec.WithVictory(util.FormatCommitMsg(*msg))
		} else {
			sec.WithVictory("Installed commit message isn't present")
		}
		if _, err := os.Stat(installDir); err == nil {
			sec.WithVictory(fmt.Sprintf("Installed at %q", util.ContractHomeForOS(installDir, home, goos)))
		} else {
			sec.WithFailure(fmt.Sprintf("The cargo-mobile2 installation directory is missing! Checked at %q", installDir))
		}
	}
	if osInfo != nil {
		name, version, err := osInfo()
		if err != nil {
			sec.WithFailure(fmt.Sprintf("Failed to get OS info: %v", err))
		} else {
			sec.WithVictory(fmt.Sprintf("%s v%s", name, version))
		}
	}
	return sec
}
