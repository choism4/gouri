// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package android

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestParseJavaMajor(t *testing.T) {
	cases := []struct {
		in   string
		want uint32
		ok   bool
	}{
		{`openjdk version "21.0.1" 2023-10-17`, 21, true},
		{`openjdk version "26" 2026-03-17`, 26, true},
		{`java version "17.0.9" 2023-10-17 LTS`, 17, true},
		{`java version "1.8.0_292"`, 8, true},
		{`"21.0.1"`, 21, true},
		{`"1.7.0_80"`, 7, true},
		{`no version here`, 0, false},
		{`"unclosed`, 0, false},
		{`""`, 0, false},
		{`"1"`, 0, false},
		{`"abc.1"`, 0, false},
		{`"1.abc"`, 0, false},
	}
	for _, tc := range cases {
		got, ok := parseJavaMajor(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseJavaMajor(%q) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestGradleMaxSupportedJava(t *testing.T) {
	cases := []struct {
		ver  string
		want uint32
		ok   bool
	}{
		{"9.6.1", 26, true},
		{"9.4.0", 26, true},
		{"9.3", 25, true},
		{"9.1.0", 25, true},
		{"9.0", 24, true},
		{"8.14", 24, true},
		{"8.13", 23, true},
		{"8.10", 23, true},
		{"8.9", 22, true},
		{"8.8", 22, true},
		{"8.7", 21, true},
		{"8.5", 21, true},
		{"8.4", 20, true},
		{"8.3", 20, true},
		{"8.2", 19, true},
		{"7.6", 19, true},
		{"7.5", 18, true},
		{"7.4", 17, true},
		{"7.3", 17, true},
		{"7.2", 0, false},
		{"10.0", 0, false},
		{"11.2", 0, false},
		{"not-a-version", 0, false},
		{"8.bad", 19, true},  // minor defaults to 0 -> (8, 0) >= (7, 6) => 19
		{"9.bad", 24, true},  // minor defaults to 0 -> (9, 0) >= (8, 14) => 24
	}
	for _, tc := range cases {
		got, ok := gradleMaxSupportedJava(tc.ver)
		if got != tc.want || ok != tc.ok {
			t.Errorf("gradleMaxSupportedJava(%q) = (%d, %v), want (%d, %v)", tc.ver, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCheckJavaGradleVersions(t *testing.T) {
	makeDeps := func(env map[string]string, files map[string]string, goos string) (VersionCheckDeps, *[]string) {
		var warns []string
		return VersionCheckDeps{
			LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
			ReadFile: func(p string) ([]byte, error) {
				if v, ok := files[p]; ok {
					return []byte(v), nil
				}
				return nil, os.ErrNotExist
			},
			LookPath:     func(string) (string, error) { return "/usr/bin/java", nil },
			EvalSymlinks: func(string) (string, error) { return "/usr/lib/jvm/jdk25/bin/java", nil },
			Stat: func(p string) (os.FileInfo, error) {
				if _, ok := files[p]; ok {
					return nil, nil
				}
				return nil, os.ErrNotExist
			},
			MacOSJavaHome: func() (string, bool) { return "/Library/Java/jdk25", true },
			Warn:          func(m string) { warns = append(warns, m) },
			GOOS:          goos,
		}, &warns
	}

	// Too-new Java warns with exact upstream message.
	deps, warns := makeDeps(
		map[string]string{"JAVA_HOME": "/jdk25", "TAURI_ANDROID_PROJECT_PATH": "/proj"},
		map[string]string{
			"/jdk25/release":                                        "IMPLEMENTOR=\"Eclipse\"\nJAVA_VERSION=\"25.0.1\"\r\n",
			"/proj/gradle/wrapper/gradle-wrapper.properties":        "  distributionUrl=https\\://services.gradle.org/distributions/gradle-8.14-bin.zip\n",
		},
		"linux",
	)
	msg, warned := CheckJavaGradleVersions(deps)
	want := "Detected Java 25, but Gradle 8.14 used by this project can only run on Java up to 24. " +
		"Android builds will likely fail with a cryptic error. Install a JDK that Gradle 8.14 supports " +
		"(Java 24 or older) and point JAVA_HOME at it. " +
		"See https://docs.gradle.org/current/userguide/compatibility.html"
	if !warned || msg != want || len(*warns) != 1 || (*warns)[0] != want {
		t.Fatalf("warned=%v msg=%q warns=%v want=%q", warned, msg, *warns, want)
	}

	// Compatible Java (equal to max) does NOT warn.
	deps2, warns2 := makeDeps(
		map[string]string{"JAVA_HOME": "/jdk24", "TAURI_ANDROID_PROJECT_PATH": "/proj"},
		map[string]string{
			"/jdk24/release":                                 `JAVA_VERSION="24.0.0"`,
			"/proj/gradle/wrapper/gradle-wrapper.properties": `distributionUrl=https\://services.gradle.org/distributions/gradle-8.14-bin.zip`,
		},
		"linux",
	)
	if msg, warned := CheckJavaGradleVersions(deps2); warned || msg != "" || len(*warns2) != 0 {
		t.Fatalf("compatible JDK should not warn: warned=%v msg=%q", warned, msg)
	}

	// PATH fallback resolves symlink on Linux.
	deps3, warns3 := makeDeps(
		map[string]string{"TAURI_ANDROID_PROJECT_PATH": "/proj"},
		map[string]string{
			"/usr/lib/jvm/jdk25/release":                     `JAVA_VERSION="25"`,
			"/proj/gradle/wrapper/gradle-wrapper.properties": `distributionUrl=https://services.gradle.org/distributions/gradle-8.5-all.zip`,
		},
		"linux",
	)
	if msg, warned := CheckJavaGradleVersions(deps3); !warned || !strings.Contains(msg, "Gradle 8.5") || len(*warns3) != 1 {
		t.Fatalf("PATH symlink fallback failed: warned=%v msg=%q", warned, msg)
	}

	// macOS stub falls back to /usr/libexec/java_home when release file is absent.
	deps4, _ := makeDeps(
		map[string]string{"TAURI_ANDROID_PROJECT_PATH": "/proj"},
		map[string]string{
			"/Library/Java/jdk25/release":                    `JAVA_VERSION="25"`,
			"/proj/gradle/wrapper/gradle-wrapper.properties": `distributionUrl=https://services.gradle.org/distributions/gradle-9.0-bin.zip`,
		},
		"darwin",
	)
	if msg, warned := CheckJavaGradleVersions(deps4); !warned || !strings.Contains(msg, "up to 24") {
		t.Fatalf("macOS java_home fallback failed: warned=%v msg=%q", warned, msg)
	}

	// Missing TAURI_ANDROID_PROJECT_PATH or unparsable wrapper silently skips warning.
	deps5, _ := makeDeps(map[string]string{"JAVA_HOME": "/jdk25"}, map[string]string{"/jdk25/release": `JAVA_VERSION="25"`}, "linux")
	if _, warned := CheckJavaGradleVersions(deps5); warned {
		t.Fatal("missing project path must not warn")
	}

	// Unknown Gradle major (>=10) does not warn.
	deps6, _ := makeDeps(
		map[string]string{"JAVA_HOME": "/jdk99", "TAURI_ANDROID_PROJECT_PATH": "/proj"},
		map[string]string{
			"/jdk99/release":                                 `JAVA_VERSION="99"`,
			"/proj/gradle/wrapper/gradle-wrapper.properties": `distributionUrl=https://services.gradle.org/distributions/gradle-10.0-bin.zip`,
		},
		"linux",
	)
	if _, warned := CheckJavaGradleVersions(deps6); warned {
		t.Fatal("Gradle >= 10 must not warn")
	}

	// LookPath error skips warning cleanly.
	deps7, _ := makeDeps(map[string]string{"TAURI_ANDROID_PROJECT_PATH": "/proj"}, nil, "linux")
	deps7.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	if _, warned := CheckJavaGradleVersions(deps7); warned {
		t.Fatal("missing java binary must not warn")
	}
}
