// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package cargomobile2_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/bicycle"
	"github.com/choism4/gouri/internal/port/cargomobile2/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

// TestMatchesRealCargoMobile2Oracle checks our Go M1 outputs verbatim against
// values produced by calling cargo-mobile2 0.22.5 public APIs directly.
func TestMatchesRealCargoMobile2Oracle(t *testing.T) {
	if got := config.FileName(); got != "mobile.toml" {
		t.Errorf("config.FileName = %q", got)
	}
	listCases := []struct {
		in   []string
		want string
	}{
		{[]string{"a"}, "a"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a", "b", "c"}, "a, b, and c"},
		{[]string{"a", "b", "c", "d"}, "a, b, c, and d"},
	}
	for _, tc := range listCases {
		if got := util.ListDisplay(tc.in); got != tc.want {
			t.Errorf("ListDisplay(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range [][2]string{
		{"app.tauri.com", "com.tauri.app"},
		{"localhost", "localhost"},
		{"a.b.c.d", "d.c.b.a"},
		{"", ""},
	} {
		if got := util.ReverseDomain(tc[0]); got != tc[1] {
			t.Errorf("ReverseDomain(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
	if got := util.FormatCommitMsg("abc123"); got != `Contains commits up to "abc123"` {
		t.Errorf("FormatCommitMsg = %q", got)
	}
	if got := util.PrependToPath("/opt/bin", "/usr/bin"); got != "/opt/bin:/usr/bin" {
		t.Errorf("PrependToPath = %q", got)
	}
	vtCases := []struct {
		in, val, err string
	}{
		{"1", "1.0.0", ""},
		{"1.2", "1.2.0", ""},
		{"1.2.3", "1.2.3", ""},
		{"+1.2", "1.2.0", ""},
		{"", "", `Failed to parse major version from "": cannot parse integer from empty string`},
		{"1.a", "", `Failed to parse minor version from "1.a": invalid digit found in string`},
		{"1.2.3.4", "", `Failed to parse version string "1.2.3.4": string must be in format <major>[.minor][.patch]`},
		{"4294967296", "", `Failed to parse major version from "4294967296": number too large to fit in target type`},
	}
	for _, tc := range vtCases {
		got, err := util.ParseVersionTriple(tc.in)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("VersionTriple(%q) err = %v, want %q", tc.in, err, tc.err)
			}
		} else if err != nil || got.String() != tc.val {
			t.Errorf("VersionTriple(%q) = %v err %v, want %q", tc.in, got, err, tc.val)
		}
	}
	vdCases := []struct {
		in, val, err string
	}{
		{"1", "1.0", ""},
		{"1.2", "1.2", ""},
		{"1.2.3", "", `Failed to parse version string "1.2.3": string must be in format <major>[.minor]`},
		{"+1.2", "1.2", ""},
		{"", "", `Failed to parse major version from "": cannot parse integer from empty string`},
		{"1.a", "", `Failed to parse minor version from "1.a": invalid digit found in string`},
		{"1.2.3.4", "", `Failed to parse version string "1.2.3.4": string must be in format <major>[.minor]`},
		{"4294967296", "", `Failed to parse major version from "4294967296": number too large to fit in target type`},
	}
	for _, tc := range vdCases {
		got, err := util.ParseVersionDouble(tc.in)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("VersionDouble(%q) err = %v, want %q", tc.in, err, tc.err)
			}
		} else if err != nil || got.String() != tc.val {
			t.Errorf("VersionDouble(%q) = %v err %v, want %q", tc.in, got, err, tc.val)
		}
	}
	if got := util.ExpandHomeForOS("~/foo/bar", "/home/u", "linux"); got != "/home/u/foo/bar" {
		t.Errorf("ExpandHome = %q", got)
	}
	if got := util.ContractHomeForOS("/home/u/foo/bar", "/home/u", "linux"); got != "~/foo/bar" {
		t.Errorf("ContractHome = %q", got)
	}
	if got := (&cm.EnvError{Var: "HOME"}).Error(); got != "The `HOME` environment variable isn't set, which is quite weird" {
		t.Errorf("EnvError = %q", got)
	}
	if got := (&cm.PromptError{Name: "Android", Kind: cm.PromptErrNoneDetected}).Error(); got != "Failed to prompt for Android device: No connected devices detected" {
		t.Errorf("PromptErrNone = %q", got)
	}
	if got := (&cm.PromptError{Name: "iOS", Kind: cm.PromptErrDetectionFailed, Err: errors.New("boom")}).Error(); got != "boom" {
		t.Errorf("PromptErrDet = %q", got)
	}
	if got := (&cm.PromptError{Name: "Android", Kind: cm.PromptErrPromptFailed, Err: errors.New("eof")}).Error(); got != "Failed to prompt for Android device: eof" {
		t.Errorf("PromptErrPrm = %q", got)
	}
	bike := bicycle.New(nil, nil, nil)
	if got, err := bike.Render("Hello {{name}}!", func(m *bicycle.JsonMap) { m.Insert("name", "World") }); err != nil || got != "Hello World!" {
		t.Errorf("bicycle render = %q err %v", got, err)
	}
	if _, err := bike.Render("Hello {{missing}}!", nil); err == nil {
		t.Error("expected strict missing error")
	}
	src := filepath.Join("templates", "platforms", "android-studio-asset-pack")
	acts, err := bicycle.Traverse(src, "/dest", bicycle.NoTransform, bicycle.DefaultTemplateExt)
	if err != nil {
		t.Fatal(err)
	}
	var gotActs []string
	for _, a := range acts {
		k, ext := "copy", ""
		if a.IsCreateDirectory() {
			k = "dir"
		} else if a.IsWriteTemplate() {
			k, ext = "tpl", "hbs"
		}
		gotActs = append(gotActs, k+":"+filepath.ToSlash(a.Dest)+":"+ext)
	}
	wantActs := []string{"dir:/dest:", "tpl:/dest/build.gradle:hbs"}
	if !reflect.DeepEqual(gotActs, wantActs) {
		t.Errorf("traverse_asset_pack = %v, want %v", gotActs, wantActs)
	}
	if _, err := util.NewLinkCall(util.LinkSymbolic, util.ClobberFileOrDirectory, "", "/tmp/dst", util.TargetDirectory); err == nil ||
		err.Error() != `Failed to create a symbolic link from "" to directory "/tmp/dst" (file and directory clobbering enabled): Neither the source nor target contained a file name.` {
		t.Errorf("ln missing filename err = %v", err)
	}

	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "Cargo.toml"), []byte("[package]\nname = \"demo\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[package.metadata.cargo-android]\nsupported = false\nvulkan-validation = false\napp-sources = [\"src/a\"]\n\n[package.metadata.cargo-apple]\nsupported = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := config.LoadMetadata(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Android.Supported || meta.Android.VulkanValidation == nil || *meta.Android.VulkanValidation || !reflect.DeepEqual(meta.Android.AppSources, []string{"src/a"}) || !meta.Apple.Supported {
		t.Errorf("metadata mismatch: %+v", meta)
	}
	if err := os.WriteFile(filepath.Join(tmp, "mobile.toml"), []byte("[app]\nname = \"demo\"\nidentifier = \"com.example.demo\"\n\n[apple]\ndevelopment-team = \"TEAM123\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, raw, found, err := config.LoadRaw(tmp)
	if err != nil || !found {
		t.Fatalf("LoadRaw found=%v err=%v", found, err)
	}
	cfg, err := config.FromRaw(tmp, raw)
	if err != nil {
		t.Fatal(err)
	}
	gotHelpers, err := cfg.BuildABike(nil).Render(
		`{{ident-no-last-part app.identifier}}|{{ident-last-part app.identifier}}|{{dot-to-slash app.identifier}}|{{snake-case app.name}}|{{escape-kotlin-keyword "com.in.app"}}|{{quote-and-join ["cafe\u0301"]}}`,
		nil,
	)
	if err != nil || gotHelpers != `com.example|demo|com/example/demo|demo|com.`+"`in`"+`.app|"cafe\u{301}"` {
		t.Errorf("build_a_bike_helpers = %q err %v, want real crate output", gotHelpers, err)
	}
}
