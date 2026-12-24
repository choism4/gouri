// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/apple/mod.rs.
//
// Explicitly retired (Rust-only):
//   - RustVersionCheck (invokes `rustc --version` to warn about Rust 1.45.2–1.49.0
//     iOS linking breakage). Go has no rustc/rustup version gate; a Go project
//     checks its Go toolchain and Xcode version instead.

// Package apple contains the ported Apple platform modules from cargo-mobile2 0.22.5.
package apple

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/cargomobile2/apple/deps"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple/device"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// Name mirrors cargo_mobile2::apple::NAME.
const Name = "apple"

// AuthCredentials mirrors cargo_mobile2::apple::AuthCredentials.
type AuthCredentials struct {
	KeyPath     string
	KeyID       string
	KeyIssuerID string
}

// RustVersionCheck mirrors cargo_mobile2::apple::rust_version_check.
// Explicitly retired because it only checks Rust 1.45.2–1.49.0 iOS linking breakage.
func RustVersionCheck(_ util.TextWrapper) error {
	return &deps.RetiredError{
		Step:   "rust_version_check",
		Reason: "checks Rust 1.45.2-1.49.0 iOS linking bug via rustc --version; a Go project checks its Go toolchain and Xcode version instead",
	}
}

// DeviceCtlAvailableForMajor mirrors device_ctl_available for a parsed macOS major version.
func DeviceCtlAvailableForMajor(major uint64) bool {
	return major >= 14
}

// DeviceCtlAvailable mirrors cargo_mobile2::apple::device_ctl_available for a semantic version string.
// Matches `os_info::Version::Semantic(major, _, _) if *major >= 14` (requires all 3 numeric components).
func DeviceCtlAvailable(osVersion string) bool {
	parts := strings.Split(osVersion, ".")
	if len(parts) != 3 {
		return false
	}
	major, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return false
	}
	if _, err := strconv.ParseUint(parts[1], 10, 64); err != nil {
		return false
	}
	if _, err := strconv.ParseUint(parts[2], 10, 64); err != nil {
		return false
	}
	return DeviceCtlAvailableForMajor(major)
}

// TargetInfo converts a Target to device.TargetInfo.
func (t Target) TargetInfo() device.TargetInfo {
	return device.TargetInfo{
		Key:    t.Key,
		Triple: t.Triple,
		Arch:   t.Arch,
		SDK:    t.SDK,
	}
}

// TargetFromInfo resolves a Target from device.TargetInfo (falling back to MacOS if SDK=="macos").
func TargetFromInfo(info device.TargetInfo) Target {
	if info.SDK == "macos" {
		return MacOS()
	}
	if t, ok := ForName(info.Key); ok {
		return t
	}
	if t, ok := ForArch(info.Arch); ok {
		return t
	}
	return Target{
		Key:    info.Key,
		Triple: info.Triple,
		Arch:   info.Arch,
		SDK:    info.SDK,
	}
}

// LookupTargetInfo implements the lookup callback required by package device.
func LookupTargetInfo(arch string) (device.TargetInfo, bool) {
	t, ok := ForArch(arch)
	if !ok {
		return device.TargetInfo{}, false
	}
	return t.TargetInfo(), true
}

// NewTargetOps returns a device.TargetOps backed by package apple's
// Target build/archive/export implementation for the given host GOARCH.
func NewTargetOps(goarch string) device.TargetOps {
	return targetOpsAdapter{target: DefaultTarget(), goarch: goarch}
}

// targetOpsAdapter adapts package apple's Target build/archive/export to device.TargetOps.
// Binds the entire Build/Archive/Export operation to the selected target.
type targetOpsAdapter struct {
	target Target
	goarch string
}

func (a targetOpsAdapter) Build(runner util.Runner, dev *device.Device, cfg *configAlias, env *envAlias, noiseLevel noiseAlias, profile profileAlias, allowProvisioningUpdates bool) error {
	bc := NewBuildConfig()
	if allowProvisioningUpdates {
		bc = bc.AllowProvisioningUpdates()
	}
	target := a.target
	if dev != nil {
		target = TargetFromInfo(dev.Target())
	}
	return target.Build(runner, dev, cfg, env, noiseLevel, profile, bc, a.goarch)
}

func (a targetOpsAdapter) Archive(runner util.Runner, cfg *configAlias, env *envAlias, noiseLevel noiseAlias, profile profileAlias, newVersion *string, allowProvisioningUpdates bool) error {
	ac := NewArchiveConfig()
	if allowProvisioningUpdates {
		ac = ac.AllowProvisioningUpdates()
	}
	return a.target.Archive(runner, cfg, env, noiseLevel, profile, newVersion, ac, a.goarch)
}

func (a targetOpsAdapter) Export(runner util.Runner, cfg *configAlias, env *envAlias, noiseLevel noiseAlias, allowProvisioningUpdates bool) error {
	ec := NewExportConfig()
	if allowProvisioningUpdates {
		ec = ec.AllowProvisioningUpdates()
	}
	return a.target.Export(runner, cfg, env, noiseLevel, ec)
}

// formatCmd formats a util.Command consistently for error strings.
func formatCmd(cmd util.Command) string {
	return fmt.Sprintf("%s %v", cmd.Program, cmd.Args)
}
