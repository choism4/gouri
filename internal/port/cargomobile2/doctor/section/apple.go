// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/doctor/section/apple.rs.
// M3 plugs in Xcode version, developer dir, plugin status, and signing teams.
// Note: upstream xcode-rust-plugin check is Rust-only and should be retired in M3.

package section

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// AppleStatus holds Xcode / tool check results supplied by M3 (or runner queries).
type AppleStatus struct {
	XcodeMajor   uint32
	XcodeMinor   uint32
	XcodeErr     error
	DeveloperDir string
	DevDirErr    error
	Teams        []string
	TeamsErr     error
}

// CheckApple mirrors doctor::section::apple::check using runner for ios-deploy
// and xcodegen version checks (never executing host tools directly).
func CheckApple(runner util.Runner, status AppleStatus) *Section {
	sec := NewSection("Apple developer tools")
	if status.XcodeErr != nil {
		sec.WithFailure(fmt.Sprintf("Failed to check Xcode version: %v", status.XcodeErr))
	} else {
		sec.WithVictory(fmt.Sprintf("Xcode v%d.%d", status.XcodeMajor, status.XcodeMinor))
	}
	if status.DevDirErr != nil {
		sec.WithFailure(fmt.Sprintf("Failed to get active Xcode developer dir: %v", status.DevDirErr))
	} else {
		sec.WithVictory(fmt.Sprintf("Active developer dir: %q", status.DeveloperDir))
	}
	if runner != nil {
		if out, err := util.RunCommand(runner, util.Command{Program: "ios-deploy", Args: []string{"--version"}}); err != nil {
			sec.WithFailure(fmt.Sprintf("Failed to check ios-deploy version: %v", err))
		} else {
			sec.WithVictory(fmt.Sprintf("ios-deploy v%s", strings.TrimSpace(string(out.Stdout))))
		}
		if out, err := util.RunCommand(runner, util.Command{Program: "xcodegen", Args: []string{"--version"}}); err != nil {
			sec.WithFailure(fmt.Sprintf("Failed to check xcodegen version: %v", err))
		} else {
			sec.WithVictory(strings.ReplaceAll(strings.TrimSpace(string(out.Stdout)), "Version: ", "XcodeGen v"))
		}
	}
	if status.TeamsErr != nil {
		sec.WithFailure(fmt.Sprintf("Failed to find development teams: %v", status.TeamsErr))
	} else {
		for _, t := range status.Teams {
			sec.WithVictory(fmt.Sprintf("Development team: %s", t))
		}
	}
	return sec
}
