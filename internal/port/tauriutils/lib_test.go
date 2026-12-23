// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	if fi, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("stat updated manifest failed: %v", err)
	} else if runtime.GOOS == "windows" {
		// Windows does not store Unix group/other bits (-rw-rw-rw- vs -r--r--r--);
		// verify the file remains writable here and check read-only preservation below.
		if fi.Mode().Perm()&0o200 == 0 {
			t.Fatalf("expected updated writable manifest to remain writable on Windows, got %v", fi.Mode().Perm())
		}
	} else if fi.Mode().Perm() != 0o640 {
		t.Fatalf("expected preserved mode 0640, got %v", fi.Mode().Perm())
	}

	// UpdateAndroidManifest refuses lone, doubled-on-one-line, and out-of-place markers without modifying the file.
	for name, content := range map[string]string{
		"lone_outside":           "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n  </activity>\n</manifest>\n",
		"lone_no_tag":            "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n</manifest>\n",
		"lone_inside":            "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"doubled_line":           "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. --><!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"cross_boundary":         "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"cross_open":             "<manifest>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"cross_selfclose":        "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <activity/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n",
		"quoted_gt_before_cross": "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <meta-data android:value=\"a > b\"/>\n  </activity>\n  <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n</manifest>\n",
		"marker_in_cdata":        "<manifest>\n<application>\n<activity>\n<![CDATA[<!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->]]>\n<keep/>\n</activity>\n</application>\n</manifest>\n",
		"marker_in_pi":           "<manifest>\n<application>\n<activity>\n<?note <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->?>\n<keep/>\n</activity>\n</application>\n</manifest>\n",
		"marker_in_attr":         "<manifest>\n<application>\n<activity android:label=\"<!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\">\n<keep/>\n</activity>\n</application>\n</manifest>\n",
		"marker_in_comment_text": "<manifest>\n<application>\n<activity>\n<!-- extra <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n<keep/>\n</activity>\n</application>\n</manifest>\n",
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

	// Empty TAURI_ANDROID_PROJECT_PATH is refused instead of building a relative path.
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": ""}), "blk", "activity", "<x/>"); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("expected empty TAURI_ANDROID_PROJECT_PATH refusal, got %v", err)
	}

	// Three markers are refused without modifying the file.
	three := "<manifest>\n  <activity>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <a/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(manifestPath, []byte(three), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<x/>"); err == nil {
		t.Fatal("expected refusal for three markers, got nil")
	}
	if got, _ := os.ReadFile(manifestPath); string(got) != three {
		t.Fatalf("three-marker manifest modified on refusal: %q", got)
	}

	// Marker inside a closing tag spanning lines with extra text and doubled marker across comment.
	twoSameLineComment := "<manifest>\n  <activity>\n    <!-- a --><!-- blk. AUTO-GENERATED. DO NOT REMOVE. --><!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"
	if err := os.WriteFile(manifestPath, []byte(twoSameLineComment), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAndroidManifest(lookup(map[string]string{"TAURI_ANDROID_PROJECT_PATH": proj}), "blk", "activity", "<x/>"); err == nil {
		t.Fatal("expected refusal for two markers on one line after comment, got nil")
	}
}

func TestUpdateAndroidManifestScannerForms(t *testing.T) {
	lookup := func(proj string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			if k == "TAURI_ANDROID_PROJECT_PATH" {
				return proj, true
			}
			return "", false
		}
	}

	cases := []struct {
		name     string
		manifest string
	}{
		{"activity_with_metadata", "<manifest>\n  <activity android:name=\".MainActivity\"><meta-data android:name=\"a\" android:value=\"b\"/>\n  </activity>\n</manifest>\n"},
		{"activity_with_intent_filter", "<manifest>\n  <activity android:name=\".MainActivity\"><intent-filter><action android:name=\"x\"/></intent-filter>\n  </activity>\n</manifest>\n"},
		{"activity_with_comment_selfclose", "<manifest>\n  <activity android:name=\".MainActivity\"> <!-- see <x/> -->\n  </activity>\n</manifest>\n"},
		{"uses_permission_application_activity", "<manifest>\n  <uses-permission android:name=\"p\"/><application><activity android:name=\".A\">\n  </activity></application>\n</manifest>\n"},
		{"selfclosed_activity_then_open", "<manifest>\n  <activity android:name=\".B\"/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"empty_activity_then_open", "<manifest>\n  <activity android:name=\".B\"></activity><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_attr", "<manifest>\n  <activity android:label=\"a > b\" android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_single_attr", "<manifest>\n  <meta-data android:value='x > <activity>'/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_preceding_tag", "<manifest>\n  <meta-data android:value=\"x > <activity>\"/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"commented_out_activity", "<manifest>\n  <!-- <activity android:name=\".Ghost\"> -->\n  <activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"activity_alias_and_space_close", "<manifest>\n  <activity-alias android:name=\".Alias\"/>\n  <activity android:name=\".A\">\n  </activity>\n  <activity android:name=\".B\">\n  </activity >\n</manifest>\n"},
		{"selfclosed_multiline_activity", "<manifest>\n  <activity\n    android:name=\".B\"/>\n  <activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"cdata_and_pi", "<manifest>\n  <?xml version=\"1.0\"?>\n  <activity android:name=\".A\"><![CDATA[<activity/>]]>\n  </activity>\n</manifest>\n"},
		{"multiline_comment_and_markers", "<manifest>\n  <activity android:name=\".A\">\n    <!-- line1\n    line2 -->\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"},
		{"marker_on_prev_line_then_multiline_tag", "<manifest>\n  <activity android:name=\".A\">\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. --> <meta-data\n      android:name=\"x\" android:value=\"y\"/> <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"},
		{"crlf_with_metadata", "<manifest>\r\n  <activity android:name=\".A\"><meta-data android:name=\"a\" android:value=\"b\"/>\r\n  </activity>\r\n</manifest>\r\n"},
		{"marker_block_with_cdata_pi_and_quoted_gt", "<manifest>\n  <activity android:name=\".A\">\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <![CDATA[x > <activity>]]>\n    <?pi x > <activity>?>\n    <meta-data android:value=\"a > <activity>\"/>\n    <meta-data android:value='a > <activity>'/>\n    </activity/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := t.TempDir()
			mdir := filepath.Join(proj, "app/src/main")
			if err := os.MkdirAll(mdir, 0o755); err != nil {
				t.Fatal(err)
			}
			mpath := filepath.Join(mdir, "AndroidManifest.xml")
			if err := os.WriteFile(mpath, []byte(tc.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			// Run 1: insert (or replace if pre-seeded).
			if err := UpdateAndroidManifest(lookup(proj), "blk", "activity", "<first/>"); err != nil {
				t.Fatalf("run 1 failed: %v", err)
			}
			got1, err := os.ReadFile(mpath)
			if err != nil {
				t.Fatal(err)
			}
			want1 := insertIntoXML(tc.manifest, "blk", "activity", "<first/>")
			if string(got1) != want1 {
				t.Fatalf("run 1 mismatch:\ngot =%q\nwant=%q", string(got1), want1)
			}

			// Run 2: replace with different content.
			if err := UpdateAndroidManifest(lookup(proj), "blk", "activity", "<second/>"); err != nil {
				t.Fatalf("run 2 failed: %v", err)
			}
			got2, err := os.ReadFile(mpath)
			if err != nil {
				t.Fatal(err)
			}
			want2 := insertIntoXML(string(got1), "blk", "activity", "<second/>")
			if string(got2) != want2 {
				t.Fatalf("run 2 mismatch:\ngot =%q\nwant=%q", string(got2), want2)
			}

			// Run 3: repeat identical content (idempotent, mtime preserved).
			old := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
			if err := os.Chtimes(mpath, old, old); err != nil {
				t.Fatal(err)
			}
			if err := UpdateAndroidManifest(lookup(proj), "blk", "activity", "<second/>"); err != nil {
				t.Fatalf("run 3 failed: %v", err)
			}
			fi, err := os.Stat(mpath)
			if err != nil {
				t.Fatal(err)
			}
			if !fi.ModTime().Equal(old) {
				t.Fatalf("run 3 rewrote identical manifest: %v vs %v", fi.ModTime(), old)
			}
		})
	}
}

func TestWriteFileAtomicSymlinkAndReadOnly(t *testing.T) {
	realDir := t.TempDir()
	linkDir := t.TempDir()
	realFile := filepath.Join(realDir, "real.xml")
	proj := t.TempDir()
	mdir := filepath.Join(proj, "app/src/main")
	if err := os.MkdirAll(mdir, 0o755); err != nil {
		t.Fatal(err)
	}
	lookup := func(k string) (string, bool) {
		if k == "TAURI_ANDROID_PROJECT_PATH" {
			return proj, true
		}
		return "", false
	}

	t.Run("symlink", func(t *testing.T) {
		// Symlink to a real file stays a symlink and updates the real target.
		linkFile := filepath.Join(linkDir, "AndroidManifest.xml")
		if err := os.WriteFile(realFile, []byte("before"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realFile, linkFile); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := WriteIfChanged(linkFile, []byte("after")); err != nil {
			t.Fatalf("WriteIfChanged through symlink failed: %v", err)
		}
		linfo, err := os.Lstat(linkFile)
		if err != nil {
			t.Fatal(err)
		}
		if linfo.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected %s to remain a symlink, got mode %v", linkFile, linfo.Mode())
		}
		gotReal, _ := os.ReadFile(realFile)
		if string(gotReal) != "after" {
			t.Fatalf("real target not updated: got %q, want %q", gotReal, "after")
		}

		// UpdateAndroidManifest through a symlink preserves the symlink too.
		origXML := "<manifest>\n  <activity>\n  </activity>\n</manifest>\n"
		if err := os.WriteFile(realFile, []byte(origXML), 0o644); err != nil {
			t.Fatal(err)
		}
		manifestLink := filepath.Join(mdir, "AndroidManifest.xml")
		if err := os.Symlink(realFile, manifestLink); err != nil {
			t.Fatal(err)
		}
		if err := UpdateAndroidManifest(lookup, "blk", "activity", "<tag/>"); err != nil {
			t.Fatalf("UpdateAndroidManifest through symlink failed: %v", err)
		}
		if li, err := os.Lstat(manifestLink); err != nil || li.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("manifest symlink was replaced: mode=%v err=%v", li.Mode(), err)
		}
		if got, _ := os.ReadFile(realFile); !strings.Contains(string(got), "<tag/>") {
			t.Fatalf("real manifest target not updated: %q", got)
		}

		// Symlink inside a non-writable directory updates the writable real target
		// because the temporary file is created beside the target, not the link.
		if runtime.GOOS != "windows" && os.Geteuid() != 0 {
			roLinkDir := t.TempDir()
			roLink := filepath.Join(roLinkDir, "link.xml")
			if err := os.Symlink(realFile, roLink); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(roLinkDir, 0o555); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(roLinkDir, 0o755)
			if err := WriteIfChanged(roLink, []byte("via-ro-link-dir")); err != nil {
				t.Fatalf("WriteIfChanged through symlink in read-only dir failed: %v", err)
			}
			if got, _ := os.ReadFile(realFile); string(got) != "via-ro-link-dir" {
				t.Fatalf("real target not updated via read-only link dir: %q", got)
			}
		}

		// Dangling symlink is refused by WriteIfChanged and never silently replaced.
		dangling := filepath.Join(linkDir, "dangling.xml")
		if err := os.Symlink(filepath.Join(realDir, "missing.xml"), dangling); err != nil {
			t.Fatal(err)
		}
		if err := WriteIfChanged(dangling, []byte("hello")); err == nil || !strings.Contains(err.Error(), "resolve symlink") {
			t.Fatalf("expected dangling symlink error, got %v", err)
		}
		if li, err := os.Lstat(dangling); err != nil || li.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("dangling symlink was replaced: mode=%v err=%v", li.Mode(), err)
		}
	})

	t.Run("readonly", func(t *testing.T) {
		// Read-only file (0444) is refused when content changes, untouched, and keeps read-only attribute.
		if os.Geteuid() == 0 {
			t.Skip("skipping 0444 write refusal test as root")
		}
		ro := filepath.Join(realDir, "readonly.xml")
		roContent := "<manifest>\n  <activity>\n  </activity>\n</manifest>\n"
		if err := os.WriteFile(ro, []byte(roContent), 0o444); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(ro, 0o644)
		if err := WriteIfChanged(ro, []byte("changed")); err == nil {
			t.Fatal("expected WriteIfChanged to refuse 0444 file")
		}
		if got, _ := os.ReadFile(ro); string(got) != roContent {
			t.Fatalf("0444 file was modified: %q", got)
		}
		if fi, err := os.Stat(ro); err != nil || fi.Mode().Perm()&0o222 != 0 {
			t.Fatalf("expected read-only attribute kept on %s, got mode=%v err=%v", ro, fi.Mode(), err)
		}
		// Identical content on a 0444 file is a no-op and returns nil.
		if err := WriteIfChanged(ro, []byte(roContent)); err != nil {
			t.Fatalf("expected identical WriteIfChanged on 0444 file to succeed, got %v", err)
		}
		roManifest := filepath.Join(mdir, "AndroidManifest.xml")
		_ = os.Remove(roManifest)
		if err := os.WriteFile(roManifest, []byte(roContent), 0o444); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(roManifest, 0o644)
		if err := UpdateAndroidManifest(lookup, "blk", "activity", "<tag/>"); err == nil {
			t.Fatal("expected UpdateAndroidManifest to refuse 0444 manifest")
		}
		if got, _ := os.ReadFile(roManifest); string(got) != roContent {
			t.Fatalf("0444 manifest was modified: %q", got)
		}
		if fi, err := os.Stat(roManifest); err != nil || fi.Mode().Perm()&0o222 != 0 {
			t.Fatalf("expected read-only attribute kept on %s, got mode=%v err=%v", roManifest, fi.Mode(), err)
		}
	})
}

// TestDifferentialAgainstRealTauriUtils compares UpdateAndroidManifest byte-for-byte
// against the unmodified tauri-utils 2.10.4 update_android_manifest binary on runs 1, 2, and 3.
func TestDifferentialAgainstRealTauriUtils(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_TAURI_UTILS_HARNESS")
	if bin == "" {
		t.Skip("set GOURI_REAL_TAURI_UTILS_HARNESS to compare against real tauri-utils 2.10.4")
	}

	forms := []struct {
		name     string
		manifest string
	}{
		{"activity_with_metadata", "<manifest>\n  <activity android:name=\".MainActivity\"><meta-data android:name=\"a\" android:value=\"b\"/>\n  </activity>\n</manifest>\n"},
		{"activity_with_intent_filter", "<manifest>\n  <activity android:name=\".MainActivity\"><intent-filter><action android:name=\"x\"/></intent-filter>\n  </activity>\n</manifest>\n"},
		{"activity_with_comment_selfclose", "<manifest>\n  <activity android:name=\".MainActivity\"> <!-- see <x/> -->\n  </activity>\n</manifest>\n"},
		{"uses_permission_application_activity", "<manifest>\n  <uses-permission android:name=\"p\"/><application><activity android:name=\".A\">\n  </activity></application>\n</manifest>\n"},
		{"selfclosed_activity_then_open", "<manifest>\n  <activity android:name=\".B\"/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"empty_activity_then_open", "<manifest>\n  <activity android:name=\".B\"></activity><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_attr", "<manifest>\n  <activity android:label=\"a > b\" android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_single_attr", "<manifest>\n  <meta-data android:value='x > <activity>'/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"quoted_gt_in_preceding_tag", "<manifest>\n  <meta-data android:value=\"x > <activity>\"/><activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"commented_out_activity", "<manifest>\n  <!-- <activity android:name=\".Ghost\"> -->\n  <activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"commented_half_activity", "<manifest>\n  <!-- was:\n  </activity>\n  -->\n  <activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"activity_alias_and_space_close", "<manifest>\n  <activity-alias android:name=\".Alias\"/>\n  <activity android:name=\".A\">\n  </activity>\n  <activity android:name=\".B\">\n  </activity >\n</manifest>\n"},
		{"selfclosed_multiline_activity", "<manifest>\n  <activity\n    android:name=\".B\"/>\n  <activity android:name=\".A\">\n  </activity>\n</manifest>\n"},
		{"cdata_and_pi", "<manifest>\n  <?xml version=\"1.0\"?>\n  <activity android:name=\".A\"><![CDATA[<activity/>]]>\n  </activity>\n</manifest>\n"},
		{"multiline_comment_and_markers", "<manifest>\n  <activity android:name=\".A\">\n    <!-- line1\n    line2 -->\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"},
		{"crlf_with_metadata", "<manifest>\r\n  <activity android:name=\".A\"><meta-data android:name=\"a\" android:value=\"b\"/>\r\n  </activity>\r\n</manifest>\r\n"},
		{"two_activities_with_blocks", "<manifest>\n  <activity android:name=\".A\">\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n  <activity android:name=\".B\">\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- blk. AUTO-GENERATED. DO NOT REMOVE. -->\n  </activity>\n</manifest>\n"},
	}

	for _, tc := range forms {
		t.Run(tc.name, func(t *testing.T) {
			rProj, gProj := t.TempDir(), t.TempDir()
			for _, p := range []string{rProj, gProj} {
				d := filepath.Join(p, "app/src/main")
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, "AndroidManifest.xml"), []byte(tc.manifest), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for step, payload := range []string{"<first/>", "<second/>", "<second/>"} {
				cmd := exec.Command(bin, "blk", "activity", payload)
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TAURI_ANDROID_PROJECT_PATH=" + rProj}
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("run %d real oracle failed: %v out=%s", step+1, err, out)
				}
				err := UpdateAndroidManifest(func(k string) (string, bool) {
					if k == "TAURI_ANDROID_PROJECT_PATH" {
						return gProj, true
					}
					return "", false
				}, "blk", "activity", payload)
				if err != nil {
					t.Fatalf("run %d Go UpdateAndroidManifest failed: %v", step+1, err)
				}
				rb, _ := os.ReadFile(filepath.Join(rProj, "app/src/main/AndroidManifest.xml"))
				gb, _ := os.ReadFile(filepath.Join(gProj, "app/src/main/AndroidManifest.xml"))
				if !bytes.Equal(rb, gb) {
					t.Fatalf("run %d mismatch:\nrust=%q\ngo  =%q", step+1, rb, gb)
				}
			}
		})
	}
}
