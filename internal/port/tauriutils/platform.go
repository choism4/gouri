// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-utils 2.10.4 src/platform.rs.

package tauriutils

import (
	"github.com/choism4/gouri/internal/bundletype"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AndroidAssetProtocolURIPrefix is the URI prefix of a Tauri Android asset.
const AndroidAssetProtocolURIPrefix = "asset://localhost/"

// WindowsAppIconResourceID is the resource id of the application icon embedded
// into Windows executables by tauri-build.
const WindowsAppIconResourceID uint16 = 32512

// Target identifies a platform target.
// Mirrors tauri_utils::platform::Target with #[serde(rename_all = "camelCase")],
// explicit renames "macOS" and "iOS".
type Target string

const (
	TargetMacOS   Target = "macOS"
	TargetWindows Target = "windows"
	TargetLinux   Target = "linux"
	TargetAndroid Target = "android"
	TargetIos     Target = "iOS"
)

var validTargets = map[Target]bool{
	TargetMacOS:   true,
	TargetWindows: true,
	TargetLinux:   true,
	TargetAndroid: true,
	TargetIos:     true,
}

const targetVariants = "`macOS`, `windows`, `linux`, `android`, `iOS`"

// String implements fmt.Stringer matching Display for Target.
func (t Target) String() string {
	switch t {
	case TargetMacOS:
		return "macOS"
	case TargetWindows:
		return "windows"
	case TargetLinux:
		return "linux"
	case TargetAndroid:
		return "android"
	case TargetIos:
		return "iOS"
	default:
		return string(t)
	}
}

// TargetFromTriple parses a Target from a target triple string.
// Mirrors Target::from_triple in src/platform.rs:68-80.
func TargetFromTriple(target string) Target {
	switch {
	case strings.Contains(target, "darwin"):
		return TargetMacOS
	case strings.Contains(target, "windows"):
		return TargetWindows
	case strings.Contains(target, "android"):
		return TargetAndroid
	case strings.Contains(target, "ios"):
		return TargetIos
	default:
		return TargetLinux
	}
}

// CurrentTarget returns the current build target matching Target::current.
func CurrentTarget() Target {
	switch runtime.GOOS {
	case "darwin":
		return TargetMacOS
	case "windows":
		return TargetWindows
	case "ios":
		return TargetIos
	case "android":
		return TargetAndroid
	default:
		return TargetLinux
	}
}

// IsMobile reports whether t is Android or iOS.
func (t Target) IsMobile() bool {
	return t == TargetAndroid || t == TargetIos
}

// IsDesktop reports whether t is not mobile.
func (t Target) IsDesktop() bool {
	return !t.IsMobile()
}

// TargetTriple computes the current Rust-style target triple matching
// platform::target_triple for GOOS/GOARCH values that map directly.
//
// Difference from upstream: Go does not expose target_env (gnu/musl/msvc) at
// runtime; Linux defaults to "gnu" and Windows to "msvc" via targetTripleFor.
func TargetTriple() (string, error) {
	return targetTripleFor(runtime.GOOS, runtime.GOARCH, "")
}

func targetTripleFor(goos, goarch, env string) (string, error) {
	var arch string
	switch goarch {
	case "386":
		arch = "i686"
	case "amd64":
		arch = "x86_64"
	case "arm":
		arch = "armv7"
	case "arm64":
		arch = "aarch64"
	case "riscv64":
		arch = "riscv64"
	default:
		return "", ErrArchitecture
	}

	var osPart string
	switch goos {
	case "linux":
		osPart = "unknown-linux"
	case "darwin":
		osPart = "apple-darwin"
	case "windows":
		osPart = "pc-windows"
	case "freebsd":
		osPart = "unknown-freebsd"
	default:
		return "", ErrOs
	}

	if goos == "darwin" || goos == "freebsd" {
		return arch + "-" + osPart, nil
	}
	if env == "" {
		if goos == "windows" {
			env = "msvc"
		} else {
			env = "gnu"
		}
	}
	switch env {
	case "gnu", "musl", "msvc":
		return arch + "-" + osPart + "-" + env, nil
	default:
		return "", ErrEnvironment
	}
}

func isCargoOutputDirectory(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".cargo-lock"))
	return err == nil
}

// ResourceDirFrom mirrors platform::resource_dir_from in src/platform.rs:300-358.
// Canonicalization of relative bundle paths uses filepath.EvalSymlinks.
// On Android, callers should use AndroidAssetProtocolURIPrefix directly.
func ResourceDirFrom(exe string, packageInfo PackageInfo, env Env) (string, error) {
	return resourceDirFromOS(runtime.GOOS, exe, packageInfo, env, isCargoOutputDirectory)
}

func resourceDirFromOS(goos, exe string, packageInfo PackageInfo, env Env, isCargoOut func(string) bool) (string, error) {
	if goos == "android" {
		return AndroidAssetProtocolURIPrefix, nil
	}
	exeDir := filepath.Dir(exe)
	sep := string(filepath.Separator)
	parts := strings.Split(exeDir, sep)
	n := len(parts)
	if goos == "windows" ||
		(((n >= 2 && parts[n-2] == "target") || (n >= 3 && parts[n-3] == "target")) && isCargoOut(exeDir)) {
		return exeDir, nil
	}

	switch goos {
	case "linux":
		if bundleDir, err := filepath.EvalSymlinks(filepath.Join(exeDir, "..", "lib", packageInfo.Name)); err == nil {
			return bundleDir, nil
		}
		if env.AppDir != "" {
			return env.AppDir + "/usr/lib/" + packageInfo.Name, nil
		}
		return "/usr/lib/" + packageInfo.Name, nil
	case "darwin":
		return filepath.EvalSymlinks(filepath.Join(exeDir, "..", "Resources"))
	case "ios":
		return filepath.EvalSymlinks(filepath.Join(exeDir, "assets"))
	default:
		return "", ErrUnsupportedPlatform
	}
}

// CurrentBundleType is platform::bundle_type. It reports false where that is None.
func CurrentBundleType() (BundleType, bool) {
	return BundleTypeFromMarker(bundletype.Mark(), runtime.GOOS)
}

// BundleTypeFromMarker is the table of platform::bundle_type.
func BundleTypeFromMarker(marker string, goos string) (BundleType, bool) {
	switch marker {
	case "__TAURI_BUNDLE_TYPE_VAR_DEB":
		return BundleTypeDeb, true
	case "__TAURI_BUNDLE_TYPE_VAR_RPM":
		return BundleTypeRpm, true
	case "__TAURI_BUNDLE_TYPE_VAR_PAC":
		return BundleTypePacman, true
	case "__TAURI_BUNDLE_TYPE_VAR_APP":
		return BundleTypeAppImage, true
	case "__TAURI_BUNDLE_TYPE_VAR_MSI":
		return BundleTypeMsi, true
	case "__TAURI_BUNDLE_TYPE_VAR_NSS":
		return BundleTypeNsis, true
	default:
		if goos == "darwin" {
			return BundleTypeApp, true
		}
		return "", false
	}
}

// CurrentExe returns the canonical path captured at startup.
func CurrentExe() (string, error) { return startupBinary.cloned() }

// ResourceDir resolves the running application's resources. Android assets
// use a URI even when there is no executable path available.
func ResourceDir(pkg PackageInfo, env Env) (string, error) {
	return resourceDir(runtime.GOOS, CurrentExe, pkg, env)
}

func resourceDir(goos string, current func() (string, error), pkg PackageInfo, env Env) (string, error) {
	if goos == "android" {
		return AndroidAssetProtocolURIPrefix, nil
	}
	exe, err := current()
	if err != nil {
		return "", err
	}
	return resourceDirFromOS(goos, exe, pkg, env, isCargoOutputDirectory)
}
