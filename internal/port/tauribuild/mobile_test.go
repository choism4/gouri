// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func strPtr(s string) *string { return &s }

func TestAndroidPackageEnvAndIOSDeploymentTarget(t *testing.T) {
	cases := []struct {
		id, wantPrefix, wantApp string
	}{
		{"com.example.app", "com_example", "app"},
		{"com.my-org.my_pkg.my-app_2", "com_my_1org_my_1pkg", "my_app_2"},
		{"single", "", "single"},
		{"a-b.c_d.e-f", "a_1b_c_1d", "e_f"},
	}
	for _, tc := range cases {
		p, a := AndroidPackageEnv(tc.id)
		if p != tc.wantPrefix || a != tc.wantApp {
			t.Errorf("AndroidPackageEnv(%q) = (%q, %q), want (%q, %q)", tc.id, p, a, tc.wantPrefix, tc.wantApp)
		}
	}
	dirs := AndroidPackageEnvDirectives("com.example.my-app")
	wantDirs := []string{
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_APP_NAME=my_app",
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_PREFIX=com_example",
	}
	if !slices.Equal(dirs, wantDirs) {
		t.Fatalf("directives = %v, want %v", dirs, wantDirs)
	}

	if d, ok := IOSDeploymentTargetDirective("aarch64-apple-ios", "15.0"); !ok || d != "cargo:rustc-env=IPHONEOS_DEPLOYMENT_TARGET=15.0" {
		t.Fatalf("ios directive = (%q, %v)", d, ok)
	}
	if _, ok := IOSDeploymentTargetDirective("aarch64-linux-android", "15.0"); ok {
		t.Fatal("non-ios triple should return ok=false")
	}
}

func TestExtensionToMimeType(t *testing.T) {
	cases := []struct {
		ext, want string
		ok        bool
	}{
		{"png", "image/png", true},
		{"JPG", "image/jpeg", true},
		{"jpeg", "image/jpeg", true},
		{"gif", "image/gif", true},
		{"bmp", "image/bmp", true},
		{"webp", "image/webp", true},
		{"svg", "image/svg+xml", true},
		{"ico", "image/x-icon", true},
		{"tiff", "image/tiff", true},
		{"tif", "image/tiff", true},
		{"heic", "image/heic", true},
		{"heif", "image/heif", false},
		{"mp4", "video/mp4", true},
		{"mov", "video/quicktime", true},
		{"avi", "video/x-msvideo", true},
		{"mkv", "video/x-matroska", true},
		{"mp3", "audio/mpeg", true},
		{"wav", "audio/wav", true},
		{"aac", "audio/aac", true},
		{"m4a", "audio/mp4", true},
		{"pdf", "application/pdf", true},
		{"txt", "text/plain", true},
		{"html", "text/html", true},
		{"htm", "text/html", true},
		{"json", "application/json", true},
		{"xml", "application/xml", true},
		{"rtf", "application/rtf", true},
		{"unknown", "", false},
	}
	// Fix heif expectation: upstream maps "heic" | "heif" => "image/heic".
	cases[11] = struct {
		ext, want string
		ok        bool
	}{"heif", "image/heic", true}

	for _, tc := range cases {
		got, ok := extensionToMimeType(tc.ext)
		if got != tc.want || ok != tc.ok {
			t.Errorf("extensionToMimeType(%q) = (%q, %v), want (%q, %v)", tc.ext, got, ok, tc.want, tc.ok)
		}
	}
}

func TestFileAssociationIntentFiltersAndManifest(t *testing.T) {
	// Empty associations is a no-op even when env var is set.
	if err := UpdateAndroidManifestFileAssociations(func(string) (string, bool) { return "/nonexistent", true }, nil); err != nil {
		t.Fatal(err)
	}

	viewOnly := []AndroidIntentAction{IntentActionView}
	out := generateFileAssociationIntentFilters([]FileAssociation{
		{
			Ext:                        []string{"md", "markdown"},
			MimeType:                   strPtr("text/markdown"),
			AndroidIntentActionFilters: &viewOnly,
		},
		{
			Ext: []string{"jpg", "jpeg"}, // deduplicated into single image/jpeg filter
		},
		{
			Ext: []string{"customext"}, // generic VIEW fallback
		},
	})
	if strings.Count(out, "<intent-filter>") != 3 {
		t.Fatalf("expected 3 intent-filters, got:\n%s", out)
	}
	if !strings.Contains(out, `<action android:name="android.intent.action.VIEW" />`) ||
		!strings.Contains(out, `<data android:mimeType="text/markdown" />`) ||
		!strings.Contains(out, `<data android:pathPattern=".*\\.md" />`) ||
		!strings.Contains(out, `<data android:mimeType="image/jpeg" />`) ||
		!strings.Contains(out, `<action android:name="android.intent.action.SEND" />`) ||
		!strings.Contains(out, `<action android:name="android.intent.action.SEND_MULTIPLE" />`) ||
		!strings.Contains(out, `<data android:pathPattern=".*\\.customext" />`) {
		t.Fatalf("missing expected filter elements:\n%s", out)
	}

	// End-to-end UpdateAndroidManifestFileAssociations.
	proj := t.TempDir()
	mdir := filepath.Join(proj, "app/src/main")
	if err := os.MkdirAll(mdir, 0o755); err != nil {
		t.Fatal(err)
	}
	mpath := filepath.Join(mdir, "AndroidManifest.xml")
	if err := os.WriteFile(mpath, []byte("<manifest>\n  <activity>\n  </activity>\n</manifest>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Empty associations with an existing manifest must NOT insert marker comments.
	if err := UpdateAndroidManifestFileAssociations(
		func(k string) (string, bool) {
			if k == "TAURI_ANDROID_PROJECT_PATH" {
				return proj, true
			}
			return "", false
		},
		nil,
	); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := os.ReadFile(mpath)
	if strings.Contains(string(unchanged), "AUTO-GENERATED") {
		t.Fatalf("empty associations should not edit manifest: %s", unchanged)
	}
	err := UpdateAndroidManifestFileAssociations(
		func(k string) (string, bool) {
			if k == "TAURI_ANDROID_PROJECT_PATH" {
				return proj, true
			}
			return "", false
		},
		[]FileAssociation{{Ext: []string{"png"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(mpath)
	if !strings.Contains(string(got), "tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE.") ||
		!strings.Contains(string(got), `android:mimeType="image/png"`) {
		t.Fatalf("manifest not updated properly: %s", got)
	}
}

func TestGenerateGradleFiles(t *testing.T) {
	proj := t.TempDir()
	appDir := filepath.Join(proj, "app")
	if err := os.Mkdir(appDir, 0o755); err != nil {
		t.Fatal(err)
	}

	env := []string{
		"UNRELATED=1",
		"DEP_TAURI_ANDROID_LIBRARY_PATH=/path//to/./tauri/mobile/android",
		`DEP_MY_PLUGIN_ANDROID_LIBRARY_PATH=/경로/with "quote" \slash/`,
		"DEP_NO_EQUALS",
	}
	dirs, err := GenerateGradleFiles(proj, env)
	if err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(proj, "tauri.settings.gradle")
	buildPath := filepath.Join(appDir, "tauri.build.gradle.kts")
	if !slices.Equal(dirs, []string{"cargo:rerun-if-changed=" + settingsPath, "cargo:rerun-if-changed=" + buildPath}) {
		t.Fatalf("directives = %v", dirs)
	}

	settings, _ := os.ReadFile(settingsPath)
	wantSettings := "// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n" +
		"include ':tauri-android'\n" +
		"project(':tauri-android').projectDir = new File(\"/path/to/tauri/mobile/android\")\n" +
		"include ':my-plugin'\n" +
		"project(':my-plugin').projectDir = new File(\"/경로/with \\\"quote\\\" \\\\slash\")\n"
	if string(settings) != wantSettings {
		t.Fatalf("settings mismatch:\ngot =%q\nwant=%q", string(settings), wantSettings)
	}

	build, _ := os.ReadFile(buildPath)
	wantBuild := "// THIS IS AN AUTOGENERATED FILE. DO NOT EDIT THIS FILE DIRECTLY.\n" +
		"val implementation = configurations.getByName(\"implementation\")\n" +
		"dependencies {\n" +
		"  implementation(\"androidx.lifecycle:lifecycle-process:2.10.0\")\n" +
		"  implementation(project(\":tauri-android\"))\n" +
		"  implementation(project(\":my-plugin\"))\n" +
		"}"
	if string(build) != wantBuild {
		t.Fatalf("build mismatch:\ngot =%q\nwant=%q", string(build), wantBuild)
	}

	// Repeated identical run preserves mtime.
	old := time.Date(2020, 4, 5, 6, 7, 8, 0, time.UTC)
	if err := os.Chtimes(settingsPath, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateGradleFiles(proj, env); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(settingsPath)
	if !fi.ModTime().Equal(old) {
		t.Fatalf("identical gradle file should not rewrite: %v vs %v", fi.ModTime(), old)
	}

	// Missing app/ dir returns error naming tauri.build.gradle.kts.
	emptyProj := t.TempDir()
	if _, err := GenerateGradleFiles(emptyProj, nil); err == nil || !strings.Contains(err.Error(), "failed to write tauri.build.gradle.kts") {
		t.Fatalf("expected tauri.build.gradle.kts write error, got %v", err)
	}

	// rustDebugString control, decomposed accent, NBSP, and null formatting matches Rust {:?}.
	if got := rustDebugString("a\x00b\tc\rd\ne'f"); got != `"a\0b\tc\rd\ne'f"` {
		t.Fatalf("rustDebugString = %q", got)
	}
	if got := rustDebugString("e\u0301 \u00a0 café 경로"); got != `"e\u{301} \u{a0} café 경로"` {
		t.Fatalf("rustDebugString unicode = %q", got)
	}
}

func TestOSJoinPathForOS(t *testing.T) {
	cases := []struct {
		base, elem, goos, want string
	}{
		{"C:", "x", "windows", "C:x"},
		{"c:", "x", "windows", "c:x"},
		{"C:/x/", "y", "windows", "C:/x/y"},
		{`C:\x`, "y", "windows", `C:\x\y`},
		{`C:\x\`, "y", "windows", `C:\x\y`},
		{"", "x", "windows", "x"},
		{"/a", "b", "linux", "/a/b"},
		{"/a/", "b", "linux", "/a/b"},
		{"C:", "x", "linux", "C:/x"},
	}
	for _, tc := range cases {
		if got := osJoinPathForOS(tc.base, tc.elem, tc.goos); got != tc.want {
			t.Errorf("osJoinPathForOS(%q, %q, %q) = %q, want %q", tc.base, tc.elem, tc.goos, got, tc.want)
		}
	}
}

// TestDifferentialAgainstRealTauriBuild runs when GOURI_REAL_TAURI_BUILD_HARNESS
// points to a Rust binary compiled directly against the published tauri-build 2.7.6 crate.
func TestDifferentialAgainstRealTauriBuild(t *testing.T) {
	bin := os.Getenv("GOURI_REAL_TAURI_BUILD_HARNESS")
	if bin == "" {
		t.Skip("set GOURI_REAL_TAURI_BUILD_HARNESS to compare against real tauri-build 2.7.6")
	}

	type gradleCase struct {
		name string
		deps []string
	}
	gCases := []gradleCase{
		{"none", nil},
		{"one_tauri", []string{"DEP_TAURI_ANDROID_LIBRARY_PATH=/path//to/./tauri"}},
		{"many_non_ascii_and_quotes", []string{
			"DEP_TAURI_ANDROID_LIBRARY_PATH=/opt/tauri/mobile/android",
			`DEP_MY_PLUGIN_ANDROID_LIBRARY_PATH=/경로/café "q" \s/`,
			"DEP_SECOND_ONE_ANDROID_LIBRARY_PATH=/a/../b/./c/",
		}},
	}
	for _, gc := range gCases {
		t.Run("gradle_"+gc.name, func(t *testing.T) {
			rProj, gProj := t.TempDir(), t.TempDir()
			for _, p := range []string{rProj, gProj} {
				if err := os.MkdirAll(filepath.Join(p, "app"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(bin, "gradle", rProj)
			cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, gc.deps...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("real harness failed: %v stderr=%s", err, stderr.String())
			}
			gDirs, err := GenerateGradleFiles(gProj, gc.deps)
			if err != nil {
				t.Fatalf("Go GenerateGradleFiles: %v", err)
			}
			for _, rel := range []string{"tauri.settings.gradle", "app/tauri.build.gradle.kts"} {
				rb, _ := os.ReadFile(filepath.Join(rProj, rel))
				gb, _ := os.ReadFile(filepath.Join(gProj, rel))
				if !bytes.Equal(rb, gb) {
					t.Fatalf("%s mismatch:\nrust=%q\ngo  =%q", rel, rb, gb)
				}
			}
			rLines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			norm := func(in []string, dir string) []string {
				out := make([]string, len(in))
				for i, s := range in {
					out[i] = strings.ReplaceAll(s, dir, "__PROJ__")
				}
				return out
			}
			if !slices.Equal(norm(rLines, rProj), norm(gDirs, gProj)) {
				rj, _ := json.Marshal(norm(rLines, rProj))
				gj, _ := json.Marshal(norm(gDirs, gProj))
				t.Fatalf("directives mismatch:\nrust=%s\ngo  =%s", rj, gj)
			}

			// Repeated run preserves mtime on both.
			old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
			for _, p := range []string{rProj, gProj} {
				os.Chtimes(filepath.Join(p, "tauri.settings.gradle"), old, old)
				os.Chtimes(filepath.Join(p, "app/tauri.build.gradle.kts"), old, old)
			}
			cmd2 := exec.Command(bin, "gradle", rProj)
			cmd2.Env = append([]string{"PATH=" + os.Getenv("PATH")}, gc.deps...)
			if err := cmd2.Run(); err != nil {
				t.Fatalf("real harness repeat: %v", err)
			}
			if _, err := GenerateGradleFiles(gProj, gc.deps); err != nil {
				t.Fatalf("Go repeat: %v", err)
			}
			for _, p := range []string{rProj, gProj} {
				for _, rel := range []string{"tauri.settings.gradle", "app/tauri.build.gradle.kts"} {
					fi, _ := os.Stat(filepath.Join(p, rel))
					if !fi.ModTime().Equal(old) {
						t.Fatalf("%s/%s mtime changed on repeat: %v", p, rel, fi.ModTime())
					}
				}
			}
		})
	}

	// Lone marker is refused by UpdateAndroidManifest (safety departure) while leaving the file untouched.
	t.Run("manifest_missing_closing_marker_refused", func(t *testing.T) {
		gProj := t.TempDir()
		d := filepath.Join(gProj, "app/src/main")
		os.MkdirAll(d, 0o755)
		bad := "<manifest>\n  <!-- tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE. -->\n  <activity>\n  </activity>\n</manifest>\n"
		mpath := filepath.Join(d, "AndroidManifest.xml")
		os.WriteFile(mpath, []byte(bad), 0o644)
		err := UpdateAndroidManifestFileAssociations(func(k string) (string, bool) {
			if k == "TAURI_ANDROID_PROJECT_PATH" {
				return gProj, true
			}
			return "", false
		}, []FileAssociation{{Ext: []string{"txt"}}})
		if err == nil {
			t.Fatal("expected refusal for lone marker, got nil")
		}
		if got, _ := os.ReadFile(mpath); string(got) != bad {
			t.Fatalf("manifest modified on refusal: %q", got)
		}
	})

	mCases := []struct {
		name     string
		manifest string
		assoc    []FileAssociation
	}{
		{"plain_user_edited", "<manifest>\n  <activity>\n    <!-- keep me -->\n  </activity>\n</manifest>\n", []FileAssociation{{Ext: []string{"png"}}}},
		{"crlf", "<manifest>\r\n  <activity>\r\n  </activity>\r\n</manifest>\r\n", []FileAssociation{{Ext: []string{"pdf"}}}},
		{"existing_markers_replaced", "<manifest>\n  <activity>\n    <!-- tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE. -->\n    <old/>\n    <!-- tauri-file-associations. AUTO-GENERATED. DO NOT REMOVE. -->\n    <!-- keep -->\n  </activity>\n</manifest>\n", []FileAssociation{{Ext: []string{"customext"}}}},
		{"explicit_mime_and_actions", "<manifest>\n  <activity>\n  </activity>\n</manifest>\n", []FileAssociation{{Ext: []string{"md"}, MimeType: strPtr("text/markdown"), AndroidIntentActionFilters: func() *[]AndroidIntentAction { a := []AndroidIntentAction{IntentActionView}; return &a }()}}},
	}
	for _, mc := range mCases {
		t.Run("manifest_"+mc.name, func(t *testing.T) {
			rProj, gProj := t.TempDir(), t.TempDir()
			for _, p := range []string{rProj, gProj} {
				d := filepath.Join(p, "app/src/main")
				os.MkdirAll(d, 0o755)
				os.WriteFile(filepath.Join(d, "AndroidManifest.xml"), []byte(mc.manifest), 0o644)
			}
			// Serialize spec as JSON for the Rust harness.
			type rawAssoc struct {
				Ext                        []string  `json:"ext"`
				MimeType                   *string   `json:"mimeType,omitempty"`
				AndroidIntentActionFilters *[]string `json:"androidIntentActionFilters,omitempty"`
			}
			raw := make([]rawAssoc, len(mc.assoc))
			for i, a := range mc.assoc {
				raw[i].Ext = a.Ext
				raw[i].MimeType = a.MimeType
				if a.AndroidIntentActionFilters != nil {
					ss := make([]string, len(*a.AndroidIntentActionFilters))
					for j, act := range *a.AndroidIntentActionFilters {
						switch act {
						case IntentActionSend:
							ss[j] = "send"
						case IntentActionSendMultiple:
							ss[j] = "sendMultiple"
						case IntentActionView:
							ss[j] = "view"
						}
					}
					raw[i].AndroidIntentActionFilters = &ss
				}
			}
			specJSON, _ := json.Marshal(raw)
			cmd := exec.Command(bin, "manifest", string(specJSON))
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "TAURI_ANDROID_PROJECT_PATH=" + rProj}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("real manifest harness failed: %v stderr=%s", err, stderr.String())
			}
			err := UpdateAndroidManifestFileAssociations(func(k string) (string, bool) {
				if k == "TAURI_ANDROID_PROJECT_PATH" {
					return gProj, true
				}
				return "", false
			}, mc.assoc)
			if err != nil {
				t.Fatalf("Go UpdateAndroidManifestFileAssociations: %v", err)
			}
			rb, _ := os.ReadFile(filepath.Join(rProj, "app/src/main/AndroidManifest.xml"))
			gb, _ := os.ReadFile(filepath.Join(gProj, "app/src/main/AndroidManifest.xml"))
			if !bytes.Equal(rb, gb) {
				t.Fatalf("manifest mismatch:\nrust=%q\ngo  =%q", rb, gb)
			}
		})
	}
}
