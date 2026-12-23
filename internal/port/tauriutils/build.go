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
	"unicode/utf8"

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
// Safety departures from upstream:
//   - Refuses manifests containing lone, doubled-on-one-line, or out-of-place markers
//     before calling insertIntoXML (the pure insertIntoXML helper keeps upstream parity).
//   - Rejects invalid UTF-8 (matching Rust std::fs::read_to_string).
//   - Writes via writeFileAtomic (temp file + preserve permissions + rename).
func UpdateAndroidManifest(lookupEnv func(string) (string, bool), blockIdentifier, parent, insert string) error {
	projectPath, ok := lookupEnv("TAURI_ANDROID_PROJECT_PATH")
	if !ok {
		return nil
	}
	sep := string(os.PathSeparator)
	manifestPath := strings.TrimSuffix(projectPath, sep) + sep + filepath.FromSlash("app/src/main/AndroidManifest.xml")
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
	if !utf8.Valid(raw) {
		return fmt.Errorf("failed to read AndroidManifest.xml as UTF-8: invalid UTF-8 sequence")
	}
	manifest := string(raw)
	if err := validateManifestMarkers(manifest, blockIdentifier, parent); err != nil {
		return err
	}
	rewritten := insertIntoXML(manifest, blockIdentifier, parent, insert)
	if rewritten != manifest {
		if err := writeFileAtomic(manifestPath, []byte(rewritten)); err != nil {
			return err
		}
	}
	return nil
}

// validateManifestMarkers refuses ambiguous or corrupted auto-generated marker
// blocks that would cause upstream insertIntoXML to delete user-authored XML.
func validateManifestMarkers(xml, blockIdentifier, parentTag string) error {
	blockComment := xmlBlockComment(blockIdentifier)
	openPrefix := "<" + parentTag
	closeTag := "</" + parentTag + ">"
	parentDepth := 0
	inBlock := false
	blockStartLine := 0
	blockDepth := 0

	for i, line := range strings.Split(xml, "\n") {
		lineNo := i + 1
		count := strings.Count(line, blockComment)
		if count > 1 {
			return fmt.Errorf("invalid AndroidManifest.xml: line %d contains %d %q markers on the same line", lineNo, count, blockIdentifier)
		}

		if count == 1 {
			if !inBlock {
				if parentDepth <= 0 {
					return fmt.Errorf("invalid AndroidManifest.xml: %q marker on line %d is outside <%s>", blockIdentifier, lineNo, parentTag)
				}
				inBlock = true
				blockStartLine = lineNo
				blockDepth = parentDepth
			} else {
				if parentDepth != blockDepth {
					return fmt.Errorf("invalid AndroidManifest.xml: %q block starting on line %d crosses <%s> boundary at line %d", blockIdentifier, blockStartLine, parentTag, lineNo)
				}
				inBlock = false
			}
			continue
		}

		if isOpeningTagLine(line, openPrefix) {
			if inBlock {
				return fmt.Errorf("invalid AndroidManifest.xml: %q block starting on line %d crosses <%s> boundary at line %d", blockIdentifier, blockStartLine, parentTag, lineNo)
			}
			if !strings.Contains(line, "/>") && !strings.Contains(line, closeTag) {
				parentDepth++
			}
		} else if !isCommentOnlyLine(line) && strings.Contains(line, closeTag) {
			if inBlock {
				return fmt.Errorf("invalid AndroidManifest.xml: %q block starting on line %d crosses </%s> boundary at line %d", blockIdentifier, blockStartLine, parentTag, lineNo)
			}
			if parentDepth > 0 {
				parentDepth--
			}
		}
	}

	if inBlock {
		return fmt.Errorf("invalid AndroidManifest.xml: unclosed %q marker starting on line %d", blockIdentifier, blockStartLine)
	}
	return nil
}

func isCommentOnlyLine(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->")
}

func isOpeningTagLine(line, openPrefix string) bool {
	if isCommentOnlyLine(line) {
		return false
	}
	idx := strings.Index(line, openPrefix)
	if idx < 0 {
		return false
	}
	after := idx + len(openPrefix)
	if after >= len(line) {
		// Multi-line opening tag such as "<activity\n  android:name=\"...\">".
		return true
	}
	ch := line[after]
	return ch == '>' || ch == ' ' || ch == '\t' || ch == '\r' || ch == '/'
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
