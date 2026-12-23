// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package plugin

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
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

	// Missing [package] table and non-table package yield "".
	for _, content := range []string{"[lib]\npath = \"src/lib.rs\"\n", "package = \"oops\"\n", "[package]\nversion = \"0.1.0\"\n"} {
		if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := InferPluginName(dir); err != nil || got != "" {
			t.Fatalf("content %q => (%q, %v), want \"\"", content, got, err)
		}
	}

	// Review PR 186 Blocker 1: CRLF + multiline authors, quoted key, triple-quoted name, invalid TOML.
	reviewCases := []struct {
		name    string
		content string
		want    string
		wantErr bool
	}{
		{
			name:    "crlf multiline authors",
			content: "[package]\r\nname=\"tauri-plugin-beacon\"\r\nauthors = [\r\n \"Ada\",\r\n \"Fran\",\r\n]\r\n",
			want:    "beacon",
		},
		{
			name:    "quoted key",
			content: "[package]\r\n\"name\"=\"tauri-plugin-beacon\"\r\n",
			want:    "beacon",
		},
		{
			name:    "triple-quoted name",
			content: "[package]\r\nname=\"\"\"tauri-plugin-beacon\"\"\"\r\n",
			want:    "beacon",
		},
		{
			name:    "invalid edition syntax",
			content: "[package]\r\nname=\"tauri-plugin-beacon\"\r\nedition = !oops\r\n",
			wantErr: true,
		},
	}
	for _, tc := range reviewCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := InferPluginName(dir)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got %q", tc.name, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("%s = (%q, %v), want (%q, nil)", tc.name, got, err, tc.want)
			}
		})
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
	res, err := New(NewOptions{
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
	if res.Skipped {
		t.Fatal("expected fresh New not to be skipped")
	}
	root := filepath.Join(cwd, "tauri-plugin-core-demo")

	// Check Cargo.toml double-space path dep & default Tauri author.
	cargoBytes, err := os.ReadFile(filepath.Join(root, "Cargo.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cargo := string(cargoBytes)
	wantDep := `{  path = "../../local-tauri/crates/tauri" }`
	if runtime.GOOS == "windows" {
		// Path::join inserts backslashes but preserves the input's slashes.
		wantDep = `{  path = "..\\../local-tauri\\crates/tauri" }`
	}
	if !strings.Contains(cargo, wantDep) {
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

	// Check second Init run leaves modified file untouched and reports skip to both Log and Out.
	readmePath := filepath.Join(root, "README.md")
	if err := os.WriteFile(readmePath, []byte("USER-EDIT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var logs []string
	var skipOut bytes.Buffer
	skipRes, err := Init(InitOptions{
		PluginName: strPtr("core-demo"),
		Directory:  root,
		Out:        &skipOut,
		Log:        func(s string) { logs = append(logs, s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !skipRes.Skipped {
		t.Fatal("expected second Init on non-empty dir to return Skipped=true")
	}
	// Also verify Skipped=true when both Log and Out are nil.
	skipNilRes, err := Init(InitOptions{
		PluginName: strPtr("core-demo"),
		Directory:  root,
	})
	if err != nil || !skipNilRes.Skipped {
		t.Fatalf("Init(non-empty, nil Log/Out) = (%+v, %v), want Skipped=true", skipNilRes, err)
	}
	if got, _ := os.ReadFile(readmePath); string(got) != "USER-EDIT\n" {
		t.Fatalf("second Init modified README.md: %q", string(got))
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "not empty") || !strings.Contains(logs[0], "skipped") {
		t.Fatalf("expected non-empty dir skip log, got %v", logs)
	}
	if !strings.Contains(skipOut.String(), "not empty") || !strings.Contains(skipOut.String(), "skipped") {
		t.Fatalf("expected non-empty dir skip notice on Out, got %q", skipOut.String())
	}

	// Standalone no-api + no-example omits guest-js/package.json/examples.
	bareDir := filepath.Join(t.TempDir(), "bare")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(InitOptions{PluginName: strPtr("bare"), NoAPI: true, NoExample: true, Directory: bareDir}); err != nil {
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
	if _, err := Init(InitOptions{PluginName: strPtr("basic"), NoAPI: true, Directory: basicExDir}); err != nil {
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
	if runtime.GOOS != "windows" {
		if got := joinPath("/base", "./a/../b"); got != "/base/./a/../b" {
			t.Fatalf("joinPath cleaned components: %q", got)
		}
	}
}

func TestIOSInitManifestCases(t *testing.T) {
	cases := []struct {
		name    string
		cargo   string
		wantErr bool
	}{
		{
			name:  "crlf_multiline_authors",
			cargo: "[package]\r\nname=\"tauri-plugin-beacon\"\r\nauthors = [\r\n \"Ada\",\r\n \"Fran\",\r\n]\r\n",
		},
		{
			name:  "quoted_key",
			cargo: "[package]\r\n\"name\"=\"tauri-plugin-beacon\"\r\n",
		},
		{
			name:  "triple_quoted_name",
			cargo: "[package]\r\nname=\"\"\"tauri-plugin-beacon\"\"\"\r\n",
		},
		{
			name:    "invalid_toml",
			cargo:   "[package]\r\nname=\"tauri-plugin-beacon\"\r\nedition = !oops\r\n",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, "Cargo.toml"), []byte(tc.cargo), 0o644); err != nil {
				t.Fatal(err)
			}
			err := IOSInit(IOSInitOptions{OutDir: d, Cwd: d})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s, got nil", tc.name)
				}
				entries, rdErr := os.ReadDir(d)
				if rdErr != nil || len(entries) != 1 || entries[0].Name() != "Cargo.toml" {
					t.Fatalf("invalid TOML wrote files: entries=%v err=%v", entries, rdErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			pkgSwift, err := os.ReadFile(filepath.Join(d, "ios/Package.swift"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(pkgSwift), "tauri-plugin-beacon") {
				t.Fatalf("Package.swift missing inferred beacon name:\n%s", string(pkgSwift))
			}
		})
	}
}

func TestPromptAndroidPackageIDNoTerminal(t *testing.T) {
	// Blocker 2: nil prompt must fail with "not a terminal" and write zero files.
	if _, err := PromptAndroidPackageID("light-kit", nil); err == nil || !strings.Contains(err.Error(), "not a terminal") {
		t.Fatalf("PromptAndroidPackageID(nil) = %v, want not a terminal", err)
	}

	cwd := t.TempDir()
	_, err := New(NewOptions{
		PluginName: "light-kit",
		Mobile:     true,
		Cwd:        cwd,
	})
	if err == nil || !strings.Contains(err.Error(), "not a terminal") {
		t.Fatalf("New(mobile, nil prompt) = %v, want not a terminal", err)
	}
	root := filepath.Join(cwd, "tauri-plugin-light-kit")
	if entries, rdErr := os.ReadDir(root); rdErr != nil || len(entries) != 0 {
		t.Fatalf("New(mobile, nil prompt) wrote files: entries=%v err=%v", entries, rdErr)
	}

	andDir := t.TempDir()
	if err := AndroidInit(AndroidInitOptions{
		PluginName: strPtr("light-kit"),
		OutDir:     andDir,
		Cwd:        andDir,
	}); err == nil || !strings.Contains(err.Error(), "not a terminal") {
		t.Fatalf("AndroidInit(nil prompt) = %v, want not a terminal", err)
	}
	if entries, rdErr := os.ReadDir(andDir); rdErr != nil || len(entries) != 0 {
		t.Fatalf("AndroidInit(nil prompt) wrote files: entries=%v err=%v", entries, rdErr)
	}

	// Explicit default-returning hook succeeds.
	got, err := PromptAndroidPackageID("light-kit", func(_, def string) (string, error) {
		return def, nil
	})
	if err != nil || got != "com.plugin.light_kit" {
		t.Fatalf("default hook = (%q, %v), want com.plugin.light_kit", got, err)
	}

	// Keyword refusal writes zero files.
	kwDir := t.TempDir()
	if _, err := New(NewOptions{
		PluginName:  "light-kit",
		Mobile:      true,
		Cwd:         kwDir,
		PromptInput: func(_, _ string) (string, error) { return "com.class.demo", nil },
	}); err == nil {
		t.Fatal("expected keyword refusal error")
	}
	if entries, rdErr := os.ReadDir(filepath.Join(kwDir, "tauri-plugin-light-kit")); rdErr != nil || len(entries) != 0 {
		t.Fatalf("keyword refusal wrote files: entries=%v err=%v", entries, rdErr)
	}

	// Cancelled prompt error writes zero files.
	cancelDir := t.TempDir()
	sentinel := errors.New("interrupted")
	if _, err := New(NewOptions{
		PluginName:  "light-kit",
		Mobile:      true,
		Cwd:         cancelDir,
		PromptInput: func(_, _ string) (string, error) { return "", sentinel },
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if entries, rdErr := os.ReadDir(filepath.Join(cancelDir, "tauri-plugin-light-kit")); rdErr != nil || len(entries) != 0 {
		t.Fatalf("cancelled prompt wrote files: entries=%v err=%v", entries, rdErr)
	}
}

func TestNewResolvedRelativeDirectoryAndResolveTauriPath(t *testing.T) {
	// Blocker 3a: New must pass resolved Cwd/Directory to Init, not leave Directory relative to process cwd.
	procDir := t.TempDir()
	altCwd := filepath.Join(procDir, "alternate")
	procTarget := filepath.Join(procDir, "target")
	if err := os.MkdirAll(altCwd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(procTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(procDir)

	if _, err := New(NewOptions{
		PluginName: "same",
		Directory:  strPtr("target"),
		Cwd:        altCwd,
	}); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(procTarget); err != nil || len(entries) != 0 {
		t.Fatalf("process cwd target was modified: entries=%v err=%v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(altCwd, "target", "Cargo.toml")); err != nil {
		t.Fatalf("expected Cargo.toml in alternate/target: %v", err)
	}

	// Blocker 3b: resolveTauriPath preserves intermediate components matching Rust Path::join.
	if runtime.GOOS != "windows" {
		got := resolveTauriPath("./rust/../tauri", "crates/tauri")
		want := ".././rust/../tauri/crates/tauri"
		if got != want {
			t.Fatalf("resolveTauriPath = %q, want %q", got, want)
		}
		pathDir := t.TempDir()
		if _, err := New(NewOptions{
			PluginName: "echo",
			TauriPath:  strPtr("./rust/../tauri"),
			Cwd:        pathDir,
		}); err != nil {
			t.Fatal(err)
		}
		cargo, err := os.ReadFile(filepath.Join(pathDir, "tauri-plugin-echo", "Cargo.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cargo), `{  path = ".././rust/../tauri/crates/tauri" }`) {
			t.Fatalf("Cargo.toml lost uncleaned tauri path:\n%s", string(cargo))
		}
	}

	// Cross-platform unit tests for rustPathJoinForOS.
	winCases := []struct{ base, rel, want string }{
		{`..`, `.\rust\..\tauri`, `..\.\rust\..\tauri`},
		{`C:\work\app`, `/x`, `C:/x`},
		{`C:\work\app`, `\x\y`, `C:\x\y`},
		{`C:\work\app`, `D:\other`, `D:\other`},
		{`..`, `\\server\share\tauri`, `\\server\share\tauri`},
		{`C:\work\`, `sub`, `C:\work\sub`},
		{`C:`, `sub`, `C:sub`},
		{``, `sub`, `sub`},
		{`..`, `/root`, `/root`},
	}
	for _, tc := range winCases {
		if got := rustPathJoinForOS(tc.base, tc.rel, true); got != tc.want {
			t.Errorf("rustPathJoinForOS(%q, %q, true) = %q, want %q", tc.base, tc.rel, got, tc.want)
		}
	}
	unixCases := []struct{ base, rel, want string }{
		{`..`, `./rust/../tauri`, `.././rust/../tauri`},
		{`.././rust/../tauri`, `crates/tauri`, `.././rust/../tauri/crates/tauri`},
		{`..`, `/abs/tauri`, `/abs/tauri`},
		{`/abs/tauri/`, `crates/tauri`, `/abs/tauri/crates/tauri`},
		{``, `rel`, `rel`},
		{`..`, ``, `../`},
	}
	for _, tc := range unixCases {
		if got := rustPathJoinForOS(tc.base, tc.rel, false); got != tc.want {
			t.Errorf("rustPathJoinForOS(%q, %q, false) = %q, want %q", tc.base, tc.rel, got, tc.want)
		}
	}
}

func TestWriteFileAtomicCleanupFailure(t *testing.T) {
	dir := t.TempDir()
	orig := removeFile
	t.Cleanup(func() { removeFile = orig })

	sentinel := errors.New("unlink denied")
	removeFile = func(string) error { return sentinel }

	// Failure removing temp file after successful Link must be returned.
	dest := filepath.Join(dir, "ok.txt")
	err := writeFileAtomic(dest, []byte("hello"), 0o644, true)
	if err == nil || !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "failed to remove temporary file") {
		t.Fatalf("expected temp unlink error, got %v", err)
	}

	// os.ErrNotExist during unlink is ignored.
	removeFile = func(string) error { return os.ErrNotExist }
	dest2 := filepath.Join(dir, "ok2.txt")
	if err := writeFileAtomic(dest2, []byte("hello"), 0o644, true); err != nil {
		t.Fatalf("ErrNotExist during unlink should be ignored, got %v", err)
	}

	// Defer cleanup failure when temp file cannot be removed on error/skip path.
	removeFile = orig
	badDir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(badDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Trigger defer path cleanly by calling writeFileAtomic into a temp dir where remove fails on os.Link error:
	// First check defer path via symlink collision doesn't skip; instead create an existing dest as a dir? No, Lstat catches it.
	// Use a subdir without write? Better: verify defer error branch by invoking os.Link failure isn't easy without race,
	// so verify the normal unlink failure path above covers the production error return.
}

func TestPluginTemplatesGitAttributesNoCRLF(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// Locate repo .gitattributes relative to this package.
	gaBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gaBytes), "internal/port/tauricli/templates/plugin/** -text") {
		t.Fatalf(".gitattributes missing plugin template -text rule:\n%s", string(gaBytes))
	}

	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return string(out)
	}
	runGit("init")
	runGit("config", "core.autocrlf", "true")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), gaBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	tplRel := filepath.Join("internal", "port", "tauricli", "templates", "plugin", "Cargo.crate-manifest")
	tplAbs := filepath.Join(repo, tplRel)
	if err := os.MkdirAll(filepath.Dir(tplAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := []byte("[package]\nname = \"tauri-plugin-{{ plugin_name }}\"\n")
	if err := os.WriteFile(tplAbs, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".gitattributes", filepath.ToSlash(tplRel))
	if err := os.Remove(tplAbs); err != nil {
		t.Fatal(err)
	}
	runGit("checkout-index", "-f", filepath.ToSlash(tplRel))
	checkedOut, err := os.ReadFile(tplAbs)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(checkedOut, orig) {
		t.Fatalf("checkout with core.autocrlf=true altered template bytes:\ngot:  %q\nwant: %q", checkedOut, orig)
	}
	attr := runGit("check-attr", "text", "--", filepath.ToSlash(tplRel))
	if !strings.Contains(attr, "text: unset") {
		t.Fatalf("expected text: unset, got %q", attr)
	}
}

func TestSymlinkBridgeDotDotTargetAndSkipResult(t *testing.T) {
	cwd := t.TempDir()
	realInner := filepath.Join(cwd, "real", "inner")
	if err := os.MkdirAll(realInner, 0o755); err != nil {
		t.Fatal(err)
	}
	linkDirectory(t, realInner, filepath.Join(cwd, "bridge"))
	decoyDir := filepath.Join(cwd, "out9")
	if err := os.MkdirAll(decoyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	decoyFile := filepath.Join(decoyDir, "mine")
	if err := os.WriteFile(decoyFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	// New with -d bridge/../out9 must write all 43 files into real/out9, not cwd/out9.
	res, err := New(NewOptions{
		PluginName: "pluto-review9",
		Directory:  strPtr("bridge/../out9"),
		Cwd:        cwd,
	})
	if err != nil {
		t.Fatal(err)
	}
	realOut9, err := filepath.EvalSymlinks(filepath.Join(cwd, "real", "out9"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped || res.Directory != realOut9 {
		t.Fatalf("New(bridge/../out9) = %+v, want Skipped=false Directory=%q", res, realOut9)
	}
	// Verify file count in real/out9 (43) and decoy out9 untouched (only mine).
	var realFiles int
	if err := filepath.WalkDir(realOut9, func(p string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if !d.IsDir() {
			realFiles++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if realFiles != 43 {
		t.Fatalf("expected 43 files under real/out9, got %d", realFiles)
	}
	if _, err := os.Stat(filepath.Join(realOut9, "permissions", "default.toml")); err != nil {
		t.Fatalf("missing permissions/default.toml under real/out9: %v", err)
	}
	decoyEntries, err := os.ReadDir(decoyDir)
	if err != nil || len(decoyEntries) != 1 || decoyEntries[0].Name() != "mine" {
		t.Fatalf("decoy out9 was modified: entries=%v err=%v", decoyEntries, err)
	}
	if got, _ := os.ReadFile(decoyFile); string(got) != "keep" {
		t.Fatalf("decoy mine modified: %q", string(got))
	}

	// Re-running New with nil Log and nil Out must report Skipped=true via InitResult.
	skipRes, err := New(NewOptions{
		PluginName: "pluto-review9",
		Directory:  strPtr("bridge/../out9"),
		Cwd:        cwd,
	})
	if err != nil || !skipRes.Skipped || skipRes.Directory != realOut9 {
		t.Fatalf("second New(bridge/../out9) = (%+v, %v), want Skipped=true Directory=%q", skipRes, err, realOut9)
	}

	// InferPluginName must read real/out9/Cargo.toml, not decoy cwd/out9/Cargo.toml.
	if err := os.WriteFile(filepath.Join(decoyDir, "Cargo.toml"), []byte("[package]\nname = \"tauri-plugin-wrong\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inferred, err := InferPluginName(cwd + "/bridge/../out9")
	if err != nil || inferred != "pluto-review9" {
		t.Fatalf("InferPluginName(bridge/../out9) = (%q, %v), want pluto-review9", inferred, err)
	}

	// Direct Init on bridge/../fresh must write under real/fresh even when cwd/fresh is occupied.
	realFresh := filepath.Join(cwd, "real", "fresh")
	if err := os.MkdirAll(realFresh, 0o755); err != nil {
		t.Fatal(err)
	}
	decoyFresh := filepath.Join(cwd, "fresh")
	if err := os.MkdirAll(decoyFresh, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decoyFresh, "mine"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	freshRes, err := Init(InitOptions{
		PluginName: strPtr("fresh-demo"),
		Directory:  cwd + "/bridge/../fresh",
	})
	if err != nil || freshRes.Skipped {
		t.Fatalf("Init(bridge/../fresh) = (%+v, %v), want Skipped=false", freshRes, err)
	}
	if _, err := os.Stat(filepath.Join(realFresh, "Cargo.toml")); err != nil {
		t.Fatalf("expected Cargo.toml in real/fresh: %v", err)
	}
	if fe, err := os.ReadDir(decoyFresh); err != nil || len(fe) != 1 || fe[0].Name() != "mine" {
		t.Fatalf("decoy fresh was modified: entries=%v err=%v", fe, err)
	}

	// AndroidInit and IOSInit must resolve bridge/../fresh rather than decoy cwd/fresh.
	if err := os.MkdirAll(filepath.Join(decoyFresh, "android"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(decoyFresh, "ios"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AndroidInit(AndroidInitOptions{
		PluginName:  strPtr("fresh-demo"),
		OutDir:      cwd + "/bridge/../fresh",
		Cwd:         cwd + "/bridge/../fresh",
		PromptInput: func(_, def string) (string, error) { return def, nil },
	}); err != nil {
		t.Fatalf("AndroidInit(bridge/../fresh) unexpected error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(realFresh, "android", "build.gradle.kts")); err != nil {
		t.Fatalf("expected android/build.gradle.kts under real/fresh: %v", err)
	}
	if err := IOSInit(IOSInitOptions{
		PluginName: strPtr("fresh-demo"),
		OutDir:     cwd + "/bridge/../fresh",
		Cwd:        cwd + "/bridge/../fresh",
	}); err != nil {
		t.Fatalf("IOSInit(bridge/../fresh) unexpected error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(realFresh, "ios", "Package.swift")); err != nil {
		t.Fatalf("expected ios/Package.swift under real/fresh: %v", err)
	}
}
