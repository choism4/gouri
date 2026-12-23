// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-build 2.7.6, src/mobile.rs (lines 1-201).

// Package tauribuild translates the mobile build hooks from tauri-build 2.7.6
// src/mobile.rs and the Android package prefix and iOS deployment target rules
// from src/lib.rs.
package tauribuild

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// AndroidIntentAction mirrors tauri_utils::config::AndroidIntentAction.
type AndroidIntentAction int

const (
	IntentActionSend AndroidIntentAction = iota
	IntentActionSendMultiple
	IntentActionView
)

// FileAssociation mirrors the subset of tauri_utils::config::FileAssociation
// used by Android manifest generation.
type FileAssociation struct {
	Ext                        []string
	MimeType                   *string
	AndroidIntentActionFilters *[]AndroidIntentAction
}

// UpdateAndroidManifestFileAssociations translates
// tauri_build::mobile::update_android_manifest_file_associations.
func UpdateAndroidManifestFileAssociations(lookupEnv func(string) (string, bool), associations []FileAssociation) error {
	if len(associations) == 0 {
		return nil
	}
	intentFilters := generateFileAssociationIntentFilters(associations)
	return tauriutils.UpdateAndroidManifest(lookupEnv, "tauri-file-associations", "activity", intentFilters)
}

type mimeActionKey struct {
	mimeType   string
	hasActions bool
	actionsKey string
}

type mimeActionEntry struct {
	mimeType string
	actions  []AndroidIntentAction
	hasActs  bool
}

func actionListKey(actions []AndroidIntentAction) string {
	var b strings.Builder
	for i, a := range actions {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(int(a)))
	}
	return b.String()
}

func generateFileAssociationIntentFilters(associations []FileAssociation) string {
	var filters strings.Builder

	for _, association := range associations {
		seen := make(map[mimeActionKey]bool)
		var mimeTypes []mimeActionEntry

		addMime := func(mime string) {
			var acts []AndroidIntentAction
			hasActs := association.AndroidIntentActionFilters != nil
			if hasActs {
				acts = *association.AndroidIntentActionFilters
			}
			key := mimeActionKey{mimeType: mime, hasActions: hasActs, actionsKey: actionListKey(acts)}
			if !seen[key] {
				seen[key] = true
				mimeTypes = append(mimeTypes, mimeActionEntry{mimeType: mime, actions: acts, hasActs: hasActs})
			}
		}

		if association.MimeType != nil {
			addMime(*association.MimeType)
		} else {
			for _, ext := range association.Ext {
				if mime, ok := extensionToMimeType(ext); ok {
					addMime(mime)
				}
			}
		}

		if len(mimeTypes) > 0 {
			for _, entry := range mimeTypes {
				filters.WriteString("<intent-filter>\n")
				if entry.hasActs {
					for _, action := range entry.actions {
						var actionName string
						switch action {
						case IntentActionSend:
							actionName = "SEND"
						case IntentActionSendMultiple:
							actionName = "SEND_MULTIPLE"
						case IntentActionView:
							actionName = "VIEW"
						default:
							panic(fmt.Sprintf("unknown AndroidIntentAction: %d", action))
						}
						fmt.Fprintf(&filters, "    <action android:name=\"android.intent.action.%s\" />\n", actionName)
					}
				} else {
					filters.WriteString("    <action android:name=\"android.intent.action.SEND\" />\n")
					filters.WriteString("    <action android:name=\"android.intent.action.SEND_MULTIPLE\" />\n")
					filters.WriteString("    <action android:name=\"android.intent.action.VIEW\" />\n")
				}
				filters.WriteString("    <category android:name=\"android.intent.category.DEFAULT\" />\n")
				filters.WriteString("    <category android:name=\"android.intent.category.BROWSABLE\" />\n")
				fmt.Fprintf(&filters, "    <data android:mimeType=\"%s\" />\n", entry.mimeType)

				if len(association.Ext) > 0 {
					for _, ext := range association.Ext {
						// Android pathPattern requires \\. in XML to match a literal dot.
						fmt.Fprintf(&filters, "    <data android:pathPattern=\".*\\\\.%s\" />\n", ext)
					}
				}

				filters.WriteString("</intent-filter>\n")
			}
		} else if len(association.Ext) > 0 {
			filters.WriteString("<intent-filter>\n")
			filters.WriteString("    <action android:name=\"android.intent.action.VIEW\" />\n")
			filters.WriteString("    <category android:name=\"android.intent.category.DEFAULT\" />\n")
			filters.WriteString("    <category android:name=\"android.intent.category.BROWSABLE\" />\n")
			for _, ext := range association.Ext {
				fmt.Fprintf(&filters, "    <data android:pathPattern=\".*\\\\.%s\" />\n", ext)
			}
			filters.WriteString("</intent-filter>\n")
		}
	}

	return filters.String()
}

func extensionToMimeType(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case "png":
		return "image/png", true
	case "jpg", "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "bmp":
		return "image/bmp", true
	case "webp":
		return "image/webp", true
	case "svg":
		return "image/svg+xml", true
	case "ico":
		return "image/x-icon", true
	case "tiff", "tif":
		return "image/tiff", true
	case "heic", "heif":
		return "image/heic", true
	case "mp4":
		return "video/mp4", true
	case "mov":
		return "video/quicktime", true
	case "avi":
		return "video/x-msvideo", true
	case "mkv":
		return "video/x-matroska", true
	case "mp3":
		return "audio/mpeg", true
	case "wav":
		return "audio/wav", true
	case "aac":
		return "audio/aac", true
	case "m4a":
		return "audio/mp4", true
	case "pdf":
		return "application/pdf", true
	case "txt":
		return "text/plain", true
	case "html", "htm":
		return "text/html", true
	case "json":
		return "application/json", true
	case "xml":
		return "application/xml", true
	case "rtf":
		return "application/rtf", true
	default:
		return "", false
	}
}

// rustDebugString matches Rust's str::fmt Debug ({:?}) escaping:
// escapes \0, \t, \r, \n, \\, \", keeps ASCII printable and non-combining Unicode
// printable runes (including '\”), and formats control/non-printable/combining
// runes (such as U+00A0 NBSP and U+0301 combining acute accent) as \u{hex}.
func rustDebugString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case 0:
			b.WriteString(`\0`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\'':
			b.WriteByte('\'')
		default:
			if r >= 0x20 && r <= 0x7e {
				b.WriteRune(r)
			} else if unicode.IsPrint(r) && !unicode.In(r, unicode.Mn, unicode.Me) {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, `\u{%x}`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// osJoinPath joins base and elem using the host OS separator without lexically
// cleaning "." or ".." segments (matching Rust PathBuf::join).
func osJoinPath(base, elem string) string {
	return osJoinPathForOS(base, elem, runtime.GOOS)
}

func osJoinPathForOS(base, elem, goos string) string {
	if base == "" {
		return elem
	}
	if goos == "windows" {
		// Bare drive letter (e.g. "C:") joins directly to "C:x", matching Rust PathBuf::join.
		if len(base) == 2 && base[1] == ':' && ((base[0] >= 'a' && base[0] <= 'z') || (base[0] >= 'A' && base[0] <= 'Z')) {
			return base + elem
		}
		if strings.HasSuffix(base, `\`) || strings.HasSuffix(base, "/") {
			return base + elem
		}
		return base + `\` + elem
	}
	if strings.HasSuffix(base, "/") {
		return base + elem
	}
	return base + "/" + elem
}

// GenerateGradleFiles translates tauri_build::mobile::generate_gradle_files
// (tauri-build 2.7.6 src/mobile.rs:147-201).
// environ supplies "KEY=VALUE" entries (matching std::env::vars_os()) so callers
// control DEP_*_ANDROID_LIBRARY_PATH values without mutating process globals.
// Note: upstream computes name_len in bytes then takes that many chars, which
// matches ASCII plugin keys and can differ on non-ASCII DEP_* keys.
func GenerateGradleFiles(projectDir string, environ []string) ([]string, error) {
	gradleSettingsPath := osJoinPath(projectDir, "tauri.settings.gradle")
	appBuildGradlePath := osJoinPath(osJoinPath(projectDir, "app"), "tauri.build.gradle.kts")

	var gradleSettings strings.Builder
	gradleSettings.WriteString("// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n")

	var appBuildGradle strings.Builder
	appBuildGradle.WriteString("// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n")
	appBuildGradle.WriteString("val implementation = configurations.getByName(\"implementation\")\n")
	appBuildGradle.WriteString("dependencies {\n")
	appBuildGradle.WriteString("  implementation(\"androidx.lifecycle:lifecycle-process:2.10.0\")")

	const prefix = "DEP_"
	const suffix = "_ANDROID_LIBRARY_PATH"
	for _, kv := range environ {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix) && len(key) >= len(prefix)+len(suffix) {
			middle := key[len(prefix) : len(key)-len(suffix)]
			pluginName := strings.ReplaceAll(strings.ToLower(middle), "_", "-")
			if pluginName == "tauri" {
				pluginName = "tauri-android"
			}
			fmt.Fprintf(&gradleSettings, "include ':%s'\n", pluginName)
			fmt.Fprintf(&gradleSettings, "project(':%s').projectDir = new File(%s)\n", pluginName, rustDebugString(tauriutils.DisplayPath(val)))
			fmt.Fprintf(&appBuildGradle, "\n  implementation(project(\":%s\"))", pluginName)
		}
	}

	appBuildGradle.WriteString("\n}")

	if err := tauriutils.WriteIfChanged(gradleSettingsPath, []byte(gradleSettings.String())); err != nil {
		return nil, fmt.Errorf("failed to write tauri.settings.gradle: %w", err)
	}
	if err := tauriutils.WriteIfChanged(appBuildGradlePath, []byte(appBuildGradle.String())); err != nil {
		return nil, fmt.Errorf("failed to write tauri.build.gradle.kts: %w", err)
	}

	return []string{
		"cargo:rerun-if-changed=" + gradleSettingsPath,
		"cargo:rerun-if-changed=" + appBuildGradlePath,
	}, nil
}
