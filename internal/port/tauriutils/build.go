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
	"runtime"
	"strings"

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
	deps = deps.WithDefaults()
	if deps.Exists(swiftrs.JoinPath(source, "Package.swift")) {
		return linkSwiftLibrary(name, source, deps)
	}
	return linkXcodeLibrary(name, source, deps)
}

func linkSwiftLibrary(name, source string, deps swiftrs.Deps) ([]string, error) {
	// Hide SDKROOT from child processes without mutating the caller's Env or host process globals.
	deps.Env = swiftrs.WithUnsetEnv(deps.Env, "SDKROOT")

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
	derivedDataPath := swiftrs.JoinPath(outDir, "derivedData-"+name)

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
		msg := fmt.Sprintf("xcodebuild exited with status %d", res.ExitCode)
		if s := strings.TrimSpace(string(res.Stderr)); s != "" {
			msg += " (stderr: " + s + ")"
		} else if s := strings.TrimSpace(string(res.Stdout)); s != "" {
			msg += " (stdout: " + s + ")"
		}
		return nil, fmt.Errorf("%s", msg)
	}

	libOutDir := swiftrs.JoinPath(swiftrs.JoinPath(swiftrs.JoinPath(derivedDataPath, "Build"), "Products"), configuration+"-"+sdk)
	// Note upstream double colon on the framework search directive (tauri-utils 2.10.4 src/build.rs:90).
	return []string{
		"cargo::rustc-link-search=framework=" + libOutDir,
		"cargo:rerun-if-changed=" + source,
		"cargo:rustc-link-search=native=" + libOutDir,
		"cargo:rustc-link-lib=static=" + name,
	}, nil
}
