// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Unit tests for cargo-mobile2 config, target discovery, reserved names, and utils.

package app_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cm "github.com/choism4/gouri/internal/port/cargomobile2"
	"github.com/choism4/gouri/internal/port/cargomobile2/android"
	"github.com/choism4/gouri/internal/port/cargomobile2/apple"
	applecfg "github.com/choism4/gouri/internal/port/cargomobile2/apple/config"
	"github.com/choism4/gouri/internal/port/cargomobile2/config/app"
	"github.com/choism4/gouri/internal/port/cargomobile2/reserved_names"
	"github.com/choism4/gouri/internal/port/cargomobile2/util"
)

func strPtr(s string) *string { return &s }

func TestAndroidAndAppleTargets(t *testing.T) {
	at := android.All()
	if len(at) != 4 {
		t.Fatalf("android targets = %d, want 4", len(at))
	}
	if at[0].Key != "aarch64" || at[1].Key != "armv7" || at[2].Key != "i686" || at[3].Key != "x86_64" {
		t.Errorf("android key order wrong: %v", android.NameList())
	}
	armv7, ok := android.ForABI("armeabi-v7a")
	if !ok || armv7.ClangTriple() != "armv7a-linux-androideabi" || armv7.BinutilsTriple() != "arm-linux-androideabi" {
		t.Errorf("armv7 overrides wrong: %+v", armv7)
	}
	if armv7.ArchUpperCamelCase() != "Arm" {
		t.Errorf("ArchUpperCamelCase = %q", armv7.ArchUpperCamelCase())
	}

	got, err := cm.GetTargets(android.TargetSet{}, nil, nil)
	if err != nil || len(got) != 1 || got[0].Key != "aarch64" {
		t.Errorf("default android target: %v %v", got, err)
	}
	if _, err := cm.GetTargets(android.TargetSet{}, []string{"bogus"}, nil); err == nil {
		t.Error("expected error for invalid android target")
	}

	it := apple.All()
	if len(it) != 3 || it[0].Key != "aarch64" || it[1].Key != "aarch64-sim" || it[2].Key != "x86_64" {
		t.Errorf("apple key order wrong: %v", apple.NameList())
	}
	sim, ok := apple.ForArch("arm64e-sim")
	if !ok || sim.Triple != "aarch64-apple-ios-sim" {
		t.Errorf("apple alias lookup wrong: %+v %v", sim, ok)
	}
	if !apple.MacOS().IsMacOS() {
		t.Error("MacOS().IsMacOS() should be true")
	}
}

func TestAppAndPlatformConfigValidation(t *testing.T) {
	root := t.TempDir()

	if _, err := app.FromRaw("relative/path", app.Raw{Name: "a", Identifier: "com.example.a"}); err == nil {
		t.Error("expected error for relative rootDir")
	}
	if _, err := app.FromRaw(root, app.Raw{Name: "a", Identifier: "com.example.a", AssetDir: strPtr("../escape")}); err == nil {
		t.Error("expected error for assetDir outside root")
	}

	aHyphen, err := app.FromRaw(root, app.Raw{Name: "my-app", Identifier: "com.example.my-app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := android.FromRaw(aHyphen, nil); err == nil || !strings.Contains(err.Error(), "hyphens") {
		t.Errorf("expected android hyphen error, got %v", err)
	}

	aUnder, err := app.FromRaw(root, app.Raw{Name: "my-app", Identifier: "com.example.my_app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applecfg.FromRaw(aUnder, &applecfg.Raw{DevelopmentTeam: strPtr("ABC")}); err == nil || !strings.Contains(err.Error(), "underscores") {
		t.Errorf("expected apple underscore error, got %v", err)
	}

	aOK, err := app.FromRaw(root, app.Raw{Name: "my-app", Identifier: "com.in.example"})
	if err != nil {
		t.Fatal(err)
	}
	if got := aOK.AndroidIdentifierEscapeKotlinKeyword(); got != "com.`in`.example" {
		t.Errorf("escaped = %q", got)
	}
	if _, err := android.FromRaw(aOK, &android.Raw{ProjectDir: strPtr("gen/my app")}); err == nil || !strings.Contains(err.Error(), "spaces") {
		t.Errorf("expected spaces error, got %v", err)
	}
	// Safety check: project-dir outside app root must be rejected on both Android and Apple.
	if _, err := android.FromRaw(aOK, &android.Raw{ProjectDir: strPtr("../outside")}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Errorf("expected android outside-root error, got %v", err)
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), ProjectDir: strPtr("../outside")}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Errorf("expected apple outside-root error, got %v", err)
	}

	if _, err := applecfg.FromRaw(aOK, nil); err == nil || !strings.Contains(err.Error(), "must be specified") {
		t.Errorf("expected missing dev team error, got %v", err)
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("")}); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("expected empty dev team error, got %v", err)
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), BundleVersion: strPtr("1.a")}); err == nil {
		t.Error("expected invalid bundle version error")
	}
	// 4th segment is validated only by bundleVersion's parseUsize loop, not bundleVersionShort.
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), BundleVersion: strPtr("1.2.3.a")}); err == nil {
		t.Error("expected invalid 4th-segment bundle version error")
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), BundleVersion: strPtr("+1.2")}); err != nil {
		t.Errorf("leading '+' bundle version should match Rust usize::from_str: %v", err)
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), BundleVersion: strPtr("1.-2")}); err == nil {
		t.Error("expected negative bundle version error")
	}
	if _, err := applecfg.FromRaw(aOK, &applecfg.Raw{DevelopmentTeam: strPtr("T"), IOSVersion: strPtr("15.0.1")}); err == nil {
		t.Error("expected invalid iOS version error")
	}

	// Default TargetDir without resolver (must unset env vars, not set to "",
	// because Rust's std::env::var returns Ok("") when a variable is set to empty).
	for _, k := range []string{"CARGO_TARGET_DIR", "CARGO_BUILD_TARGET_DIR"} {
		prev, had := os.LookupEnv(k)
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(k, prev)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}
	wantTD := aOK.PrefixPath("target/aarch64-linux-android/debug")
	if td := aOK.TargetDir("aarch64-linux-android", cm.ProfileDebug); td != wantTD {
		t.Errorf("default TargetDir = %q, want %q", td, wantTD)
	}
}

func TestStrictRawJSONAndNoHTMLEscape(t *testing.T) {
	// Missing / null / wrong-case required fields must fail.
	for _, bad := range []string{
		`{}`,
		`{"name":"a"}`,
		`{"identifier":"a.b"}`,
		`{"name":null,"identifier":"a.b"}`,
		`{"Name":"a","Identifier":"a.b"}`,
	} {
		var r app.Raw
		if err := json.Unmarshal([]byte(bad), &r); err == nil {
			t.Errorf("app.Raw unmarshal %s should fail", bad)
		}
	}

	var ar android.Raw
	if err := json.Unmarshal([]byte(`{"logcat-filter-specs":null}`), &ar); err == nil {
		t.Error("android.Raw should reject null logcat-filter-specs")
	}

	// serde_json does not HTML-escape &, <, >.
	root := t.TempDir()
	a, err := app.FromRaw(root, app.Raw{Name: "my-app", Identifier: "com.acme.app", StylizedName: strPtr("A & <B>")})
	if err != nil {
		t.Fatal(err)
	}
	jb, err := a.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jb), `"A & <B>"`) {
		t.Errorf("App.MarshalJSON should not HTML-escape: %s", string(jb))
	}

	// NoiseLevel JSON uses variant names matching serde.
	nb, err := json.Marshal(cm.NoiseLevelLoudAndProud)
	if err != nil || string(nb) != `"LoudAndProud"` {
		t.Errorf("NoiseLevel JSON = %s err=%v", string(nb), err)
	}
	var nl cm.NoiseLevel
	if err := json.Unmarshal([]byte(`"FranklyQuitePedantic"`), &nl); err != nil || nl != cm.NoiseLevelFranklyQuitePedantic {
		t.Errorf("NoiseLevel unmarshal = %v err=%v", nl, err)
	}
}

func TestUtilAndReservedNames(t *testing.T) {
	if got := util.ListDisplay([]string{"a"}); got != "a" {
		t.Errorf("len 1 = %q", got)
	}
	if got := util.ListDisplay([]string{"a", "b"}); got != "a and b" {
		t.Errorf("len 2 = %q", got)
	}
	if got := util.ListDisplay([]string{"a", "b", "c"}); got != "a, b, and c" {
		t.Errorf("len 3 = %q", got)
	}
	if got := util.ReverseDomain("app.tauri.com"); got != "com.tauri.app" {
		t.Errorf("ReverseDomain = %q", got)
	}
	if v, err := util.ParseVersionTriple("1.2"); err != nil || v.String() != "1.2.0" {
		t.Errorf("ParseVersionTriple = %v %v", v, err)
	}
	if v, err := util.ParseVersionTriple("+1"); err != nil || v.String() != "1.0.0" {
		t.Errorf("ParseVersionTriple(+1) = %v %v", v, err)
	}
	if _, err := util.ParseVersionTriple(""); err == nil || !strings.Contains(err.Error(), "cannot parse integer from empty string") {
		t.Errorf("empty version error = %v", err)
	}
	if v, err := util.ParseVersionDouble("15"); err != nil || v.String() != "15.0" {
		t.Errorf("ParseVersionDouble = %v %v", v, err)
	}
	if v, err := util.ParseVersionDouble("+1.2"); err != nil || v.String() != "1.2" {
		t.Errorf("ParseVersionDouble(+1.2) = %v %v", v, err)
	}
	if _, ok := reserved_names.IsReserved("fn"); !ok {
		t.Error("fn should be reserved")
	}
	if _, ok := reserved_names.IsReserved("com1"); !ok {
		t.Error("com1 should be reserved")
	}
	if _, ok := reserved_names.IsReserved("deps"); !ok {
		t.Error("deps should be reserved")
	}
	if _, ok := reserved_names.IsReserved("normal"); ok {
		t.Error("normal should not be reserved")
	}
	// Use OS-native absolute root so this passes on Windows, macOS, and Linux.
	root := t.TempDir()
	wantRel := strings.Join([]string{"..", "..", ".."}, string(filepath.Separator)) + string(filepath.Separator)
	if got := util.RelativizePath(root, filepath.Join(root, "gen", "android", "my_app")); got != wantRel {
		t.Errorf("RelativizePath = %q, want %q", got, wantRel)
	}
}

type fakeQuestionPrompter struct {
	answers []string
	idx     int
}

func (f *fakeQuestionPrompter) PromptDefault(_ string, def *string) (string, error) {
	if f.idx >= len(f.answers) {
		if def != nil {
			return *def, nil
		}
		return "", errors.New("unexpected prompt")
	}
	a := f.answers[f.idx]
	f.idx++
	return a, nil
}

func TestAppTemplatePackDetectAndPrompt(t *testing.T) {
	root := t.TempDir()
	a, err := app.FromRawWithPackLookup(root, app.Raw{Name: "my-app", Identifier: "com.acme.app", TemplatePack: strPtr("bevy")}, func(name string) error {
		if name != "bevy" {
			return errors.New("missing pack")
		}
		return nil
	})
	if err != nil || a.TemplatePack() != "bevy" {
		t.Fatalf("TemplatePack = %q err %v", a.TemplatePack(), err)
	}
	if _, err := app.FromRawWithPackLookup(root, app.Raw{Name: "my-app", Identifier: "com.acme.app", TemplatePack: strPtr("nope")}, func(string) error {
		return errors.New("missing pack")
	}); err == nil {
		t.Fatal("expected ErrTemplatePackNotFound")
	}

	raw, err := app.Detect(app.DetectOptions{
		Cwd: "/work/My Cool App",
		GitEmail: func() (string, error) {
			return "dev@example.org\n", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if raw.Name != "my-cool-app" || raw.Identifier != "org.example.my_cool_app" || raw.StylizedName == nil || *raw.StylizedName != "My Cool App" {
		t.Fatalf("Detect = %+v", raw)
	}

	fp := &fakeQuestionPrompter{answers: []string{"demo", "Demo", "bad ident", "com.acme.demo", "9", "0"}}
	pr, err := app.Prompt(app.DetectOptions{
		Cwd:       "/work/demo",
		ListPacks: func() ([]string, error) { return []string{"bevy"}, nil },
		Out:       &strings.Builder{},
	}, fp)
	if err != nil {
		t.Fatal(err)
	}
	if pr.Name != "demo" || pr.Identifier != "com.acme.demo" || pr.TemplatePack == nil || *pr.TemplatePack != "bevy" {
		t.Fatalf("Prompt = %+v", pr)
	}
}
