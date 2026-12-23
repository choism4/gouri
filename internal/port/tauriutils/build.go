// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/build.rs (lines 9-99; Apple library linking).
// Lines 101-169 (update_android_manifest, xml_block_comment, insert_into_xml)
// are Android-only and outside slice K3.

// Package tauriutils translates the Apple library linking helpers from
// tauri-utils 2.10.4 src/build.rs.
package tauriutils

import (
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/choism4/gouri/internal/port/swiftrs"
)

// LinkAppleLibrary translates tauri_utils::build::link_apple_library.
// On non-macOS hosts it is a no-op (matching #[cfg(target_os = "macos")]).
func LinkAppleLibrary(name, source string, hostOS string, deps swiftrs.Deps) ([]string, error) {
	if hostOS == "" {
		hostOS = runtime.GOOS
	}
	if hostOS != "darwin" && hostOS != "macos" {
		return nil, nil
	}
	if deps.Env == nil || deps.Exists == nil {
		def := swiftrs.DefaultDeps()
		if deps.Env == nil {
			deps.Env = def.Env
		}
		if deps.Exists == nil {
			deps.Exists = def.Exists
		}
		if deps.Run == nil {
			deps.Run = def.Run
		}
		if deps.ReadDir == nil {
			deps.ReadDir = def.ReadDir
		}
		if deps.HostArch == "" {
			deps.HostArch = def.HostArch
		}
	}
	if deps.Exists(filepath.Join(source, "Package.swift")) {
		return linkSwiftLibrary(name, source, deps)
	}
	return linkXcodeLibrary(name, source, deps)
}

func linkSwiftLibrary(name, source string, deps swiftrs.Deps) ([]string, error) {
	sdkRoot, hadSDKRoot := deps.Env.Lookup("SDKROOT")
	if err := deps.Env.Unset("SDKROOT"); err != nil {
		return nil, err
	}
	defer func() {
		if hadSDKRoot {
			_ = deps.Env.Set("SDKROOT", sdkRoot)
		}
	}()

	macosMin := "10.13"
	if v, ok := deps.Env.Lookup("MACOSX_DEPLOYMENT_TARGET"); ok {
		macosMin = v
	}
	iosMin := "13.0"
	if v, ok := deps.Env.Lookup("IPHONEOS_DEPLOYMENT_TARGET"); ok {
		iosMin = v
	}

	return swiftrs.NewSwiftLinker(macosMin).
		WithIOS(iosMin).
		WithPackage(name, source).
		Link(deps)
}

func linkXcodeLibrary(name, source string, deps swiftrs.Deps) ([]string, error) {
	configuration := "Release"
	if v, ok := deps.Env.Lookup("DEBUG"); ok && v == "true" {
		configuration = "Debug"
	}

	target, ok := deps.Env.Lookup("TARGET")
	if !ok {
		return nil, fmt.Errorf("TARGET is not set")
	}
	var sdk, arch string
	switch target {
	case "aarch64-apple-ios":
		sdk, arch = "iphoneos", "arm64"
	case "aarch64-apple-ios-sim":
		sdk, arch = "iphonesimulator", "arm64"
	case "x86_64-apple-ios":
		sdk, arch = "iphonesimulator", "x86_64"
	default:
		return nil, nil
	}

	outDir, ok := deps.Env.Lookup("OUT_DIR")
	if !ok {
		return nil, fmt.Errorf("OUT_DIR is not set")
	}
	derivedDataPath := filepath.Join(outDir, "derivedData-"+name)

	pathEnv, _ := deps.Env.Lookup("PATH")
	res, err := deps.Run(swiftrs.CmdSpec{
		Program: "xcodebuild",
		Args: []string{
			"build",
			"-scheme", name,
			"-configuration", configuration,
			"-sdk", sdk,
			"-arch", arch,
			"-derivedDataPath", derivedDataPath,
			"BUILD_LIBRARY_FOR_DISTRIBUTION=YES",
			"OTHER_SWIFT_FLAGS=-no-verify-emitted-module-interface",
		},
		Dir: source,
		Env: []string{"PATH=" + pathEnv},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to run xcodebuild: %w", err)
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("xcodebuild exited with status %d", res.ExitCode)
	}

	libOutDir := filepath.Join(derivedDataPath, "Build", "Products", configuration+"-"+sdk)
	// Note upstream double colon on the framework search directive (tauri-utils 2.10.4 src/build.rs:90).
	return []string{
		"cargo::rustc-link-search=framework=" + libOutDir,
		"cargo:rerun-if-changed=" + source,
		"cargo:rustc-link-search=native=" + libOutDir,
		"cargo:rustc-link-lib=static=" + name,
	}, nil
}
