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

	// Missing closing marker drops remaining lines through EOF in pure insertIntoXML (exact upstream quirk).
	unclosed := "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n  </activity>\n</manifest>\n"
	if got := insertIntoXML(unclosed, "blk", "activity", "<x/>"); got != "<manifest>" {
		t.Fatalf("unclosed marker mismatch: got %q, want %q", got, "<manifest>")
	}

	// UpdateAndroidManifest refuses invalid UTF-8 without modifying the file.
	badUTF8 := []byte{0xff, '<', 'm', 'a', 'n', 'i', 'f', 'e', 's', 't', '>'}
	if err := os.WriteFile(manifestPath, badUTF8, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<tag/>"); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("expected invalid UTF-8 refusal, got %v", err)
	}
	if got, _ := os.ReadFile(manifestPath); string(got) != string(badUTF8) {
		t.Fatalf("invalid UTF-8 manifest was modified: %q", got)
	}

	// UpdateAndroidManifest preserves existing file permissions on atomic replace.
	permOrig := "<manifest>\n  <activity>\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(manifestPath, []byte(permOrig), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(manifestPath, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<tag/>"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(manifestPath); err != nil || fi.Mode().Perm() != 0o640 {
		t.Fatalf("expected preserved mode 0640, got %v err=%v", fi.Mode().Perm(), err)
	}

	// UpdateAndroidManifest refuses lone, doubled-on-one-line, and out-of-place markers without modifying the file.
	for name, content := range map[string]string{
		"lone_outside":   "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n  </activity>\n</manifest>\n",
		"lone_inside":    "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"doubled_line":   "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. --><!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"cross_boundary": "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
	} {
		t.Run("refuse_"+name, func(t *testing.T) {
			if err := os.WriteFile(manifestPath, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<tag/>"); err == nil {
				t.Fatalf("%s: expected refusal error, got nil", name)
			}
			if got, _ := os.ReadFile(manifestPath); string(got) != content {
				t.Fatalf("%s: manifest was modified on refusal:\ngot =%q\nwant=%q", name, got, content)
			}
		})
	}
	// Multi-line <activity\n  android:name=".MainActivity"> tag accepts markers cleanly.
	multiline := "<manifest>\n  <activity\n    android:name=\".MainActivity\">\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(manifestPath, []byte(multiline), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<new/>"); err != nil {
		t.Fatalf("multiline activity tag wrongly refused: %v", err)
	}
	if got, _ := os.ReadFile(manifestPath); !strings.Contains(string(got), "<new/>") || strings.Contains(string(got), "<old/>") {
		t.Fatalf("multiline activity tag replacement failed: %q", got)
	}
}
