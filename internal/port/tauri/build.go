// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri 2.12.7, build.rs (lines 279-335; Android codegen, proguard,
// and library path emission). Lines 1-278 and 336-500 (features, Windows test manifest,
// iOS linking, global API script path, and ACL permission generation) are outside slice K2.

// Package tauri embeds the verbatim tauri 2.12.7 mobile/android library tree
// (including dotfiles), mobile/android-codegen, and mobile/proguard-tauri.pro,
// and translates the Android codegen section of build.rs.
package tauri

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// AndroidFiles holds tauri 2.12.7 mobile/android verbatim, including .gitignore.
//
//go:embed all:mobile/android
var AndroidFiles embed.FS

// CodegenFiles holds tauri 2.12.7 mobile/android-codegen verbatim (TauriActivity.kt).
//
//go:embed all:mobile/android-codegen
var CodegenFiles embed.FS

// ProguardTemplate holds tauri 2.12.7 mobile/proguard-tauri.pro verbatim.
//
//go:embed mobile/proguard-tauri.pro
var ProguardTemplate string

// LookupEnv matches std::env::var lookup semantics: ok is false when unset.
type LookupEnv func(key string) (string, bool)

// Result records cargo-compatible directives and which output files changed.
type Result struct {
	Directives []string
	Written    []string
	Unchanged  []string
}

func envVar(getenv LookupEnv, name string) (string, error) {
	v, ok := getenv(name)
	if !ok {
		return "", fmt.Errorf("`%s` is not set, which is needed to generate the kotlin files for android.", name)
	}
	return v, nil
}

func canonicalizeOutDir(rawOutDir string) (string, error) {
	// Call EvalSymlinks BEFORE Abs so "link/../out" resolves the symlink and "missing/../out" fails.
	if rawOutDir == "" {
		return "", fmt.Errorf("Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path %s", rawOutDir)
	}
	canon, err := filepath.EvalSymlinks(rawOutDir)
	if err != nil {
		return "", fmt.Errorf("Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path %s", rawOutDir)
	}
	abs, err := filepath.Abs(canon)
	if err != nil {
		return "", fmt.Errorf("Failed to canonicalize `WRY_ANDROID_KOTLIN_FILES_OUT_DIR` path %s", rawOutDir)
	}
	return abs, nil
}

// writeIfChanged translates tauri_utils::write_if_changed (tauri-utils 2.10.4 src/lib.rs:397-407):
// compare raw bytes and skip writing only when the existing file matches identically.
func writeIfChanged(path string, content []byte) (written bool, err error) {
	if existing, readErr := os.ReadFile(path); readErr == nil && bytes.Equal(existing, content) {
		return false, nil
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func renderCodegenFromFS(src fs.FS, srcDir, outDir, pkg, library string, res *Result) error {
	entries, err := fs.ReadDir(src, srcDir)
	if err != nil {
		return fmt.Errorf("failed to read Android codegen directory: %w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		srcPath := name
		if srcDir != "." {
			srcPath = srcDir + "/" + name
		}
		raw, err := fs.ReadFile(src, srcPath)
		if err != nil {
			return fmt.Errorf("failed to read kotlin file as string: %w", err)
		}
		if !utf8.Valid(raw) {
			return fmt.Errorf("failed to read kotlin file as string: invalid UTF-8 in %s", name)
		}

		// Unlike wry, tauri replaces only {{package}} then {{library}},
		// and does not prepend an auto-generated header comment.
		content := string(raw)
		content = strings.ReplaceAll(content, "{{package}}", pkg)
		content = strings.ReplaceAll(content, "{{library}}", library)

		outPath := filepath.Join(outDir, name)
		written, err := writeIfChanged(outPath, []byte(content))
		if err != nil {
			return fmt.Errorf("Failed to write kotlin file: %w", err)
		}
		if written {
			res.Written = append(res.Written, outPath)
		} else {
			res.Unchanged = append(res.Unchanged, outPath)
		}
		res.Directives = append(res.Directives, "cargo:rerun-if-changed="+outPath)
	}
	return nil
}

// RenderAndroidCodegen renders the embedded tauri 2.12.7 mobile/android-codegen
// files into outDir without requiring CARGO_MANIFEST_DIR.
func RenderAndroidCodegen(outDir, pkg, library string) (Result, error) {
	var res Result
	canonOutDir, err := canonicalizeOutDir(outDir)
	if err != nil {
		return res, err
	}
	err = renderCodegenFromFS(CodegenFiles, "mobile/android-codegen", canonOutDir, pkg, library, &res)
	return res, err
}

// RenderProguard renders the embedded mobile/proguard-tauri.pro into
// <projectDir>/app/proguard-tauri.pro. Unlike codegen, upstream writes it
// unconditionally with fs::write and expects <projectDir>/app to exist.
func RenderProguard(projectDir, packageUnescaped string) (string, error) {
	return renderProguardWithTemplate(ProguardTemplate, projectDir, packageUnescaped)
}

func renderProguardWithTemplate(tmpl, projectDir, packageUnescaped string) (string, error) {
	tauriProguard := strings.ReplaceAll(tmpl, "$PACKAGE", packageUnescaped)
	// Resolve symlinks in projectDir before joining so "link/../sibling" follows
	// the symlink on Windows too (Win32 CreateFileW otherwise collapses ".." lexically).
	canonDir, err := filepath.EvalSymlinks(projectDir)
	if err != nil {
		return "", fmt.Errorf("failed to write proguard-tauri.pro: %w", err)
	}
	outPath := filepath.Join(canonDir, "app", "proguard-tauri.pro")
	if err := os.WriteFile(outPath, []byte(tauriProguard), 0o644); err != nil {
		return "", fmt.Errorf("failed to write proguard-tauri.pro: %w", err)
	}
	return outPath, nil
}

// Main translates the Android section of tauri 2.12.7 build.rs (line 259 and lines 279-335),
// reading codegen sources from CARGO_MANIFEST_DIR and using the embedded proguard-tauri.pro
// template (matching upstream include_str!("./mobile/proguard-tauri.pro")).
func Main(getenv LookupEnv) (Result, error) {
	var res Result
	targetOS, ok := getenv("CARGO_CFG_TARGET_OS")
	if !ok {
		return res, fmt.Errorf("CARGO_CFG_TARGET_OS is not set")
	}
	if targetOS != "android" {
		return res, nil
	}

	if rawOutDir, ok := getenv("WRY_ANDROID_KOTLIN_FILES_OUT_DIR"); ok {
		pkg, err := envVar(getenv, "WRY_ANDROID_PACKAGE")
		if err != nil {
			return res, err
		}
		library, err := envVar(getenv, "WRY_ANDROID_LIBRARY")
		if err != nil {
			return res, err
		}
		canonOutDir, err := canonicalizeOutDir(rawOutDir)
		if err != nil {
			return res, err
		}
		manifestDir, err := envVar(getenv, "CARGO_MANIFEST_DIR")
		if err != nil {
			return res, err
		}
		kotlinFilesPath := filepath.Join(manifestDir, "mobile/android-codegen")
		res.Directives = append(res.Directives, "cargo:rerun-if-changed="+kotlinFilesPath)
		if err := renderCodegenFromFS(os.DirFS(kotlinFilesPath), ".", canonOutDir, pkg, library, &res); err != nil {
			return res, err
		}
	}

	if projectDir, ok := getenv("TAURI_ANDROID_PROJECT_PATH"); ok {
		packageUnescaped, hasUnescaped := getenv("TAURI_ANDROID_PACKAGE_UNESCAPED")
		if !hasUnescaped {
			pkg, err := envVar(getenv, "WRY_ANDROID_PACKAGE")
			if err != nil {
				return res, err
			}
			packageUnescaped = strings.ReplaceAll(pkg, "`", "")
		}
		outPath, err := RenderProguard(projectDir, packageUnescaped)
		if err != nil {
			return res, err
		}
		res.Written = append(res.Written, outPath)
	}

	manifestDir, ok := getenv("CARGO_MANIFEST_DIR")
	if !ok {
		return res, fmt.Errorf("CARGO_MANIFEST_DIR is not set")
	}
	libPath := filepath.Join(manifestDir, "mobile/android")
	res.Directives = append(res.Directives, "cargo:android_library_path="+libPath)
	return res, nil
}
