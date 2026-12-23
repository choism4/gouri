// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri 2.12.7, build.rs (lines 337-345; iOS Swift library linking).
// Split into ios_build.go to avoid conflicting with slice K2's Android build.go (PR #158)
// and to avoid Go's implicit *_ios.go build constraint.

// Package tauri embeds the verbatim tauri 2.12.7 mobile/ios-api Swift package
// (including dotfiles) and translates the iOS linking hook in build.rs.
package tauri

import (
	"embed"
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/swiftrs"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// IOSAPIFiles holds tauri 2.12.7 mobile/ios-api verbatim, including .gitignore,
// Package.swift, README.md, Sources/Tauri/*.swift, and Tests/TauriTests/TauriTests.swift.
//
//go:embed all:mobile/ios-api
var IOSAPIFiles embed.FS

// LinkIOS translates tauri 2.12.7 build.rs lines 337-345.
// hostOS selects the #[cfg(target_os = "macos")] guard (defaults to runtime.GOOS).
func LinkIOS(hostOS string, deps swiftrs.Deps) ([]string, error) {
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	if hostOS != "darwin" && hostOS != "macos" {
		return nil, nil
	}
	if deps.Env == nil {
		deps.Env = swiftrs.OSEnv{}
	}
	targetOS, ok := deps.Env.Lookup("CARGO_CFG_TARGET_OS")
	if !ok {
		return nil, fmt.Errorf("CARGO_CFG_TARGET_OS is not set")
	}
	if targetOS != "ios" {
		return nil, nil
	}
	manifestDir, ok := deps.Env.Lookup("CARGO_MANIFEST_DIR")
	if !ok {
		return nil, fmt.Errorf("CARGO_MANIFEST_DIR is not set")
	}
	libPath := filepath.Join(manifestDir, "mobile/ios-api")
	lines, err := tauriutils.LinkAppleLibrary("Tauri", libPath, hostOS, deps)
	if err != nil {
		return lines, err
	}
	lines = append(lines, "cargo:ios_library_path="+libPath)
	return lines, nil
}
