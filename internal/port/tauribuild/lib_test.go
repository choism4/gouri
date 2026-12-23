// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/glob"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/toml"
)

type fakeEnv struct {
	vars map[string]string
	cwd  string
}

func newFakeEnv(cwd string, kv map[string]string) *fakeEnv {
	m := make(map[string]string, len(kv))
	for k, v := range kv {
		m[k] = v
	}
	return &fakeEnv{vars: m, cwd: cwd}
}

func (e *fakeEnv) LookupEnv(k string) (string, bool) {
	v, ok := e.vars[k]
	return v, ok
}

func (e *fakeEnv) ListEnv() []string {
	out := make([]string, 0, len(e.vars))
	for k, v := range e.vars {
		out = append(out, k+"="+v)
	}
	return out
}

func (e *fakeEnv) SetEnv(k, v string) error {
	e.vars[k] = v
	return nil
}

func (e *fakeEnv) Getwd() (string, error) {
	if e.cwd == "" {
		return os.Getwd()
	}
	return e.cwd, nil
}

type stdJSONCodec struct{}

func (stdJSONCodec) ParseValue(raw string) (any, error) {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, err
	}
	return v, nil
}

func (stdJSONCodec) DecodeConfig(val any) (tauriutils.Config, error) {
	return tauriutils.DecodeConfigValue(val)
}

func (stdJSONCodec) Marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

type portTOMLParser struct{}

func (portTOMLParser) ParseTOML(data []byte, dst any) error {
	tbl, err := toml.Parse(string(data))
	if err != nil {
		return err
	}
	b, err := json.Marshal(tomlValueToAny(tbl))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func tomlValueToAny(v toml.Value) any {
	switch x := v.(type) {
	case toml.StringValue:
		return string(x)
	case toml.IntegerValue:
		return int64(x)
	case toml.FloatValue:
		return float64(x)
	case toml.BooleanValue:
		return bool(x)
	case toml.DatetimeValue:
		return toml.Datetime(x).String()
	case *toml.ArrayValue:
		out := make([]any, len(x.Items))
		for i, item := range x.Items {
			out[i] = tomlValueToAny(item)
		}
		return out
	case *toml.Table:
		out := make(map[string]any, x.Len())
		for _, e := range x.Entries() {
			out[e.Key] = tomlValueToAny(e.Value)
		}
		return out
	default:
		return nil
	}
}

// testGlobFinder matches filesystem paths under a root directory using
// internal/port/glob (never Go's filepath.Glob).
type testGlobFinder struct {
	root string
}

func (f testGlobFinder) GlobPaths(pattern string) ([]string, error) {
	base := f.root
	pat := filepath.ToSlash(pattern)
	if !filepath.IsAbs(pattern) {
		pat = filepath.ToSlash(filepath.Join(f.root, pattern))
	}
	// Resolve deepest non-glob prefix as walk root when pattern is absolute.
	walkRoot := base
	if filepath.IsAbs(pattern) {
		if idx := strings.IndexAny(pat, "*?["); idx >= 0 {
			prefix := pat[:idx]
			if slash := strings.LastIndexByte(prefix, '/'); slash >= 0 {
				walkRoot = filepath.FromSlash(prefix[:slash+1])
			}
		} else {
			walkRoot = pattern
		}
	}
	if _, err := os.Stat(walkRoot); err != nil {
		return nil, nil
	}
	p, err := glob.New(pat)
	if err != nil {
		return nil, err
	}
	var matches []string
	_ = filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p.Matches(filepath.ToSlash(path)) {
			matches = append(matches, path)
		}
		return nil
	})
	return matches, nil
}

type fakeWinRes struct {
	manifest    string
	hasManifest bool
	rc          []string
	versionInfo map[VersionInfoKind]uint64
	kv          map[string]string
	iconPath    string
	iconID      string
	compiled    bool
	compileErr  error
}

func newFakeWinRes() *fakeWinRes {
	return &fakeWinRes{
		versionInfo: make(map[VersionInfoKind]uint64),
		kv:          make(map[string]string),
	}
}

func (w *fakeWinRes) SetManifest(m string)                       { w.manifest = m; w.hasManifest = true }
func (w *fakeWinRes) AppendRCContent(c string)                   { w.rc = append(w.rc, c) }
func (w *fakeWinRes) SetVersionInfo(k VersionInfoKind, v uint64) { w.versionInfo[k] = v }
func (w *fakeWinRes) Set(k, v string)                            { w.kv[k] = v }
func (w *fakeWinRes) SetIconWithID(p, id string)                 { w.iconPath = p; w.iconID = id }
func (w *fakeWinRes) Compile() error {
	w.compiled = true
	return w.compileErr
}

type fakeResourceResolver struct {
	root string
}

func (r fakeResourceResolver) ExternalBinaries(paths []string, targetTriple string, _ tauriutils.Target) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p + "-" + targetTriple
	}
	return out
}

func (r fakeResourceResolver) ResolvePaths(patterns []string, _ bool) (ResolvedResources, error) {
	var res ResolvedResources
	for _, p := range patterns {
		res.Entries = append(res.Entries, ResourceEntry{SourcePath: p, TargetPath: p})
		res.RerunIfChanged = append(res.RerunIfChanged, p)
	}
	return res, nil
}

func (r fakeResourceResolver) ResolveMap(mapping map[string]string, _ bool) (ResolvedResources, error) {
	var res ResolvedResources
	for src, dst := range mapping {
		full := src
		if !filepath.IsAbs(src) {
			full = filepath.Join(r.root, src)
		}
		res.Entries = append(res.Entries, ResourceEntry{SourcePath: full, TargetPath: dst})
		res.RerunIfChanged = append(res.RerunIfChanged, full)
	}
	return res, nil
}

func TestTargetDirFromOutDirUpstream(t *testing.T) {
	cases := []struct {
		name   string
		outDir string
		want   string
		ok     bool
	}{
		{
			name:   "stable",
			outDir: "/app/target/debug/build/app-63ba68eead531e35/out",
			want:   "/app/target/debug",
			ok:     true,
		},
		{
			name:   "nightly",
			outDir: "/app/target/debug/build/app/63ba68eead531e35/out",
			want:   "/app/target/debug",
			ok:     true,
		},
		{
			name:   "with_triple",
			outDir: "/app/target/aarch64-apple-darwin/release/build/app/63ba68eead531e35/out",
			want:   "/app/target/aarch64-apple-darwin/release",
			ok:     true,
		},
		{
			name:   "windows_backslash",
			outDir: `C:\app\target\debug\build\app-abc\out`,
			want:   `C:\app\target\debug`,
			ok:     true,
		},
		{
			name:   "missing_build",
			outDir: "/app/target/debug/out",
			want:   "",
			ok:     false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := targetDirFromOutDir(tc.outDir)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("targetDirFromOutDir(%q) = (%q, %v), want (%q, %v)", tc.outDir, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestToWinresVersionUpstream(t *testing.T) {
	cases := []struct {
		version string
		want    uint64
		ok      bool
	}{
		{"1.2.3+42", (1 << 48) | (2 << 32) | (3 << 16) | 42, true},
		{"1.2.3+42.sha", (1 << 48) | (2 << 32) | (3 << 16), true},
		{"1.2.3+abc", (1 << 48) | (2 << 32) | (3 << 16), true},
		{"1.2.3+70000", (1 << 48) | (2 << 32) | (3 << 16), true},
		{"1.2.3-alpha.1+7", (1 << 48) | (2 << 32) | (3 << 16) | 7, true},
		{"1.2", 0, false},
		{"01.2.3", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseSemverToWinres(tc.version)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseSemverToWinres(%q) = (%d, %v), want (%d, %v)", tc.version, got, ok, tc.want, tc.ok)
		}
	}
}

func TestStaticVCRuntimeChainUpstream(t *testing.T) {
	defCfg := tauriutils.DefaultConfig()
	falseCfg := tauriutils.DefaultConfig()
	falseCfg.Build.Windows.StaticVCRuntime = false

	// 1. Nothing set -> true
	var res BuildResult
	if !shouldStaticLinkVCRuntime(defCfg, NewAttributes(), newFakeEnv("", nil), &res) {
		t.Fatal("case 1: expected true")
	}
	if len(res.Directives) != 0 {
		t.Fatalf("case 1: unexpected warning %v", res.Directives)
	}
	// 2. Env set to anything but "false" -> true with deprecation warning
	res = BuildResult{}
	if !shouldStaticLinkVCRuntime(defCfg, NewAttributes(), newFakeEnv("", map[string]string{"STATIC_VCRUNTIME": "qweqe"}), &res) {
		t.Fatal("case 2: expected true")
	}
	if len(res.Directives) != 1 || res.Directives[0].Kind != DirectiveWarning {
		t.Fatalf("case 2: expected deprecation warning, got %v", res.Directives)
	}
	// 3. Env set to "false" -> false
	res = BuildResult{}
	if shouldStaticLinkVCRuntime(defCfg, NewAttributes(), newFakeEnv("", map[string]string{"STATIC_VCRUNTIME": "false"}), &res) {
		t.Fatal("case 3: expected false")
	}
	// 4. Attributes true -> true
	res = BuildResult{}
	attrsTrue := NewAttributes().WindowsAttributes(NewWindowsAttributes().StaticVCRuntime(true))
	if !shouldStaticLinkVCRuntime(defCfg, attrsTrue, newFakeEnv("", nil), &res) {
		t.Fatal("case 4: expected true")
	}
	// 5. Attributes false -> false
	res = BuildResult{}
	attrsFalse := NewAttributes().WindowsAttributes(NewWindowsAttributes().StaticVCRuntime(false))
	if shouldStaticLinkVCRuntime(defCfg, attrsFalse, newFakeEnv("", nil), &res) {
		t.Fatal("case 5: expected false")
	}
	// 6. Config true -> true
	res = BuildResult{}
	if !shouldStaticLinkVCRuntime(defCfg, NewAttributes(), newFakeEnv("", nil), &res) {
		t.Fatal("case 6: expected true")
	}
	// 7. Config false -> false
	res = BuildResult{}
	if shouldStaticLinkVCRuntime(falseCfg, NewAttributes(), newFakeEnv("", nil), &res) {
		t.Fatal("case 7: expected false")
	}
	// 8. Config true, attributes false -> false
	res = BuildResult{}
	if shouldStaticLinkVCRuntime(defCfg, attrsFalse, newFakeEnv("", nil), &res) {
		t.Fatal("case 8: expected false")
	}
	// 9. Env false, attributes true -> false
	res = BuildResult{}
	if shouldStaticLinkVCRuntime(defCfg, attrsTrue, newFakeEnv("", map[string]string{"STATIC_VCRUNTIME": "false"}), &res) {
		t.Fatal("case 9: expected false")
	}
}

func TestWindowsResourceFieldsAndStaticMetabuild(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "target", "debug", "build", "app-1", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	iconDir := filepath.Join(tmp, "icons")
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join(iconDir, "icon.ico")
	if err := os.WriteFile(iconPath, []byte("ico"), 0o644); err != nil {
		t.Fatal(err)
	}
	conf := `{
  "productName": "Widget App",
  "version": "2.3.4+9",
  "identifier": "com.acme.widget",
  "bundle": {
    "copyright": "Copyright Acme",
    "icon": ["icons/icon.png", "icons/icon.ico"]
  }
}`
	if err := os.WriteFile(filepath.Join(tmp, "tauri.conf.json"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	winRes := newFakeWinRes()
	env := newFakeEnv(tmp, map[string]string{
		"CARGO_CFG_TARGET_OS":   "windows",
		"CARGO_CFG_TARGET_ENV":  "msvc",
		"CARGO_CFG_TARGET_ARCH": "x86_64",
		"TARGET":                "x86_64-pc-windows-msvc",
		"DEP_TAURI_DEV":         "true",
		"OUT_DIR":               outDir,
	})
	attrs := NewAttributes().
		ConfigPath(filepath.Join(tmp, "tauri.conf.json")).
		WindowsAttributes(NewWindowsAttributes().AppendRCContent("// extra rc"))
	deps := Deps{
		Env:             env,
		JSON:            stdJSONCodec{},
		TOML:            portTOMLParser{},
		GlobFinder:      testGlobFinder{root: tmp},
		WindowsResource: func() WindowsResourceCompiler { return winRes },
		WriteRoot:       filepath.Join(tmp, "target"),
	}
	res, err := TryBuild(attrs, deps)
	if err != nil {
		t.Fatalf("TryBuild failed: %v", err)
	}
	if !winRes.compiled {
		t.Fatal("expected WindowsResourceCompiler.Compile to be called")
	}
	if !winRes.hasManifest || winRes.manifest != DefaultAppManifestXML {
		t.Fatal("expected default windows-app-manifest.xml verbatim")
	}
	if len(winRes.rc) != 1 || winRes.rc[0] != "// extra rc" {
		t.Fatalf("unexpected appended rc: %v", winRes.rc)
	}
	wantVer := uint64((2 << 48) | (3 << 32) | (4 << 16) | 9)
	if winRes.versionInfo[VersionInfoFileVersion] != wantVer || winRes.versionInfo[VersionInfoProductVersion] != wantVer {
		t.Fatalf("unexpected versionInfo: %+v", winRes.versionInfo)
	}
	if winRes.kv["FileVersion"] != "2.3.4+9" || winRes.kv["ProductVersion"] != "2.3.4+9" {
		t.Fatalf("unexpected version strings: %+v", winRes.kv)
	}
	if winRes.kv["ProductName"] != "Widget App" || winRes.kv["FileDescription"] != "Widget App" {
		t.Fatalf("unexpected product/desc: %+v", winRes.kv)
	}
	if winRes.kv["CompanyName"] != "acme" || winRes.kv["LegalCopyright"] != "Copyright Acme" {
		t.Fatalf("unexpected company/copyright: %+v", winRes.kv)
	}
	if winRes.iconID != "32512" || winRes.iconPath != iconPath {
		t.Fatalf("unexpected icon: (%q, %q)", winRes.iconPath, winRes.iconID)
	}
	hasMeta := false
	for _, d := range res.Directives {
		if d.Kind == DirectiveStaticVCRuntimeMetabuild {
			hasMeta = true
		}
	}
	if !hasMeta {
		t.Fatalf("expected DirectiveStaticVCRuntimeMetabuild in %v", res.Directives)
	}
}

func TestWindowsGnuCopiesWebView2Loader(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "target", "debug", "build", "app-1", "out")
	wv2Dir := filepath.Join(tmp, "target", "debug", "build", "webview2-com-sys-xyz", "out", "x64")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wv2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wv2Dir, "WebView2Loader.dll"), []byte("dll"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "icons", "icon.ico"), []byte("ico"), 0o644); err != nil {
		t.Fatal(err)
	}
	conf := `{"identifier":"com.acme.gnu","bundle":{"publisher":"Acme Inc"}}`
	if err := os.WriteFile(filepath.Join(tmp, "tauri.conf.json"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	winRes := newFakeWinRes()
	env := newFakeEnv(tmp, map[string]string{
		"CARGO_CFG_TARGET_OS":   "windows",
		"CARGO_CFG_TARGET_ENV":  "gnu",
		"CARGO_CFG_TARGET_ARCH": "x86_64",
		"TARGET":                "x86_64-pc-windows-gnu",
		"DEP_TAURI_DEV":         "true",
		"CARGO_PKG_NAME":        "gnu-pkg",
		"OUT_DIR":               outDir,
	})
	deps := Deps{
		Env:             env,
		JSON:            stdJSONCodec{},
		TOML:            portTOMLParser{},
		GlobFinder:      testGlobFinder{root: tmp},
		WindowsResource: func() WindowsResourceCompiler { return winRes },
		WriteRoot:       filepath.Join(tmp, "target"),
	}
	if _, err := TryBuild(NewAttributes().ConfigPath(filepath.Join(tmp, "tauri.conf.json")), deps); err != nil {
		t.Fatalf("TryBuild failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(tmp, "target", "debug", "WebView2Loader.dll"))
	if err != nil || string(got) != "dll" {
		t.Fatalf("expected WebView2Loader.dll copied, got %q err=%v", got, err)
	}
	if winRes.kv["FileDescription"] != "gnu-pkg" || winRes.kv["CompanyName"] != "Acme Inc" {
		t.Fatalf("unexpected fallback strings: %+v", winRes.kv)
	}
}

func TestCopyFrameworksAndEscapeProtection(t *testing.T) {
	tmp := t.TempDir()
	writeRoot := filepath.Join(tmp, "out")
	if err := os.MkdirAll(writeRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	// Reject traversal outside WriteRoot.
	if _, err := safeJoinUnder(writeRoot, filepath.Join("..", "escape.txt")); err == nil {
		t.Fatal("expected .. traversal to be rejected")
	}

	// Reject symlink escape outside WriteRoot (skip on Windows if unprivileged).
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(writeRoot, "link")
	if err := os.Symlink(outside, linkPath); err == nil {
		if _, err := safeJoinUnder(writeRoot, filepath.Join("link", "evil.txt")); err == nil {
			t.Fatal("expected symlink escape outside WriteRoot to be rejected")
		}
	} else if runtime.GOOS != "windows" {
		t.Fatalf("unexpected symlink failure: %v", err)
	}

	// Framework copying with .framework, .dylib, and invalid slash name.
	home := filepath.Join(tmp, "home")
	fwSrc := filepath.Join(home, "Library", "Frameworks", "Demo.framework")
	if err := os.MkdirAll(fwSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fwSrc, "Demo"), []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	dylibSrc := filepath.Join(tmp, "libfoo.dylib")
	if err := os.WriteFile(dylibSrc, []byte("dylib"), 0o644); err != nil {
		t.Fatal(err)
	}
	destDir := filepath.Join(writeRoot, "Frameworks")
	deps := Deps{HomeDir: home, DisableSystemFrameworks: true}
	if err := copyFrameworks(destDir, []string{"Demo", dylibSrc}, writeRoot, deps); err != nil {
		t.Fatalf("copyFrameworks failed: %v", err)
	}
	if !pathExists(filepath.Join(destDir, "Demo.framework", "Demo")) {
		t.Fatal("expected Demo.framework copied")
	}
	if !pathExists(filepath.Join(destDir, "libfoo.dylib")) {
		t.Fatal("expected libfoo.dylib copied")
	}
	if err := copyFrameworks(destDir, []string{"bad/path"}, writeRoot, deps); err == nil || !strings.Contains(err.Error(), ".framework extension") {
		t.Fatalf("expected .framework extension error, got %v", err)
	}
}

func TestConfigPathSpacesAndUnknownFieldHint(t *testing.T) {
	tmp := t.TempDir()
	spacedDir := filepath.Join(tmp, "my config dir")
	if err := os.MkdirAll(spacedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	confPath := filepath.Join(spacedDir, "tauri.conf.json")
	if err := os.WriteFile(confPath, []byte(`{"identifier":"com.example.spaced"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(tmp, "target", "debug", "build", "app-1", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	env := newFakeEnv(tmp, map[string]string{
		"CARGO_CFG_TARGET_OS": "linux",
		"TARGET":              "x86_64-unknown-linux-gnu",
		"DEP_TAURI_DEV":       "true",
		"OUT_DIR":             outDir,
	})
	deps := Deps{
		Env:        env,
		JSON:       stdJSONCodec{},
		TOML:       portTOMLParser{},
		GlobFinder: testGlobFinder{root: tmp},
		WriteRoot:  filepath.Join(tmp, "target"),
	}
	res, err := TryBuild(NewAttributes().ConfigPath(confPath), deps)
	if err != nil {
		t.Fatalf("TryBuild with spaces failed: %v", err)
	}
	if env.vars["TAURI_ENV_TARGET_TRIPLE"] != "x86_64-unknown-linux-gnu" || res.EnvUpdates["TAURI_ENV_TARGET_TRIPLE"] != "x86_64-unknown-linux-gnu" {
		t.Fatalf("expected TAURI_ENV_TARGET_TRIPLE updated, env=%q updates=%v", env.vars["TAURI_ENV_TARGET_TRIPLE"], res.EnvUpdates)
	}

	// Build() appends unknown field hint.
	if err := os.WriteFile(filepath.Join(tmp, "tauri.conf.json"), []byte(`{"bogusField":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Build(deps)
	if err == nil || !strings.Contains(err.Error(), "found an unknown configuration field") {
		t.Fatalf("expected unknown field hint, got %v", err)
	}
}

func TestTryBuildResourceMapAndSidecar(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "target", "debug", "build", "app-1", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "src.txt"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "tool-x86_64-unknown-linux-gnu"), []byte("toolbin"), 0o644); err != nil {
		t.Fatal(err)
	}
	conf := `{
  "identifier": "com.example.resmap",
  "bundle": {
    "resources": {"src.txt": "nested/dst.txt"},
    "externalBin": ["` + filepath.ToSlash(filepath.Join(tmp, "tool")) + `"]
  }
}`
	if err := os.WriteFile(filepath.Join(tmp, "tauri.conf.json"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	env := newFakeEnv(tmp, map[string]string{
		"CARGO_CFG_TARGET_OS": "linux",
		"TARGET":              "x86_64-unknown-linux-gnu",
		"DEP_TAURI_DEV":       "true",
		"OUT_DIR":             outDir,
	})
	deps := Deps{
		Env:              env,
		JSON:             stdJSONCodec{},
		TOML:             portTOMLParser{},
		GlobFinder:       testGlobFinder{root: tmp},
		ResourceResolver: fakeResourceResolver{root: tmp},
		WriteRoot:        filepath.Join(tmp, "target"),
	}
	res, err := TryBuild(NewAttributes().ConfigPath(filepath.Join(tmp, "tauri.conf.json")), deps)
	if err != nil {
		t.Fatalf("TryBuild failed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(tmp, "target", "debug", "nested", "dst.txt"))
	if err != nil || string(b) != "data" {
		t.Fatalf("expected mapped resource copied, got %q err=%v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(tmp, "target", "debug", "tool"))
	if err != nil || string(b) != "toolbin" {
		t.Fatalf("expected sidecar copied without triple, got %q err=%v", b, err)
	}
	rawDirs := make([]string, len(res.Directives))
	for i, d := range res.Directives {
		rawDirs[i] = d.Raw
	}
	if !slices.Contains(rawDirs, "cargo:rerun-if-changed="+filepath.Join(tmp, "src.txt")) {
		t.Fatalf("expected rerun-if-changed for resource in %v", rawDirs)
	}
}

func TestIsDevUnsetError(t *testing.T) {
	_, err := IsDev(newFakeEnv("", nil))
	if err == nil || err.Error() != "missing `cargo:dev` instruction, please update tauri to latest" {
		t.Fatalf("unexpected IsDev error: %v", err)
	}
}

func TestRustParent(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", false},
		{"/", "", false},
		{"tauri.conf.json", "", true},
		{"dir/tauri.conf.json", "dir", true},
		{"/dir/tauri.conf.json", "/dir", true},
		{"/tauri.conf.json", "/", true},
		{`dir\tauri.conf.json`, "dir", true},
	}
	for _, tc := range cases {
		got, ok := rustParent(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("rustParent(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
