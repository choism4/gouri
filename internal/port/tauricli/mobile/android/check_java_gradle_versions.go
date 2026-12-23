// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-cli 2.12.6, src/mobile/android/check_java_gradle_versions.rs.

// Package android translates tauri-cli 2.12.6 src/mobile/android/{mod,project,check_java_gradle_versions}.rs
// for slice C2 (`gouri android init`). It is not yet wired to the public CLI command.
package android

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// VersionCheckDeps injects filesystem, env, PATH, symlink, macOS java_home, and
// logging hooks so Java/Gradle compatibility checks run deterministically without
// touching global process state or spawning host tools in tests.
type VersionCheckDeps struct {
	LookupEnv     func(string) (string, bool)
	ReadFile      func(string) ([]byte, error)
	LookPath      func(string) (string, error)
	EvalSymlinks  func(string) (string, error)
	Stat          func(string) (os.FileInfo, error)
	MacOSJavaHome func() (string, bool)
	Warn          func(string)
	GOOS          string
}

func (d VersionCheckDeps) withDefaults() VersionCheckDeps {
	if d.LookupEnv == nil {
		d.LookupEnv = os.LookupEnv
	}
	if d.ReadFile == nil {
		d.ReadFile = os.ReadFile
	}
	if d.LookPath == nil {
		d.LookPath = exec.LookPath
	}
	if d.EvalSymlinks == nil {
		d.EvalSymlinks = filepath.EvalSymlinks
	}
	if d.Stat == nil {
		d.Stat = os.Stat
	}
	if d.MacOSJavaHome == nil {
		d.MacOSJavaHome = defaultMacOSJavaHome
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	return d
}

// CheckJavaGradleVersions translates check_java_gradle_versions from
// tauri-cli 2.12.6 src/mobile/android/check_java_gradle_versions.rs.
// Returns the warning message (and ok=true) if the detected Java major version
// exceeds what the project's pinned Gradle release supports.
func CheckJavaGradleVersions(deps VersionCheckDeps) (string, bool) {
	d := deps.withDefaults()
	javaMajor, ok := javaMajorVersion(d)
	if !ok {
		return "", false
	}
	gradleVer, ok := projectGradleVersion(d)
	if !ok {
		return "", false
	}
	maxJava, ok := gradleMaxSupportedJava(gradleVer)
	if !ok {
		return "", false
	}
	if javaMajor > maxJava {
		msg := fmt.Sprintf(
			"Detected Java %d, but Gradle %s used by this project can only run on Java up to %d. "+
				"Android builds will likely fail with a cryptic error. Install a JDK that Gradle %s supports "+
				"(Java %d or older) and point JAVA_HOME at it. "+
				"See https://docs.gradle.org/current/userguide/compatibility.html",
			javaMajor, gradleVer, maxJava, gradleVer, maxJava,
		)
		if d.Warn != nil {
			d.Warn(msg)
		}
		return msg, true
	}
	return "", false
}

// projectGradleVersion reads the Gradle version pinned in
// `gradle/wrapper/gradle-wrapper.properties` `distributionUrl`.
func projectGradleVersion(d VersionCheckDeps) (string, bool) {
	projectPath, ok := d.LookupEnv("TAURI_ANDROID_PROJECT_PATH")
	if !ok {
		return "", false
	}
	raw, err := d.ReadFile(filepath.Join(projectPath, "gradle/wrapper/gradle-wrapper.properties"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		url, found := strings.CutPrefix(trimmed, "distributionUrl=")
		if !found {
			continue
		}
		slash := strings.LastIndexByte(url, '/')
		file := url
		if slash >= 0 {
			file = url[slash+1:]
		}
		rest, found := strings.CutPrefix(file, "gradle-")
		if !found {
			continue
		}
		ver, _, _ := strings.Cut(rest, "-")
		if ver != "" {
			return ver, true
		}
	}
	return "", false
}

// gradleMaxSupportedJava returns the highest Java feature version a given
// Gradle release can run on (Gradle 7.3 through 9.x). Unknown future major
// versions (>= 10) and pre-7.3 return (0, false) to avoid false warnings.
func gradleMaxSupportedJava(version string) (uint32, bool) {
	parts := strings.Split(version, ".")
	if len(parts) == 0 {
		return 0, false
	}
	major64, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0, false
	}
	major := uint32(major64)
	var minor uint32
	if len(parts) >= 2 {
		if m, err := strconv.ParseUint(parts[1], 10, 32); err == nil {
			minor = uint32(m)
		}
	}
	if major >= 10 {
		return 0, false
	}
	atLeast := func(maj, min uint32) bool {
		return major > maj || (major == maj && minor >= min)
	}
	switch {
	case atLeast(9, 4):
		return 26, true
	case atLeast(9, 1):
		return 25, true
	case atLeast(8, 14):
		return 24, true
	case atLeast(8, 10):
		return 23, true
	case atLeast(8, 8):
		return 22, true
	case atLeast(8, 5):
		return 21, true
	case atLeast(8, 3):
		return 20, true
	case atLeast(7, 6):
		return 19, true
	case atLeast(7, 5):
		return 18, true
	case atLeast(7, 3):
		return 17, true
	default:
		return 0, false
	}
}

func javaMajorVersion(d VersionCheckDeps) (uint32, bool) {
	home, ok := javaHomeDir(d)
	if !ok {
		return 0, false
	}
	raw, err := d.ReadFile(filepath.Join(home, "release"))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if val, found := strings.CutPrefix(line, "JAVA_VERSION="); found {
			return parseJavaMajor(val)
		}
	}
	return 0, false
}

func javaHomeDir(d VersionCheckDeps) (string, bool) {
	if home, ok := d.LookupEnv("JAVA_HOME"); ok {
		return home, true
	}
	javaBin, err := d.LookPath("java")
	if err != nil {
		return "", false
	}
	resolved, err := d.EvalSymlinks(javaBin)
	if err != nil {
		return "", false
	}
	parent := filepath.Dir(resolved)
	home := filepath.Dir(parent)
	if home == parent {
		return "", false
	}
	if d.GOOS == "darwin" {
		if _, err := d.Stat(filepath.Join(home, "release")); err != nil {
			return d.MacOSJavaHome()
		}
	}
	return home, true
}

func defaultMacOSJavaHome() (string, bool) {
	out, err := exec.Command("/usr/libexec/java_home").Output()
	if err != nil {
		return "", false
	}
	home := strings.TrimSpace(string(out))
	if home == "" {
		return "", false
	}
	return home, true
}

// parseJavaMajor extracts the major feature version from a quoted Java version
// string (handles both legacy "1.8.0_292" -> 8 and modern "21.0.1" -> 21).
func parseJavaMajor(versionOutput string) (uint32, bool) {
	start := strings.IndexByte(versionOutput, '"')
	if start < 0 {
		return 0, false
	}
	rest := versionOutput[start+1:]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return 0, false
	}
	quoted := rest[:end]
	parts := strings.FieldsFunc(quoted, func(r rune) bool {
		return r == '.' || r == '_' || r == '-'
	})
	if len(parts) == 0 {
		return 0, false
	}
	if parts[0] == "1" {
		if len(parts) < 2 {
			return 0, false
		}
		v, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil {
			return 0, false
		}
		return uint32(v), true
	}
	v, err := strconv.ParseUint(parts[0], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}
