// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/path.rs (tests).

package util

import "testing"

func TestPrefixPath(t *testing.T) {
	// UNIX
	got := PrefixPath(
		"/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project",
		"app/build/outputs/apk/arm64/debug/app-arm64-debug.apk",
	)
	want := "/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk"
	if got != want {
		t.Errorf("unix relative: got %q, want %q", got, want)
	}

	// UNIX where the second path is absolute
	got = PrefixPath(
		"/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project",
		"/home/other/project/gen/android/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk",
	)
	want = "/home/other/project/gen/android/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk"
	if got != want {
		t.Errorf("unix absolute: got %q, want %q", got, want)
	}

	// Windows UNC verbatim
	got = PrefixPath(
		`\\?\C:\Users\user\cargo-mobile2-project\gen\android\cargo-mobile2-project`,
		`app\..\app\build\outputs\.\apk\arm64\debug\app-arm64-debug.apk`,
	)
	want = `\\?\C:\Users\user\cargo-mobile2-project\gen\android\cargo-mobile2-project\app\build\outputs\apk\arm64\debug\app-arm64-debug.apk`
	if got != want {
		t.Errorf("windows verbatim: got %q, want %q", got, want)
	}
}
