// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-utils 2.10.4, src/build.rs (lines 9-169).

// Package tauriutils translates the Apple library linking and Android manifest
// helpers from tauri-utils 2.10.4 src/build.rs and src/lib.rs.
package tauriutils

import (
	"fmt"
	"os"
	"path/filepath"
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

// UpdateAndroidManifest translates tauri_utils::build::update_android_manifest
// (tauri-utils 2.10.4 src/build.rs:110-137). It uses lookupEnv to read
// TAURI_ANDROID_PROJECT_PATH instead of mutating or reading process globals directly.
func UpdateAndroidManifest(lookupEnv func(string) (string, bool), blockIdentifier, parent, insert string) error {
	projectPath, ok := lookupEnv("TAURI_ANDROID_PROJECT_PATH")
	if !ok {
		return nil
	}
	manifestPath := swiftrs.JoinPath(projectPath, filepath.FromSlash("app/src/main/AndroidManifest.xml"))
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	manifest := string(raw)
	rewritten := insertIntoXML(manifest, blockIdentifier, parent, insert)
	if rewritten != manifest {
		if err := os.WriteFile(manifestPath, []byte(rewritten), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func xmlBlockComment(id string) string {
	return fmt.Sprintf("<!-- %s. AUTO-GENERATED. DO NOT REMOVE. -->", id)
}

// insertIntoXML matches tauri-utils 2.10.4 src/build.rs:139-169 line by line,
// including splitting on '\n' (leaving '\r' in CRLF lines) and dropping trailing
// lines if a closing block comment is missing.
func insertIntoXML(xml, blockIdentifier, parentTag, contents string) string {
	blockComment := xmlBlockComment(blockIdentifier)
	var rewritten []string
	foundBlock := false
	parentClosingTag := "</" + parentTag + ">"

	for _, line := range strings.Split(xml, "\n") {
		if strings.Contains(line, blockComment) {
			foundBlock = !foundBlock
			continue
		}
		if foundBlock {
			continue
		}
		if idx := strings.Index(line, parentClosingTag); idx >= 0 {
			indentation := strings.Repeat(" ", idx+4)
			rewritten = append(rewritten, indentation+blockComment)
			for _, l := range strings.Split(contents, "\n") {
				rewritten = append(rewritten, indentation+l)
			}
			rewritten = append(rewritten, indentation+blockComment)
		}
		rewritten = append(rewritten, line)
	}
	return strings.Join(rewritten, "\n")
}
