// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDisplayPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{".", "."},
		{"././a", "./a"},
		{"a/./b", "a/b"},
		{"/./a//b/", "/a/b"},
		{"a/../b", "a/../b"},
		{"/a/한국어/./b/", "/a/한국어/b"},
		{"./.", "."},
		{"/", "/"},
	}
	for _, tc := range cases {
		if got := DisplayPath(tc.in); got != tc.want {
			t.Errorf("DisplayPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWriteIfChanged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "out.txt")
	if err := WriteIfChanged(p, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	// Identical content must NOT rewrite.
	if err := WriteIfChanged(p, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if !fi.ModTime().Equal(old) {
		t.Fatalf("expected preserved mtime %v, got %v", old, fi.ModTime())
	}
	// Same-length different content MUST rewrite.
	if err := WriteIfChanged(p, []byte("world")); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "world" {
		t.Fatalf("got %q, want world", got)
	}
}

func TestUpdateAndroidManifest(t *testing.T) {
	lookup := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}

	// Unset TAURI_ANDROID_PROJECT_PATH is a no-op.
	if err := UpdateAndroidManifest(lookup(nil), "id", "activity", "<x />"); err != nil {
		t.Fatal(err)
	}

	// Missing manifest file is a no-op.
	proj := t.TempDir()
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "id", "activity", "<x />"); err != nil {
		t.Fatal(err)
	}

	manifestDir := filepath.Join(proj, "app/src/main")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(manifestDir, "AndroidManifest.xml")

	// Existing manifest with user-edited content gets generated block inserted cleanly.
	orig := "<manifest>\n  <activity>\n    <!-- user note -->\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(manifestPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "tauri-file-associations", "activity", "<intent-filter/>\n"); err != nil {
		t.Fatal(err)
	}
	got1, _ := os.ReadFile(manifestPath)
	want1 := "<manifest>\n  <activity>\n    <!-- user note -->\n      <!-- tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE. -->\n      <intent-filter/>\n      \n      <!-- tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"
	if string(got1) != want1 {
		t.Fatalf("insert mismatch:\ngot =%q\nwant=%q", string(got1), want1)
	}

	// Repeated identical run preserves mtime.
	old := time.Date(2020, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(manifestPath, old, old); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "tauri-file-associations", "activity", "<intent-filter/>\n"); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(manifestPath)
	if !fi.ModTime().Equal(old) {
		t.Fatalf("repeated identical manifest update rewrote file: %v vs %v", fi.ModTime(), old)
	}

	// Replacing an existing block preserves user content outside markers.
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "tauri-file-associations", "activity", "<new/>"); err != nil {
		t.Fatal(err)
	}
	got2, _ := os.ReadFile(manifestPath)
	if !strings.Contains(string(got2), "<!-- user note -->") || strings.Contains(string(got2), "<intent-filter/>") || !strings.Contains(string(got2), "<new/>") {
		t.Fatalf("block replacement mismatch: %q", string(got2))
	}

	// CRLF manifest keeps '\r' on original lines while inserted lines use LF only.
	crlf := "<manifest>\r\n  <activity>\r\n  </activity>\r\n</manifest>\r\n"
	if err := os.WriteFile(manifestPath, []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<tag/>"); err != nil {
		t.Fatal(err)
	}
	gotCRLF, _ := os.ReadFile(manifestPath)
	wantCRLF := "<manifest>\r\n  <activity>\r\n      <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n      <tag/>\n      <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\r\n</manifest>\r\n"
	if string(gotCRLF) != wantCRLF {
		t.Fatalf("CRLF mismatch:\ngot =%q\nwant=%q", string(gotCRLF), wantCRLF)
	}

	// Missing closing marker drops remaining lines through EOF (exact upstream quirk).
	unclosed := "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n  </activity>\n</manifest>\n"
	if got := insertIntoXML(unclosed, "blk", "activity", "<x/>"); got != "<manifest>" {
		t.Fatalf("unclosed marker mismatch: got %q, want %q", got, "<manifest>")
	}
}
