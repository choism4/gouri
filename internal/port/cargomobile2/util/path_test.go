// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/util/path.rs (tests), plus cross-OS
// tests for Windows rooted paths, Unix literal backslashes, `.` components,
// empty paths, and symlink normalization.

package util

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrefixPath(t *testing.T) {
	// UNIX (tested deterministically via PrefixPathForOS so it passes on Windows CI).
	got := PrefixPathForOS(
		"/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project",
		"app/build/outputs/apk/arm64/debug/app-arm64-debug.apk",
		"linux",
	)
	want := "/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk"
	if got != want {
		t.Errorf("unix relative: got %q, want %q", got, want)
	}

	// UNIX where the second path is absolute
	got = PrefixPathForOS(
		"/home/user/cargo-mobile2-project/gen/android/cargo-mobile2-project",
		"/home/other/project/gen/android/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk",
		"linux",
	)
	want = "/home/other/project/gen/android/app/build/outputs/apk/arm64/debug/app-arm64-debug.apk"
	if got != want {
		t.Errorf("unix absolute: got %q, want %q", got, want)
	}

	// UNIX empty path keeps trailing separator (Rust PathBuf::join(""))
	if got := PrefixPathForOS("/a/b", "", "linux"); got != "/a/b/" {
		t.Errorf("unix empty path: got %q, want /a/b/", got)
	}
	if got := PrefixPathForOS("/a/b/", "", "linux"); got != "/a/b/" {
		t.Errorf("unix trailing slash empty path: got %q, want /a/b/", got)
	}

	// Windows UNC verbatim
	got = PrefixPathForOS(
		`\\?\C:\Users\user\cargo-mobile2-project\gen\android\cargo-mobile2-project`,
		`app\..\app\build\outputs\.\apk\arm64\debug\app-arm64-debug.apk`,
		"windows",
	)
	want = `\\?\C:\Users\user\cargo-mobile2-project\gen\android\cargo-mobile2-project\app\build\outputs\apk\arm64\debug\app-arm64-debug.apk`
	if got != want {
		t.Errorf("windows verbatim: got %q, want %q", got, want)
	}

	// Windows rooted paths without drive keep only root's prefix (Rust Path::join)
	if got := PrefixPathForOS(`C:\work\app`, `/x`, "windows"); got != `C:/x` {
		t.Errorf("windows rooted /x: got %q, want %q", got, `C:/x`)
	}
	if got := PrefixPathForOS(`C:\work\app`, `\x\y`, "windows"); got != `C:\x\y` {
		t.Errorf("windows rooted \\x\\y: got %q, want %q", got, `C:\x\y`)
	}
	if got := PrefixPathForOS(`\\server\share\dir`, `\other`, "windows"); got != `\\server\share\other` {
		t.Errorf("windows UNC rooted: got %q, want %q", got, `\\server\share\other`)
	}
	if got := PrefixPathForOS(`C:\work\app`, `D:\other\dir`, "windows"); got != `D:\other\dir` {
		t.Errorf("windows other drive abs: got %q, want %q", got, `D:\other\dir`)
	}
	if got := PrefixPathForOS(`C:\work\app`, "", "windows"); got != `C:\work\app\` {
		t.Errorf("windows empty path: got %q, want %q", got, `C:\work\app\`)
	}
}

func TestPrefixPathVerbatimWindows(t *testing.T) {
	cases := []struct {
		root string
		tail string
		want string
	}{
		{`\\?\C:\work`, "", `\\?\C:\work`},
		{`\\?\C:\work\`, "", `\\?\C:\work`},
		{`\\?\C:\work`, `../..`, `\\?\C:`},
		{`\\?\C:\work`, `../../..`, ""},
		{`\\?\C:\work`, `../../../a`, "a"},
		{`\\?\C:\work`, `../../../\a`, "a"},
		{`\\?\C:\work`, `../../../a`, "a"},
		{`\\?\C:\work`, `.`, `\\?\C:\work`},
		{`\\?\C:\work`, `..\sub\.\file`, `\\?\C:\sub\file`},
		{`\\?\C:\work`, `..\..\sub`, `\\?\C:\sub`},
		{`\\?\C:\work`, `\rooted\x`, `\\?\C:\rooted\x`},
		{`\\?\C:\work`, `/rooted/x`, `\\?\C:\rooted\x`},
		{`\\?\C:\work`, `D:foo`, `D:foo`},
		{`\\?\C:\work`, `D:\other`, `\\?\C:\other`},
		{`\\?\C:\work\a/b`, "", `\\?\C:\work\a\b`},
		{`\\?\C:\work\a/b`, "c", `\\?\C:\work\a\b\c`},
		{`\\?\C:\work\a/b`, "..", `\\?\C:\work`},
		{`\\?\UNC\srv\shr\dir`, "", `\\?\UNC\srv\shr\dir`},
		{`\\?\UNC\srv\shr\dir`, `..`, `\\?\UNC\srv\shr\`},
		{`\\?\UNC\srv\shr\dir`, `../..`, `\\?\UNC\srv\shr`},
		{`\\?\UNC\srv\shr\dir`, `../../..`, ""},
		{`\\?\Volume{1}\dir`, "", `\\?\Volume{1}\dir`},
		{`\\?\Volume{1}\dir`, `../..`, `\\?\Volume{1}`},
		{`\\?\Volume{1}\dir`, `../../..`, ""},
	}
	for _, tc := range cases {
		if got := PrefixPathForOS(tc.root, tc.tail, "windows"); got != tc.want {
			t.Errorf("PrefixPathForOS(%q, %q, windows) = %q, want %q", tc.root, tc.tail, got, tc.want)
		}
	}

	// Generated matrix across verbatim roots and tails verifying empty tail,
	// parent overflow, rooted tails, relative segments, and literal slashes.
	roots := []string{
		`\\?\C:\`,
		`\\?\C:\a`,
		`\\?\C:\a\b`,
		`\\?\C:\a\b\`,
		`\\?\C:\a\x/y`,
		`\\?\UNC\srv\shr`,
		`\\?\UNC\srv\shr\a\b`,
		`\\?\Volume{1}\a`,
	}
	tails := []string{
		"",
		".",
		"..",
		"../..",
		"../../..",
		"../../../..",
		"c",
		`c\d`,
		`c/d`,
		`.\c\.\d`,
		`..\c`,
		`\r`,
		`/r/s`,
		`\\?\D:\x`,
	}
	for _, root := range roots {
		base := PrefixPathForOS(root, "", "windows")
		if strings.HasSuffix(base, `\`) && base != `\\?\C:\` && base != `\\?\UNC\srv\shr\` {
			t.Errorf("verbatim empty tail left trailing separator: root=%q got=%q", root, base)
		}
		for _, tail := range tails {
			got := PrefixPathForOS(root, tail, "windows")
			if tail == "" && got != base {
				t.Errorf("empty tail mismatch: root=%q got=%q base=%q", root, got, base)
			}
			if tail == "." && got != base {
				t.Errorf("dot tail changed verbatim root: root=%q got=%q base=%q", root, got, base)
			}
			if tail == "../../../.." && strings.HasPrefix(root, `\\?\C:\`) && got != "" {
				t.Errorf("excess parent pops should yield empty: root=%q got=%q", root, got)
			}
			if strings.Contains(root, "x/y") && (tail == "" || tail == "." || tail == "c") && !strings.Contains(got, `x\y`) {
				t.Errorf("verbatim collect push should re-split slash: root=%q tail=%q got=%q", root, tail, got)
			}
		}
	}
	// Check rooted tail after popping every component from a short root.
	if got := PrefixPathForOS(`\\?\Volume{1}`, `..`, "windows"); got != "" {
		t.Errorf("single-prefix pop = %q, want empty", got)
	}
	if got := PrefixPathForOS(`\\?\C:\work`, `D:\other`, "windows"); got != `\\?\C:\other` {
		t.Errorf("verbatim root + drive-abs tail = %q, want %q", got, `\\?\C:\other`)
	}
	if got := PrefixPathForOS(`\\?\C:\work`, `\\?\D:\other`, "windows"); got != `\\?\C:\other` {
		t.Errorf("verbatim root + verbatim drive-abs tail = %q, want %q", got, `\\?\C:\other`)
	}
}

func TestUnprefixAndRelativizePath(t *testing.T) {
	// Unix: backslash is literal, interior `.` is ignored, trailing `/` stripped.
	if got, err := UnprefixPathForOS("/a/b", "/a/./b", "darwin"); err != nil || got != "" {
		t.Errorf("unprefix /a/./b by /a/b: got %q err=%v", got, err)
	}
	if got, err := UnprefixPathForOS("/a/b", `/a/b\c`, "darwin"); err == nil {
		t.Errorf("unprefix literal backslash should fail, got %q", got)
	}
	if got, err := UnprefixPathForOS("/a", "/a/b/", "darwin"); err != nil || got != "b" {
		t.Errorf("unprefix trailing slash: got %q err=%v, want b", got, err)
	}
	if got := RelativizePathForOS("/a/./b", "/a/b", "darwin"); got != "" {
		t.Errorf("relativize /a/./b vs /a/b: got %q, want empty", got)
	}
	if got := RelativizePathForOS("/a/b/", "/a", "darwin"); got != "b" {
		t.Errorf("relativize /a/b/ vs /a: got %q, want b", got)
	}
	if got := RelativizePathForOS("/a/b", "/a/b/c/d", "darwin"); got != "../../" {
		t.Errorf("relativize parent: got %q, want ../../", got)
	}
	if got := RelativizePathForOS(`C:\work\app`, `C:\work\app\gen\android\my_app`, "windows"); got != `..\..\..\` {
		t.Errorf("windows relativize: got %q, want %q", got, `..\..\..\`)
	}
	// Verbatim disk path with literal forward slash in body must not panic or split.
	if got := RelativizePathForOS(`\\?\C:\work\a/b\c`, `\\?\C:\work\a/b\c`, "windows"); got != "" {
		t.Errorf("verbatim literal slash self-relativize: got %q, want empty", got)
	}
	// Incomplete share is no longer UNC (PR 214 / rustpath).
	if IsAbsForOS(`\\srv`, "windows") || IsAbsForOS(`///a/b`, "windows") {
		t.Errorf("incomplete share or triple-slash must not be absolute on Windows")
	}
	if fn, ok := RustFileNameForOS(`\\srv`, "windows"); !ok || fn != "srv" {
		t.Errorf("incomplete share file name = (%q, %v), want (srv, true)", fn, ok)
	}
}

func TestNormalizeAndUnderRootSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Still test non-symlink escape check on Windows.
		root := t.TempDir()
		under, err := UnderRoot(`..\escape`, root)
		if err != nil || under {
			t.Errorf("expected escape to be false, got %v err=%v", under, err)
		}
		under, err = UnderRoot(`\rooted-escape`, root)
		if err != nil || under {
			t.Errorf("expected rooted escape to be false, got %v err=%v", under, err)
		}
		return
	}

	base := t.TempDir()
	realRoot := filepath.Join(base, "real")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(realRoot, "escape-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	norm, err := NormalizePath(link)
	if err != nil {
		t.Fatal(err)
	}
	canonOutside, err := filepath.EvalSymlinks(outside)
	if err != nil {
		t.Fatal(err)
	}
	if norm != canonOutside {
		t.Errorf("NormalizePath should resolve symlinks: got %q, want %q", norm, canonOutside)
	}
	under, err := UnderRoot("escape-link", realRoot)
	if err != nil || under {
		t.Errorf("symlink escaping root should be rejected: under=%v err=%v", under, err)
	}
	// Symlinked root spelling vs real root spelling must agree.
	aliasRoot := filepath.Join(base, "alias-root")
	if err := os.Symlink(realRoot, aliasRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realRoot, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if under, err := UnderRoot("assets", aliasRoot); err != nil || !under {
		t.Errorf("assets under symlinked root should be true: under=%v err=%v", under, err)
	}
	if under, err := UnderRoot(filepath.Join(realRoot, "assets"), aliasRoot); err != nil || !under {
		t.Errorf("real assets path under symlinked root should be true: under=%v err=%v", under, err)
	}
	if under, err := UnderRoot(filepath.Join(aliasRoot, "assets"), realRoot); err != nil || !under {
		t.Errorf("symlinked assets path under real root should be true: under=%v err=%v", under, err)
	}
	if under, err := UnderRoot("../outside", aliasRoot); err != nil || under {
		t.Errorf("escape under symlinked root should be false: under=%v err=%v", under, err)
	}
}
