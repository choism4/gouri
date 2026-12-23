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
//   - Refuses an empty TAURI_ANDROID_PROJECT_PATH instead of building a relative path.
//   - Refuses manifests containing lone/unclosed, doubled-on-one-line, or boundary-crossing
//     markers before calling insertIntoXML (the pure insertIntoXML helper keeps upstream parity).
//   - Rejects invalid UTF-8 (matching Rust std::fs::read_to_string).
//   - Resolves symlinks and writes via writeFileAtomic (temp file beside target +
//     preserve permissions + read-only refusal + rename).
func UpdateAndroidManifest(lookupEnv func(string) (string, bool), blockIdentifier, parent, insert string) error {
	projectPath, ok := lookupEnv("TAURI_ANDROID_PROJECT_PATH")
	if !ok {
		return nil
	}
	if projectPath == "" {
		return fmt.Errorf("TAURI_ANDROID_PROJECT_PATH is empty")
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
	recognized, err := validateManifestMarkers(manifest, blockIdentifier, parent)
	if err != nil {
		return err
	}
	rewritten := insertIntoXMLRecognized(manifest, blockIdentifier, parent, insert, recognized)
	if rewritten != manifest {
		if err := writeFileAtomic(manifestPath, []byte(rewritten)); err != nil {
			return err
		}
	}
	return nil
}

// validateManifestMarkers scans XML tokens in position order (ignoring tags inside
// comments, CDATA, processing instructions, and quoted attribute values) and returns
// the byte offsets of recognized standalone block-comment markers.
// It refuses:
//   - any raw marker text appearing outside a standalone comment marker (such as in
//     CDATA, processing instructions, attribute values, or comments with extra text),
//   - lone/unclosed markers,
//   - multiple markers on the same line, and
//   - markers crossing <parentTag> boundaries.
//
// Balanced paired blocks outside <parentTag> are allowed because upstream
// insertIntoXML itself emits one before a line like "<activity b></activity><activity a>".
func validateManifestMarkers(xml, blockIdentifier, parentTag string) ([]int, error) {
	blockComment := xmlBlockComment(blockIdentifier)
	openPrefix := "<" + parentTag
	closePrefix := "</" + parentTag

	inBlock := false
	blockStartLine := 0
	lineNo := 1
	markersOnLine := 0
	var recognized []int

	advance := func(s string) {
		if n := strings.Count(s, "\n"); n > 0 {
			lineNo += n
			markersOnLine = 0
		}
	}

	handleMarker := func(pos int) error {
		markersOnLine++
		if markersOnLine > 1 {
			return fmt.Errorf("invalid AndroidManifest.xml: line %d contains %d %q markers on the same line", lineNo, markersOnLine, blockIdentifier)
		}
		recognized = append(recognized, pos)
		if !inBlock {
			inBlock = true
			blockStartLine = lineNo
			return nil
		}
		inBlock = false
		return nil
	}

	for i := 0; i < len(xml); {
		ch := xml[i]
		if ch == '\n' {
			lineNo++
			markersOnLine = 0
			i++
			continue
		}
		if ch != '<' {
			i++
			continue
		}

		// XML comments. Only an exact standalone block comment counts as a marker;
		// raw marker text inside a comment with surrounding text is rejected below.
		if strings.HasPrefix(xml[i:], "<!--") {
			endRel := strings.Index(xml[i+4:], "-->")
			if endRel < 0 {
				break
			}
			end := i + 4 + endRel + 3
			comment := xml[i:end]
			if comment == blockComment {
				if err := handleMarker(i); err != nil {
					return nil, err
				}
			} else {
				advance(comment)
			}
			i = end
			continue
		}

		// CDATA sections and processing instructions.
		if strings.HasPrefix(xml[i:], "<![CDATA[") {
			endRel := strings.Index(xml[i+9:], "]]>")
			if endRel < 0 {
				break
			}
			end := i + 9 + endRel + 3
			advance(xml[i:end])
			i = end
			continue
		}
		if strings.HasPrefix(xml[i:], "<?") {
			endRel := strings.Index(xml[i+2:], "?>")
			if endRel < 0 {
				break
			}
			end := i + 2 + endRel + 2
			advance(xml[i:end])
			i = end
			continue
		}

		// Closing </parentTag ...>
		if strings.HasPrefix(xml[i:], closePrefix) && isTagNameBoundary(xml, i+len(closePrefix), false) {
			if inBlock {
				return nil, fmt.Errorf("invalid AndroidManifest.xml: %q block starting on line %d crosses </%s> boundary at line %d", blockIdentifier, blockStartLine, parentTag, lineNo)
			}
			end, ok := scanTagEnd(xml, i+len(closePrefix))
			if !ok {
				break
			}
			advance(xml[i:end])
			i = end
			continue
		}

		// Opening <parentTag ...> or self-closing <parentTag .../>
		if strings.HasPrefix(xml[i:], openPrefix) && isTagNameBoundary(xml, i+len(openPrefix), true) {
			if inBlock {
				return nil, fmt.Errorf("invalid AndroidManifest.xml: %q block starting on line %d crosses <%s> boundary at line %d", blockIdentifier, blockStartLine, parentTag, lineNo)
			}
			end, ok := scanTagEnd(xml, i+len(openPrefix))
			if !ok {
				break
			}
			advance(xml[i:end])
			i = end
			continue
		}

		// Any other tag: skip past its matching unquoted '>' so attributes containing
		// ">" or "<activity" or "<!--" never disturb marker boundary tracking.
		end, ok := scanTagEnd(xml, i+1)
		if !ok {
			i++
			continue
		}
		advance(xml[i:end])
		i = end
	}

	// Refuse any raw marker occurrence that the scanner did not recognize as a
	// standalone comment marker (CDATA, PI, attribute value, comment with extra
	// text, or unclosed comment).
	recSet := make(map[int]struct{}, len(recognized))
	for _, pos := range recognized {
		recSet[pos] = struct{}{}
	}
	for search := 0; search < len(xml); {
		rel := strings.Index(xml[search:], blockComment)
		if rel < 0 {
			break
		}
		pos := search + rel
		if _, ok := recSet[pos]; !ok {
			line := strings.Count(xml[:pos], "\n") + 1
			return nil, fmt.Errorf("invalid AndroidManifest.xml: unrecognized %q marker on line %d outside standalone comment", blockIdentifier, line)
		}
		search = pos + len(blockComment)
	}

	if inBlock {
		return nil, fmt.Errorf("invalid AndroidManifest.xml: unclosed %q marker starting on line %d", blockIdentifier, blockStartLine)
	}
	return recognized, nil
}

func isTagNameBoundary(xml string, pos int, allowSlash bool) bool {
	if pos >= len(xml) {
		return false
	}
	ch := xml[pos]
	if ch == '>' || ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
		return true
	}
	return allowSlash && ch == '/'
}

// scanTagEnd advances from pos (after a tag name) to the index immediately past
// the matching unquoted '>'. It ignores '>' inside single- or double-quoted
// attribute values.
func scanTagEnd(xml string, pos int) (end int, ok bool) {
	var quote byte
	for i := pos; i < len(xml); i++ {
		c := xml[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '>' {
			return i + 1, true
		}
	}
	return len(xml), false
}

func xmlBlockComment(id string) string {
	return fmt.Sprintf("<!-- %s. AUTO-GENERATED. DO NOT REMOVE. -->", id)
}

// insertIntoXMLRecognized rewrites xml using the exact marker positions validated
// by validateManifestMarkers so the scanner and rewriter can never disagree.
func insertIntoXMLRecognized(xml, blockIdentifier, parentTag, contents string, recognized []int) string {
	blockComment := xmlBlockComment(blockIdentifier)
	var rewritten []string
	foundBlock := false
	parentClosingTag := "</" + parentTag + ">"

	recIdx := 0
	offset := 0
	for _, line := range strings.Split(xml, "\n") {
		lineEnd := offset + len(line)
		hasRecognized := false
		for recIdx < len(recognized) && recognized[recIdx] < lineEnd {
			if recognized[recIdx] >= offset {
				hasRecognized = true
			}
			recIdx++
		}
		offset = lineEnd + 1

		if hasRecognized {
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
