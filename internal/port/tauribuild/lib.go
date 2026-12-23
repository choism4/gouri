// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
// Translated from tauri-build 2.7.6, src/lib.rs (lines 701-725 and 799-804:
// Android package prefix/app name env vars, Android project hook, and iOS deployment target).
// All other lines of src/lib.rs (desktop bundles, Windows resources, ACL build,
// external binaries, resources, frameworks) are outside slice C1 mobile hooks.

package tauribuild

import "strings"

// AndroidPackageEnv translates tauri-build 2.7.6 src/lib.rs:701-716.
// For each dot-separated segment of identifier:
// - The last segment becomes TAURI_ANDROID_PACKAGE_NAME_APP_NAME with '-' replaced by '_'.
// - Preceding segments replace '_' and '-' with "_1", joined with '_'.
// For a single-segment identifier, prefix is "".
func AndroidPackageEnv(identifier string) (prefix, appName string) {
	parts := strings.Split(identifier, ".")
	last := len(parts) - 1
	var b strings.Builder
	for i, w := range parts {
		if i == last {
			appName = strings.ReplaceAll(w, "-", "_")
		} else {
			r := strings.NewReplacer("_", "_1", "-", "_1").Replace(w)
			b.WriteString(r)
			b.WriteByte('_')
		}
	}
	res := b.String()
	if len(res) > 0 {
		res = res[:len(res)-1]
	}
	return res, appName
}

// AndroidPackageEnvDirectives returns the cargo:rustc-env lines emitted by
// tauri-build 2.7.6 src/lib.rs:706-716.
func AndroidPackageEnvDirectives(identifier string) []string {
	prefix, appName := AndroidPackageEnv(identifier)
	return []string{
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_APP_NAME=" + appName,
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_PREFIX=" + prefix,
	}
}

// IOSDeploymentTargetDirective translates tauri-build 2.7.6 src/lib.rs:799-804.
// When targetTriple contains "ios", returns cargo:rustc-env=IPHONEOS_DEPLOYMENT_TARGET=<version>.
// An empty version defaults to nothing (caller supplies config.bundle.ios.minimum_system_version,
// which defaults to "15.0" in tauri-utils 2.10.4 src/config.rs:698-700).
func IOSDeploymentTargetDirective(targetTriple, minSystemVersion string) (string, bool) {
	if !strings.Contains(targetTriple, "ios") {
		return "", false
	}
	return "cargo:rustc-env=IPHONEOS_DEPLOYMENT_TARGET=" + minSystemVersion, true
}
