// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package plugin

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/handlebars"
	"github.com/choism4/gouri/internal/port/tauricli/helpers"
)

func strPtr(s string) *string { return &s }

func TestPluginIosFramework(t *testing.T) {
	if PluginIosFrameworkSpm.String() != "spm" || PluginIosFrameworkXcode.String() != "xcode" {
		t.Fatalf("unexpected String() values")
	}
	if fw, err := ParsePluginIosFramework("spm"); err != nil || fw != PluginIosFrameworkSpm {
		t.Fatalf("ParsePluginIosFramework(spm) = (%v, %v)", fw, err)
	}
	if fw, err := ParsePluginIosFramework("xcode"); err != nil || fw != PluginIosFrameworkXcode {
		t.Fatalf("ParsePluginIosFramework(xcode) = (%v, %v)", fw, err)
	}
	if _, err := ParsePluginIosFramework("cocoapods"); err == nil {
		t.Fatal("expected error for invalid iOS framework")
	}
}

func TestAndroidPackageIDValidation(t *testing.T) {
	valid := []string{"com.plugin.my_plugin", "com.plugin._private2", "a.b.c1", "org.example.cls_name"}
	for _, id := range valid {
		if err := ValidateAndroidPackageID(id); err != nil {
			t.Errorf("ValidateAndroidPackageID(%q) unexpected error: %v", id, err)
		}
	}
	invalid := []string{
		"com.plugin.my-plugin",
		"com.plugin.2d",
		"com..plugin",
		"com.plugin.class",
		"com.plugin.default",
		"com.plugin.return",
		"com.plugin._",
		"com.plugin.größe_app2",
		"",
	}
	for _, id := range invalid {
		if err := ValidateAndroidPackageID(id); err == nil {
			t.Errorf("ValidateAndroidPackageID(%q) expected error, got nil", id)
		}
	}
}

func TestInferPluginName(t *testing.T) {
	// Directory fallback + prefix strip.
	dir := filepath.Join(t.TempDir(), "tauri-plugin-sample-name")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := InferPluginName(dir); err != nil || got != "sample-name" {
		t.Fatalf("dir infer = (%q, %v), want sample-name", got, err)
	}

	// Cargo.toml [package].name
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = \"tauri-plugin-from-cargo\" # comment\nversion = \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := InferPluginName(dir); err != nil || got != "from-cargo" {
		t.Fatalf("cargo infer = (%q, %v), want from-cargo", got, err)
	}

	// Dotted key + literal string
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("package.name = 'plain-name'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := InferPluginName(dir); err != nil || got != "plain-name" {
		t.Fatalf("dotted infer = (%q, %v), want plain-name", got, err)
	}

	// Invalid TOML must fail.
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package\nname = \"bad\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InferPluginName(dir); err == nil {
		t.Fatal("expected error for malformed Cargo.toml")
	}

	// Duplicate package.name must fail.
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = \"a\"\nname = \"b\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InferPluginName(dir); err == nil {
		t.Fatal("expected error for duplicate package.name")
	}

	// Non-string package.name yields empty string (upstream unwrap_or_default).
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = 42\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := InferPluginName(dir); err != nil || got != "" {
		t.Fatalf("non-string name = (%q, %v), want \"\"", got, err)
	}
}

func TestPluginNameData(t *testing.T) {
	m := helpers.NewJsonMap()
	PluginNameData(m, "my cool-plugin_2")
	rendered := m.Inner()
	for k, want := range map[string]string{
		"plugin_name_original":    "my cool-plugin_2",
		"plugin_name":             "my-cool-plugin-2",
		"plugin_name_snake_case":  "my_cool_plugin_2",
		"plugin_name_pascal_case": "MyCoolPlugin2",
	} {
		v, ok := rendered.Get(k)
		sv, isStr := v.(handlebars.StringValue)
		if !ok || !isStr || string(sv) != want {
			t.Fatalf("%s = %v, want %q", k, v, want)
		}
	}
}

func TestNewAndInitVariantsAndSafety(t *testing.T) {
	cwd := t.TempDir()
	// Full mobile + xcode + github-workflows + tauri + relative tauri-path.
	err := New(NewOptions{
		PluginName:      "core-demo",
		Mobile:          true,
		IOSFramework:    PluginIosFrameworkXcode,
		GithubWorkflows: true,
		Tauri:           true,
		TauriPath:       strPtr("../local-tauri"),
		Cwd:             cwd,
		PromptInput: func(_, _ string) (string, error) {
			return "com.example.core_demo", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cwd, "tauri-plugin-core-demo")

	// Check Cargo.toml double-space path dep & default Tauri author.
	cargoBytes, err := os.ReadFile(filepath.Join(root, "Cargo.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cargo := string(cargoBytes)
	if !strings.Contains(cargo, `{  path = "../../local-tauri/crates/tauri" }`) {
		t.Fatalf("unexpected tauri_dep in Cargo.toml:\n%s", cargo)
	}
	if !strings.Contains(cargo, `Tauri Programme within The Commons Conservancy`) {
		t.Fatalf("expected default tauri author in Cargo.toml:\n%s", cargo)
	}

	// Check license header emitted in src/lib.rs.
	libRS, err := os.ReadFile(filepath.Join(root, "src/lib.rs"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(libRS), "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n") {
		t.Fatalf("missing license_header in src/lib.rs:\n%s", libRS)
	}

	// Check .github/workflows/audit.yml unwrapped without leading blank line.
	audit, err := os.ReadFile(filepath.Join(root, ".github/workflows/audit.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(audit), "name: Audit\n") || !strings.Contains(string(audit), "${{ secrets.GITHUB_TOKEN }}") || strings.Contains(string(audit), "{{{{raw}}}}") {
		t.Fatalf("unexpected audit.yml:\n%q", string(audit))
	}

	// Check Xcode project renamed using kebab-case name.
	if _, err := os.Stat(filepath.Join(root, "ios/tauri-plugin-core-demo.xcodeproj/project.pbxproj")); err != nil {
		t.Fatalf("expected renamed xcodeproj: %v", err)
	}

	// Check permissions/default.toml created.
	perm, err := os.ReadFile(filepath.Join(root, "permissions/default.toml"))
	if err != nil || !strings.Contains(string(perm), `permissions = ["allow-ping"]`) {
		t.Fatalf("unexpected permissions/default.toml: (%q, %v)", string(perm), err)
	}

	// Check second Init run leaves modified file untouched.
	readmePath := filepath.Join(root, "README.md")
	if err := os.WriteFile(readmePath, []byte("USER-EDIT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs []string
	if err := Init(InitOptions{
		PluginName: strPtr("core-demo"),
		Directory:  root,
		Log:        func(s string) { logs = append(logs, s) },
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(readmePath); string(got) != "USER-EDIT\n" {
		t.Fatalf("second Init modified README.md: %q", string(got))
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "not empty") {
		t.Fatalf("expected non-empty dir warning log, got %v", logs)
	}

	// Standalone no-api + no-example omits guest-js/package.json/examples.
	bareDir := filepath.Join(t.TempDir(), "bare")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(InitOptions{PluginName: strPtr("bare"), NoAPI: true, NoExample: true, Directory: bareDir}); err != nil {
		t.Fatal(err)
	}
	for _, omitted := range []string{"guest-js", "package.json", "tsconfig.json", "rollup.config.js", "examples"} {
		if _, err := os.Stat(filepath.Join(bareDir, omitted)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be omitted for --no-api --no-example", omitted)
		}
	}

	// no-api WITH example uses __example-basic -> examples/vanilla.
	basicExDir := filepath.Join(t.TempDir(), "basic-ex")
	if err := os.MkdirAll(basicExDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(InitOptions{PluginName: strPtr("basic"), NoAPI: true, Directory: basicExDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(basicExDir, "examples/vanilla/src-tauri/Cargo.toml")); err != nil {
		t.Fatalf("expected __example-basic mapped to examples/vanilla: %v", err)
	}
	if _, err := os.Stat(filepath.Join(basicExDir, "examples/tauri-app")); !os.IsNotExist(err) {
		t.Fatalf("did not expect __example-api when --no-api is set")
	}
}

func TestAndroidAndIOSStandaloneInit(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := AndroidInit(AndroidInitOptions{
		PluginName:  strPtr("demo-and"),
		OutDir:      dir,
		Cwd:         dir,
		PromptInput: func(_, _ string) (string, error) { return "com.example.demo_and", nil },
		Out:         &out,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `register_android_plugin("com.example.demo_and", "ExamplePlugin")`) {
		t.Fatalf("unexpected android stdout:\n%s", out.String())
	}
	// Existing android folder must error and keep existing file untouched.
	keep := filepath.Join(dir, "android", "KEEP.txt")
	if err := os.WriteFile(keep, []byte("KEEP"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AndroidInit(AndroidInitOptions{
		PluginName: strPtr("demo-and"),
		OutDir:     dir,
		Cwd:        dir,
	}); err == nil || !strings.Contains(err.Error(), "Android folder already exists") {
		t.Fatalf("expected already-exists error, got %v", err)
	}
	if got, _ := os.ReadFile(keep); string(got) != "KEEP" {
		t.Fatalf("android KEEP modified: %q", got)
	}

	out.Reset()
	if err := IOSInit(IOSInitOptions{
		PluginName:   strPtr("demo-ios"),
		OutDir:       dir,
		Cwd:          dir,
		IOSFramework: PluginIosFrameworkSpm,
		Out:          &out,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `init_plugin_demo_ios`) {
		t.Fatalf("unexpected ios stdout:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "ios/Package.swift")); err != nil {
		t.Fatalf("expected ios/Package.swift: %v", err)
	}
	if err := IOSInit(IOSInitOptions{
		PluginName: strPtr("demo-ios"),
		OutDir:     dir,
		Cwd:        dir,
	}); err == nil || !strings.Contains(err.Error(), "iOS folder already exists") {
		t.Fatalf("expected already-exists error, got %v", err)
	}
}

func TestAtomicWriteAndAndroidOutPathQuirks(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(existing, []byte("OLD"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(existing, []byte("NEW"), 0o644, true); err != nil {
		t.Fatalf("skipIfExists should return nil: %v", err)
	}
	if got, _ := os.ReadFile(existing); string(got) != "OLD" {
		t.Fatalf("skipIfExists overwrote file: %q", got)
	}
	if err := writeFileAtomic(existing, []byte("NEW"), 0o644, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected ErrExist when skipIfExists=false, got %v", err)
	}
	if got, _ := os.ReadFile(existing); string(got) != "OLD" {
		t.Fatalf("failed write modified existing file: %q", got)
	}

	// Ensure no leftover temp files.
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected no leftover temp files, entries=%v err=%v", entries, err)
	}

	// Upstream quirk: android/src/main/java/ExamplePlugin.kt stays directly under android/src/main/java/.
	outPath, perm, ok := resolveAndroidOutPath("android/src/main/java/ExamplePlugin.kt", dir, "com/example/p")
	want := filepath.Join(dir, "android", "src", "main", "java", "ExamplePlugin.kt")
	if !ok || outPath != want || perm != 0o644 {
		t.Fatalf("resolveAndroidOutPath = (%q, %o, %v), want (%q, 644, true)", outPath, perm, ok, want)
	}
	// gradlew gets 0755.
	_, gPerm, gOK := resolveAndroidOutPath("android/gradlew", dir, "com/example/p")
	if !gOK || gPerm != 0o755 {
		t.Fatalf("gradlew perm = (%o, %v), want (755, true)", gPerm, gOK)
	}

	// Invalid raw block check.
	if _, ok := unwrapRawBlock([]byte("name: plain\n")); ok {
		t.Fatal("plain file should not unwrap")
	}
	if _, ok := unwrapRawBlock([]byte("{{{{raw}}}}\nhello\n{{{{/raw}}}}\ntrailing\n")); ok {
		t.Fatal("trailing content after raw block should not unwrap")
	}
	// Check joinPath with absolute path.
	abs := filepath.Join(dir, "abs")
	if runtime.GOOS != "windows" && joinPath("/base", abs) != abs {
		t.Fatalf("joinPath ignored absolute path: %q", joinPath("/base", abs))
	}
}
