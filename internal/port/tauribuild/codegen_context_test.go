// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauricodegen"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type fakeCodegenRunner struct {
	cfg       tauriutils.Config
	cfgParent string
	gotPath   string
	gotInput  CodegenInput
	code      string
}

func (f *fakeCodegenRunner) GetConfig(p string) (tauriutils.Config, string, error) {
	f.gotPath = p
	return f.cfg, f.cfgParent, nil
}

func (f *fakeCodegenRunner) GenerateContext(in CodegenInput) (string, error) {
	f.gotInput = in
	return f.code, nil
}

func TestCodegenContext(t *testing.T) {
	tmp := t.TempDir()
	outDir := filepath.Join(tmp, "out")
	distDir := filepath.Join(tmp, "dist")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	extraPlist := "Extra.plist"
	if err := os.WriteFile(filepath.Join(tmp, extraPlist), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := tauriutils.DefaultConfig()
	cfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistDirectory, Directory: "dist"}
	cfg.Bundle.Icon = []string{"icons/a.png"}
	cfg.App.TrayIcon = &tauriutils.TrayIconConfig{IconPath: "icons/tray.png"}
	cfg.Bundle.MacOS.InfoPlist = &extraPlist

	runner := &fakeCodegenRunner{cfg: cfg, cfgParent: tmp, code: "// generated"}
	env := newFakeEnv(tmp, map[string]string{
		"DEP_TAURI_DEV": "false",
		"OUT_DIR":       outDir,
	})
	deps := Deps{Env: env, CodegenRunner: runner, HostOS: "darwin", WriteRoot: outDir}
	ctx := NewCodegenContext().ConfigPath("custom/tauri.conf.json").OutFile("sub/ctx.rs").Capability("cap.json")
	var res BuildResult
	outPath, err := ctx.tryBuild(deps, &res)
	if err != nil {
		t.Fatalf("tryBuild failed: %v", err)
	}
	if runner.gotPath != "custom/tauri.conf.json" {
		t.Fatalf("unexpected config path: %q", runner.gotPath)
	}
	if runner.gotInput.Dev || len(runner.gotInput.Capabilities) != 1 || runner.gotInput.Capabilities[0] != "cap.json" {
		t.Fatalf("unexpected CodegenInput: %+v", runner.gotInput)
	}
	data, err := os.ReadFile(outPath)
	if err != nil || string(data) != "// generated\n" {
		t.Fatalf("unexpected generated file: %q err=%v", data, err)
	}
	rawDirs := make([]string, len(res.Directives))
	for i, d := range res.Directives {
		rawDirs[i] = d.Raw
	}
	for _, want := range []string{
		"cargo:rerun-if-changed=" + distDir,
		"cargo:rerun-if-changed=" + rustJoin(tmp, "icons/a.png"),
		"cargo:rerun-if-changed=" + rustJoin(tmp, "icons/tray.png"),
		"cargo:rerun-if-changed=" + rustJoin(tmp, "Info.plist"),
		"cargo:rerun-if-changed=" + rustJoin(tmp, "Extra.plist"),
	} {
		if !slices.Contains(rawDirs, want) {
			t.Errorf("missing directive %q in %v", want, rawDirs)
		}
	}

	// Non-macOS skips Info.plist watch.
	res = BuildResult{}
	deps.HostOS = "linux"
	if _, err := ctx.tryBuild(deps, &res); err != nil {
		t.Fatalf("linux tryBuild failed: %v", err)
	}
	for _, d := range res.Directives {
		if strings.Contains(d.Raw, "Info.plist") {
			t.Fatalf("did not expect Info.plist watch on linux: %v", res.Directives)
		}
	}

	// OutFile traversal is rejected.
	if _, err := NewCodegenContext().OutFile(filepath.Join("..", "evil.rs")).tryBuild(deps, &res); err == nil {
		t.Fatal("expected traversal rejection")
	}

	// Missing OUT_DIR error matches upstream.
	delete(env.vars, "OUT_DIR")
	if _, err := NewCodegenContext().tryBuild(deps, &res); err == nil || err.Error() != "unable to find OUT_DIR during tauri-build" {
		t.Fatalf("unexpected error: %v", err)
	}

	// Absolute asset/icon/plist paths are not doubled.
	absIcon := "/abs/icon.png"
	absPlist := "/abs/Info.plist"
	if got := rustJoin("/proj", absIcon); got != absIcon {
		t.Fatalf("expected %q, got %q", absIcon, got)
	}
	if got := rustJoin("/proj", absPlist); got != absPlist {
		t.Fatalf("expected %q, got %q", absPlist, got)
	}
}

func makeTestRGBA8PNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if x == w-1 && y == h-1 {
				a = 200
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 12, G: 120, B: 230, A: a})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestCodegenContextRealTauricodegenAndCompile(t *testing.T) {
	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "proj")
	distDir := filepath.Join(projDir, "dist")
	iconsDir := filepath.Join(projDir, "icons")
	outRel := filepath.Join(tmp, "out")
	outDev := filepath.Join(tmp, "out-dev")
	for _, d := range []string{distDir, iconsDir, outRel, outDev} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	iconBytes := makeTestRGBA8PNG(2, 2)
	if err := os.WriteFile(filepath.Join(iconsDir, "icon.png"), iconBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(iconsDir, "tray.png"), iconBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict></dict></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	htmlContent := "<!DOCTYPE html><html><head><style>body{margin:0}</style></head><body><script>console.log(1)</script></body></html>"
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte(htmlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "app.js"), []byte("window.ok = true;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "한글.txt"), []byte("korean-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgJSON := `{
  "productName": "SampleApp",
  "version": "1.2.3",
  "identifier": "com.example.sample",
  "build": {
    "frontendDist": "dist"
  },
  "app": {
    "security": {
      "csp": "default-src 'self'"
    },
    "trayIcon": {
      "iconPath": "icons/tray.png"
    }
  },
  "bundle": {
    "icon": ["icons/icon.png"]
  }
}`
	if err := os.WriteFile(filepath.Join(projDir, "tauri.conf.json"), []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "Cargo.toml"), []byte("[package]\nname = \"sample-app\"\nversion = \"1.2.3\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Release build via CodegenContext.tryBuild with defaultCodegenRunner (Deps.CodegenRunner == nil).
	relEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV":           "false",
		"OUT_DIR":                 outRel,
		"CARGO_MANIFEST_DIR":      projDir,
		"CARGO_PKG_NAME":          "sample-app",
		"CARGO_PKG_VERSION":       "1.2.3",
		"CARGO_PKG_AUTHORS":       "Example",
		"CARGO_PKG_DESCRIPTION":   "Sample",
		"CARGO_CFG_TARGET_OS":     "macos",
		"CARGO_CFG_TARGET_ARCH":   "aarch64",
		"CARGO_CFG_TARGET_ENV":    "",
		"TARGET":                  "aarch64-apple-darwin",
		"TAURI_ENV_TARGET_TRIPLE": "aarch64-apple-darwin",
	})
	relDeps := Deps{Env: relEnv, HostOS: "darwin", WriteRoot: outRel}
	var relRes BuildResult
	outFile, err := NewCodegenContext().OutFile("ctx_gen.go").tryBuild(relDeps, &relRes)
	if err != nil {
		t.Fatalf("release tryBuild with real tauricodegen failed: %v", err)
	}
	// Verify exact order of cargo:rerun-if-changed directives (dist, icon, tray, Info.plist).
	var reruns []string
	for _, d := range relRes.Directives {
		if d.Kind == DirectiveRerunIfChanged {
			reruns = append(reruns, d.Raw)
		}
	}
	wantReruns := []string{
		"cargo:rerun-if-changed=" + rustJoin(projDir, "dist"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "icons/icon.png"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "icons/tray.png"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "Info.plist"),
	}
	if !slices.Equal(reruns, wantReruns) {
		t.Fatalf("rerun order mismatch:\n got: %v\nwant: %v", reruns, wantReruns)
	}
	goSrc, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(goSrc), tmp) {
		t.Fatalf("generated Go source leaked temp root %q", tmp)
	}

	// 2. Compile and run generated Go package inside internal/port/tauribuild with a main() stub.
	modRoot, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(modRoot, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil && runtime.GOOS != "windows" {
		buildDir, err := os.MkdirTemp(filepath.Join(repoRoot, "internal", "port", "tauribuild"), ".tmp-genpkg-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(buildDir)
		if err := os.WriteFile(filepath.Join(buildDir, "ctx_gen.go"), goSrc, 0o644); err != nil {
			t.Fatal(err)
		}
		// Copy cached asset files and icon files emitted into outRel.
		assetsSrcDir := filepath.Join(outRel, tauricodegen.TargetPath)
		assetsDstDir := filepath.Join(buildDir, tauricodegen.TargetPath)
		if err := os.MkdirAll(assetsDstDir, 0o755); err != nil {
			t.Fatal(err)
		}
		assetEntries, err := os.ReadDir(assetsSrcDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range assetEntries {
			data, err := os.ReadFile(filepath.Join(assetsSrcDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(assetsDstDir, e.Name()), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		rootEntries, err := os.ReadDir(outRel)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range rootEntries {
			if e.IsDir() || e.Name() == "ctx_gen.go" || strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(outRel, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(buildDir, e.Name()), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		mainStub := `package main

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

func main() {
	ea := loadGeneratedAssets()
	idx, err := ea.GetWithError(tauriutils.NewAssetKey("/index.html"))
	if err != nil || !strings.Contains(string(idx), "__TAURI_STYLE_NONCE__") {
		panic(fmt.Sprintf("index.html unexpected: (%q, %v)", string(idx), err))
	}
	js, err := ea.GetWithError(tauriutils.NewAssetKey("/app.js"))
	if err != nil || string(js) != "window.ok = true;\n" {
		panic(fmt.Sprintf("app.js unexpected: (%q, %v)", string(js), err))
	}
	kr, err := ea.GetWithError(tauriutils.NewAssetKey("/한글.txt"))
	if err != nil || string(kr) != "korean-body" {
		panic(fmt.Sprintf("korean file unexpected: (%q, %v)", string(kr), err))
	}
	if generatedDefaultWindowIcon.Width != 2 || generatedTrayIcon.Height != 2 {
		panic("unexpected icon dims")
	}
}
`
		if err := os.WriteFile(filepath.Join(buildDir, "main.go"), []byte(mainStub), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "run", "-p", "2", ".")
		cmd.Dir = buildDir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generated package from tauribuild failed to build/run: %v\n%s", err, out)
		}
	}

	// 3. Dev build with TAURI_CONFIG devUrl skips frontendDist assets and succeeds.
	devEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV":           "true",
		"OUT_DIR":                 outDev,
		"CARGO_MANIFEST_DIR":      projDir,
		"CARGO_PKG_NAME":          "sample-app",
		"CARGO_PKG_VERSION":       "1.2.3",
		"TAURI_ENV_TARGET_TRIPLE": "aarch64-apple-darwin",
		"TAURI_CONFIG":            `{"build":{"devUrl":"http://localhost:5173"}}`,
	})
	devDeps := Deps{Env: devEnv, HostOS: "darwin", WriteRoot: outDev}
	var devRes BuildResult
	devOutFile, err := NewCodegenContext().OutFile("ctx_dev.go").tryBuild(devDeps, &devRes)
	if err != nil {
		t.Fatalf("dev tryBuild failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outDev, tauricodegen.TargetPath)); !os.IsNotExist(err) {
		t.Fatalf("devUrl build must skip embedding frontendDist assets, stat err=%v", err)
	}
	devCode, err := os.ReadFile(devOutFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(devCode), "index.html") {
		t.Fatalf("devUrl build must not embed dist/index.html asset")
	}

	// 4. Missing OUT_DIR with defaultCodegenRunner fails with ErrOutDir (matching upstream order).
	noOutEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV": "false",
	})
	if _, err := NewCodegenContext().tryBuild(Deps{Env: noOutEnv, HostOS: "linux"}, &BuildResult{}); err == nil || !strings.Contains(err.Error(), "OUT_DIR") {
		t.Fatalf("expected OUT_DIR error, got %v", err)
	}

	// 5. WriteRoot containment rejects OUT_DIR outside WriteRoot and writes nothing outside.
	outsideRoot := filepath.Join(tmp, "other-root")
	if err := os.MkdirAll(outsideRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	freshOut := filepath.Join(tmp, "fresh-outside-out")
	freshEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV":           "false",
		"OUT_DIR":                 freshOut,
		"CARGO_MANIFEST_DIR":      projDir,
		"CARGO_PKG_NAME":          "sample-app",
		"CARGO_PKG_VERSION":       "1.2.3",
		"TAURI_ENV_TARGET_TRIPLE": "aarch64-apple-darwin",
	})
	if _, err := NewCodegenContext().tryBuild(Deps{Env: freshEnv, HostOS: "linux", WriteRoot: outsideRoot}, &BuildResult{}); err == nil || !strings.Contains(err.Error(), "outside output root") {
		t.Fatalf("expected WriteRoot rejection, got %v", err)
	}
	if _, err := os.Stat(freshOut); !os.IsNotExist(err) {
		t.Fatalf("WriteRoot rejection created freshOut outside WriteRoot: stat err=%v", err)
	}

	// 6. Verify TryBuild runs CodegenContext at the end when Attributes.Codegen is set.
	tryOut := filepath.Join(tmp, "target", "release", "build", "sample-app-0123456789abcdef", "out")
	if err := os.MkdirAll(tryOut, 0o755); err != nil {
		t.Fatal(err)
	}
	tryEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV":           "false",
		"OUT_DIR":                 tryOut,
		"CARGO_MANIFEST_DIR":      projDir,
		"CARGO_PKG_NAME":          "sample-app",
		"CARGO_PKG_VERSION":       "1.2.3",
		"CARGO_PKG_AUTHORS":       "Example",
		"CARGO_PKG_DESCRIPTION":   "Sample",
		"CARGO_CFG_TARGET_OS":     "macos",
		"CARGO_CFG_TARGET_ARCH":   "aarch64",
		"CARGO_CFG_TARGET_ENV":    "",
		"TARGET":                  "aarch64-apple-darwin",
		"TAURI_ENV_TARGET_TRIPLE": "aarch64-apple-darwin",
	})
	tryDeps := Deps{Env: tryEnv, HostOS: "darwin", WriteRoot: tryOut, TargetWriteRoot: filepath.Join(tmp, "target")}
	tryRes, err := TryBuild(NewAttributes().Codegen(NewCodegenContext().OutFile("try_gen.go")), tryDeps)
	if err != nil {
		t.Fatalf("TryBuild with Codegen failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tryOut, "try_gen.go")); err != nil {
		t.Fatalf("expected TryBuild output try_gen.go: %v", err)
	}
	// Compare ordered emitted directives directly against unmodified tauri-build 2.7.6 output.
	gotDirs := make([]string, len(tryRes.Directives))
	for i, d := range tryRes.Directives {
		gotDirs[i] = d.Raw
	}
	wantDirs := []string{
		"cargo:rerun-if-env-changed=TAURI_CONFIG",
		"cargo:rustc-check-cfg=cfg(desktop)",
		"cargo:rustc-cfg=desktop",
		"cargo:rustc-check-cfg=cfg(mobile)",
		"cargo:rerun-if-changed=" + rustJoin(projDir, "tauri.conf.json"),
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_APP_NAME=sample",
		"cargo:rustc-env=TAURI_ANDROID_PACKAGE_NAME_PREFIX=com_example",
		"cargo:rustc-check-cfg=cfg(dev)",
		"cargo:PERMISSION_FILES_PATH=" + filepath.Join(tryOut, "app-manifest", "__app__-permission-files"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "capabilities"),
		"cargo:rerun-if-env-changed=REMOVE_UNUSED_COMMANDS",
		"cargo:rustc-env=TAURI_ENV_TARGET_TRIPLE=aarch64-apple-darwin",
		"cargo:rustc-env=MACOSX_DEPLOYMENT_TARGET=10.13",
		"cargo:rerun-if-changed=" + rustJoin(projDir, "dist"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "icons/icon.png"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "icons/tray.png"),
		"cargo:rerun-if-changed=" + rustJoin(projDir, "Info.plist"),
	}
	if !slices.Equal(gotDirs, wantDirs) {
		t.Errorf("emitted directives mismatch vs unmodified tauri-build 2.7.6:\n got: %v\nwant: %v", gotDirs, wantDirs)
	}
	// Compare cached icon & asset SHA-256 digests directly against unmodified tauri-build 2.7.6 output
	// (Go intentionally omits original extensions on tauri-codegen-assets/<blake3> filenames for //go:embed).
	wantDigests := map[string]string{
		"d282f3078ecb7a5ae2ae4796dc0ef66981d80814bef7bc562ead12eedbedc15c":                            "da00379602b2285869c9f38b11b2dd36431592b3e478efeb43d05becb2fc4af7",
		tauricodegen.TargetPath + "/38f71bd99835927fd4c08f39e5ed17a72d1b24eb63f3dca99f5467a8a1c60185": "5f246ac6d72d2b598cd24212451edb2c73a16aea09aeea5506a99c2bccc4a068",
		tauricodegen.TargetPath + "/c6951832264652cee8c0a2240a9355bae3b2ac46c637a69a9da574ec35418e61": "85b6dd2eb74736122052b4050bc4c7fe41e29519dc63aca5d7060d6e0d50516b",
		tauricodegen.TargetPath + "/f6f2dc9c3a9170a3a567753f0ab6651aec71d3f35385badfba6b40ea3b5d684e": "b2c4fe82a972f76dbb7cb7ea5fdaae9d6baa4efc236829aafd5325b3d479d08f",
	}
	for rel, wantSHA := range wantDigests {
		b, err := os.ReadFile(filepath.Join(tryOut, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("missing expected cached file %s: %v", rel, err)
			continue
		}
		sum := sha256.Sum256(b)
		if gotSHA := hex.EncodeToString(sum[:]); gotSHA != wantSHA {
			t.Errorf("%s sha256 = %s, want %s (len=%d)", rel, gotSHA, wantSHA, len(b))
		}
	}

	// 7. Verify Linux and Windows target triples work headlessly (no Info.plist on non-macOS).
	for _, tc := range []struct {
		name   string
		hostOS string
		triple string
	}{
		{name: "linux", hostOS: "linux", triple: "x86_64-unknown-linux-gnu"},
		{name: "windows", hostOS: "windows", triple: "x86_64-pc-windows-msvc"},
	} {
		tOut := filepath.Join(tmp, "out-"+tc.name)
		if err := os.MkdirAll(tOut, 0o755); err != nil {
			t.Fatal(err)
		}
		tEnv := newFakeEnv(projDir, map[string]string{
			"DEP_TAURI_DEV":           "false",
			"OUT_DIR":                 tOut,
			"CARGO_MANIFEST_DIR":      projDir,
			"CARGO_PKG_NAME":          "sample-app",
			"CARGO_PKG_VERSION":       "1.2.3",
			"TAURI_ENV_TARGET_TRIPLE": tc.triple,
		})
		var tRes BuildResult
		tOutFile, err := NewCodegenContext().OutFile("ctx_"+tc.name+".go").tryBuild(Deps{Env: tEnv, HostOS: tc.hostOS, WriteRoot: tOut}, &tRes)
		if err != nil {
			t.Fatalf("%s tryBuild failed: %v", tc.name, err)
		}
		for _, d := range tRes.Directives {
			if strings.Contains(d.Raw, "Info.plist") {
				t.Errorf("%s build must not watch Info.plist: %v", tc.name, d.Raw)
			}
		}
		data, err := os.ReadFile(tOutFile)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) == 0 || strings.Contains(string(data), tmp) {
			t.Errorf("%s generated source empty or leaked tmp root", tc.name)
		}
		if tc.name == "windows" && !strings.Contains(string(data), "generatedDefaultWindowIconFromResource") {
			t.Errorf("expected generatedDefaultWindowIconFromResource in windows generated source")
		}
	}
}

func TestCodegenReview254FixesAndMutations(t *testing.T) {
	// 1. Empty TAURI_ENV_TARGET_TRIPLE="" selects Target::Linux, never host OS.
	emptyTripleEnv := newFakeEnv(t.TempDir(), map[string]string{"TAURI_ENV_TARGET_TRIPLE": ""})
	if got := tauriTargetFromEnv(emptyTripleEnv, "darwin"); got != tauriutils.TargetLinux {
		t.Fatalf("tauriTargetFromEnv empty triple = %v, want linux", got)
	}
	if got := aclTargetFromEnv(emptyTripleEnv, "darwin"); got != acl.TargetLinux {
		t.Fatalf("aclTargetFromEnv empty triple = %v, want linux", got)
	}
	if got := aclTargetFromEnv(emptyTripleEnv, "windows"); got != acl.TargetLinux {
		t.Fatalf("aclTargetFromEnv empty triple (windows host) = %v, want linux", got)
	}
	// HostOS fallback when TAURI_ENV_TARGET_TRIPLE is unset.
	unsetTripleEnv := newFakeEnv(t.TempDir(), map[string]string{})
	if got := tauriTargetFromEnv(unsetTripleEnv, "windows"); got != tauriutils.TargetWindows {
		t.Fatalf("tauriTargetFromEnv unset triple (windows host) = %v, want windows", got)
	}
	if got := aclTargetFromEnv(unsetTripleEnv, "windows"); got != acl.TargetWindows {
		t.Fatalf("aclTargetFromEnv unset triple (windows host) = %v, want windows", got)
	}
	// Triple overrides HostOS.
	winTripleEnv := newFakeEnv(t.TempDir(), map[string]string{"TAURI_ENV_TARGET_TRIPLE": "x86_64-pc-windows-msvc"})
	if got := tauriTargetFromEnv(winTripleEnv, "linux"); got != tauriutils.TargetWindows {
		t.Fatalf("tauriTargetFromEnv win triple = %v, want windows", got)
	}
	if got := aclTargetFromEnv(winTripleEnv, "linux"); got != acl.TargetWindows {
		t.Fatalf("aclTargetFromEnv win triple = %v, want windows", got)
	}

	// Empty TAURI_ENV_TARGET_TRIPLE selects tauri.linux.conf.json over tauri.macos.conf.json.
	platDir := t.TempDir()
	writeTestFile(t, filepath.Join(platDir, "tauri.conf.json"), `{"identifier":"com.example.empty"}`)
	writeTestFile(t, filepath.Join(platDir, "tauri.linux.conf.json"), `{"productName":"FromLinux"}`)
	writeTestFile(t, filepath.Join(platDir, "tauri.macos.conf.json"), `{"productName":"FromMacOS"}`)
	r := defaultCodegenRunner{deps: Deps{Env: newFakeEnv(platDir, map[string]string{"TAURI_ENV_TARGET_TRIPLE": ""}), HostOS: "darwin"}}
	cfg, _, err := r.GetConfig("tauri.conf.json")
	if err != nil {
		t.Fatalf("GetConfig empty triple failed: %v", err)
	}
	if cfg.ProductName == nil || *cfg.ProductName != "FromLinux" {
		t.Fatalf("productName = %v, want FromLinux", cfg.ProductName)
	}
	// Deps.Env == nil path respects os.LookupEnv("TAURI_ENV_TARGET_TRIPLE") == "".
	t.Setenv("TAURI_ENV_TARGET_TRIPLE", "")
	cfgNil, _, err := (defaultCodegenRunner{deps: Deps{HostOS: "darwin"}}).GetConfig(filepath.Join(platDir, "tauri.conf.json"))
	if err != nil {
		t.Fatalf("GetConfig (nil Env) empty triple failed: %v", err)
	}
	if cfgNil.ProductName == nil || *cfgNil.ProductName != "FromLinux" {
		t.Fatalf("nil Env productName = %v, want FromLinux", cfgNil.ProductName)
	}

	// 2. GetConfig resolves relative version file against parent without mutating process cwd.
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	verProj := t.TempDir()
	otherWD := t.TempDir()
	writeTestFile(t, filepath.Join(verProj, "tauri.conf.json"), `{"identifier":"com.example.ver","version":"package.json"}`)
	writeTestFile(t, filepath.Join(verProj, "package.json"), `{"version":"2.3.4"}`)
	writeTestFile(t, filepath.Join(otherWD, "package.json"), `{"version":"9.9.9"}`)
	if err := os.Chdir(otherWD); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	// os.Getwd resolves symlinks (e.g. /var -> /private/var on macOS), so compare
	// against the cwd reported right after chdir rather than the raw t.TempDir path.
	wantWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	verEnv := newFakeEnv(otherWD, map[string]string{})
	verCfg, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(verProj, "tauri.conf.json"))
	if err != nil {
		t.Fatalf("GetConfig relative version failed: %v", err)
	}
	if verCfg.Version == nil || *verCfg.Version != "2.3.4" {
		t.Fatalf("version = %v, want 2.3.4", verCfg.Version)
	}
	if afterWD, err := os.Getwd(); err != nil || afterWD != wantWD {
		t.Fatalf("process cwd mutated from %s to %s (err=%v)", wantWD, afterWD, err)
	}
	// Missing parent/package.json must NOT read otherWD/package.json.
	missVerProj := t.TempDir()
	writeTestFile(t, filepath.Join(missVerProj, "tauri.conf.json"), `{"identifier":"com.example.miss","version":"package.json"}`)
	if _, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(missVerProj, "tauri.conf.json")); err == nil || !strings.Contains(err.Error(), "must be a semver string") {
		t.Fatalf("expected semver error when parent/package.json is missing, got %v", err)
	}
	// Chained version file must NOT resolve a second file from process cwd
	// (tauri-utils 2.10.4 src/config.rs:3972-3975 parses extracted version directly as semver).
	chainProj := t.TempDir()
	writeTestFile(t, filepath.Join(chainProj, "tauri.conf.json"), `{"identifier":"com.example.chain","version":"package.json"}`)
	writeTestFile(t, filepath.Join(chainProj, "package.json"), `{"version":"other.json"}`)
	writeTestFile(t, filepath.Join(otherWD, "other.json"), `{"version":"8.8.8"}`)
	if _, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(chainProj, "tauri.conf.json")); err == nil || !strings.Contains(err.Error(), "must be a semver string") {
		t.Fatalf("expected semver error for chained version file, got %v", err)
	}
	// Direct semver version must NOT read an unrelated file of the same name from process cwd.
	directProj := t.TempDir()
	writeTestFile(t, filepath.Join(directProj, "tauri.conf.json"), `{"identifier":"com.example.direct","version":"1.2.3"}`)
	writeTestFile(t, filepath.Join(otherWD, "1.2.3"), `not-json`)
	directCfg, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(directProj, "tauri.conf.json"))
	if err != nil {
		t.Fatalf("GetConfig direct semver with colliding cwd file failed: %v", err)
	}
	if directCfg.Version == nil || *directCfg.Version != "1.2.3" {
		t.Fatalf("direct version = %v, want 1.2.3", directCfg.Version)
	}
	// Absolute version file path reads that exact file (kills N02).
	absVerFile := filepath.Join(t.TempDir(), "abs-package.json")
	writeTestFile(t, absVerFile, `{"version":"5.6.7"}`)
	absProj := t.TempDir()
	absJSON, err := json.Marshal(map[string]string{"identifier": "com.example.abs", "version": absVerFile})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(absProj, "tauri.conf.json"), string(absJSON))
	absCfg, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(absProj, "tauri.conf.json"))
	if err != nil {
		t.Fatalf("GetConfig absolute version file failed: %v", err)
	}
	if absCfg.Version == nil || *absCfg.Version != "5.6.7" {
		t.Fatalf("absolute version file = %v, want 5.6.7", absCfg.Version)
	}
	// Symlink + ".." in version file: on Unix the OS follows link before ".." (4.5.6);
	// on Windows non-verbatim Win32 paths collapse link\.. lexically before opening (1.1.1),
	// matching Rust std::fs::read_to_string(PathBuf::from("link/../real.json")).
	linkProj := t.TempDir()
	subDeep := filepath.Join(linkProj, "sub", "deep")
	if err := os.MkdirAll(subDeep, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(linkProj, "real.json"), `{"version":"1.1.1"}`)
	writeTestFile(t, filepath.Join(linkProj, "sub", "real.json"), `{"version":"4.5.6"}`)
	if err := os.Symlink(subDeep, filepath.Join(linkProj, "link")); err == nil {
		writeTestFile(t, filepath.Join(linkProj, "tauri.conf.json"), `{"identifier":"com.example.link","version":"link/../real.json"}`)
		linkCfg, _, err := (defaultCodegenRunner{deps: Deps{Env: verEnv, HostOS: "linux"}}).GetConfig(filepath.Join(linkProj, "tauri.conf.json"))
		if err != nil {
			t.Fatalf("GetConfig symlink+.. version file failed: %v", err)
		}
		wantVer := "4.5.6"
		if runtime.GOOS == "windows" {
			wantVer = "1.1.1"
		}
		if linkCfg.Version == nil || *linkCfg.Version != wantVer {
			got := "<nil>"
			if linkCfg.Version != nil {
				got = *linkCfg.Version
			}
			t.Fatalf("symlink+.. version = %q, want %q", got, wantVer)
		}
	}
	// Non-object config root fails cleanly.
	arrProj := t.TempDir()
	writeTestFile(t, filepath.Join(arrProj, "tauri.conf.json"), `[1,2,3]`)
	if _, _, err := (defaultCodegenRunner{deps: Deps{Env: newFakeEnv(arrProj, nil), HostOS: "linux"}}).GetConfig("tauri.conf.json"); err == nil {
		t.Fatal("expected error for non-object config root")
	}
	// cfgPath="/" fails with parent error.
	if _, _, err := (defaultCodegenRunner{deps: Deps{Env: newFakeEnv(arrProj, nil), HostOS: "linux"}}).GetConfig("/"); err == nil {
		t.Fatal("expected error for root cfgPath")
	}

	// 3. Unknown FrontendDistKind returns an error instead of becoming FrontendDistURL.
	var unkCfg tauriutils.Config
	unkCfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistKind(99)}
	unkOut := t.TempDir()
	_, err = (defaultCodegenRunner{deps: Deps{
		Env:       newFakeEnv(t.TempDir(), map[string]string{"OUT_DIR": unkOut}),
		WriteRoot: unkOut,
	}}).GenerateContext(CodegenInput{Config: unkCfg, ConfigParent: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "unsupported frontendDist variant") {
		t.Fatalf("expected unsupported frontendDist variant error, got %v", err)
	}

	// 4. Symlink at out/tauri-codegen-assets (even to an empty dir) or symlinked file inside it escapes WriteRoot -> refused.
	distDir := t.TempDir()
	writeTestFile(t, filepath.Join(distDir, "index.html"), "<html>ok</html>")
	var dirCfg tauriutils.Config
	dirCfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistDirectory, Directory: distDir}
	outside := t.TempDir()
	emptyOutside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	writeTestFile(t, sentinel, "untouched")
	probeLink := filepath.Join(t.TempDir(), "probe")
	if err := os.Symlink(sentinel, probeLink); err == nil {
		_ = os.Remove(probeLink)
		symOut := t.TempDir()
		if err := os.Symlink(emptyOutside, filepath.Join(symOut, tauricodegen.TargetPath)); err != nil {
			t.Fatal(err)
		}
		_, err = (defaultCodegenRunner{deps: Deps{
			Env:       newFakeEnv(t.TempDir(), map[string]string{"OUT_DIR": symOut}),
			WriteRoot: symOut,
		}}).GenerateContext(CodegenInput{Config: dirCfg, ConfigParent: distDir})
		if err == nil || !strings.Contains(err.Error(), "outside output root") {
			t.Fatalf("expected symlinked tauri-codegen-assets refusal, got %v", err)
		}
		if entries, _ := os.ReadDir(emptyOutside); len(entries) != 0 {
			t.Fatalf("symlinked tauri-codegen-assets wrote outside: %v", entries)
		}

		// Symlinked cache file inside tauri-codegen-assets (dangling) pointing outside WriteRoot.
		symProj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(symProj, "dist"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(symProj, "icons"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(symProj, "dist", "index.html"), "<html>sym</html>")
		if err := os.WriteFile(filepath.Join(symProj, "icons", "icon.png"), makeTestRGBA8PNG(2, 2), 0o644); err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, filepath.Join(symProj, "tauri.conf.json"), `{"identifier":"com.example.sym","build":{"frontendDist":"dist"},"bundle":{"icon":["icons/icon.png"]}}`)
		seedOut := t.TempDir()
		if _, err := NewCodegenContext().OutFile("seed.go").tryBuild(Deps{
			Env:       newFakeEnv(symProj, map[string]string{"DEP_TAURI_DEV": "false", "OUT_DIR": seedOut}),
			HostOS:    "linux",
			WriteRoot: seedOut,
		}, &BuildResult{}); err != nil {
			t.Fatalf("seed tryBuild failed: %v", err)
		}
		var iconHash, assetHash string
		seedEntries, err := os.ReadDir(seedOut)
		if err != nil {
			t.Fatal(err)
		}
		for _, de := range seedEntries {
			if !de.IsDir() && len(de.Name()) == 64 {
				iconHash = de.Name()
				break
			}
		}
		assetEntries, err := os.ReadDir(filepath.Join(seedOut, tauricodegen.TargetPath))
		if err != nil {
			t.Fatal(err)
		}
		for _, de := range assetEntries {
			if !de.IsDir() && len(de.Name()) == 64 {
				assetHash = de.Name()
				break
			}
		}
		if iconHash == "" || assetHash == "" {
			t.Fatalf("failed to locate seed hashes: icon=%q asset=%q", iconHash, assetHash)
		}

		// Dangling symlink directly in OUT_DIR (cached icon filename), with both explicit WriteRoot and WriteRoot=="" fallback.
		pwnIcon := filepath.Join(outside, "pwned-icon")
		symIconOut := t.TempDir()
		if err := os.Symlink(pwnIcon, filepath.Join(symIconOut, iconHash)); err != nil {
			t.Fatal(err)
		}
		for _, wr := range []string{symIconOut, ""} {
			_, err = NewCodegenContext().OutFile("ctx.go").tryBuild(Deps{
				Env:       newFakeEnv(symProj, map[string]string{"DEP_TAURI_DEV": "false", "OUT_DIR": symIconOut}),
				HostOS:    "linux",
				WriteRoot: wr,
			}, &BuildResult{})
			if err == nil || !strings.Contains(err.Error(), "outside output root") {
				t.Fatalf("expected dangling icon symlink refusal (WriteRoot=%q), got %v", wr, err)
			}
			if _, statErr := os.Stat(pwnIcon); !os.IsNotExist(statErr) {
				t.Fatalf("dangling icon symlink created file outside WriteRoot (WriteRoot=%q): %v", wr, statErr)
			}
		}

		// Dangling symlink inside OUT_DIR/tauri-codegen-assets (cached asset filename).
		pwnAsset := filepath.Join(outside, "pwned-asset")
		fileSymOut := t.TempDir()
		assetsDir := filepath.Join(fileSymOut, tauricodegen.TargetPath)
		if err := os.MkdirAll(assetsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(pwnAsset, filepath.Join(assetsDir, assetHash)); err != nil {
			t.Fatal(err)
		}
		_, err = NewCodegenContext().OutFile("ctx.go").tryBuild(Deps{
			Env:       newFakeEnv(symProj, map[string]string{"DEP_TAURI_DEV": "false", "OUT_DIR": fileSymOut}),
			HostOS:    "linux",
			WriteRoot: fileSymOut,
		}, &BuildResult{})
		if err == nil || !strings.Contains(err.Error(), "outside output root") {
			t.Fatalf("expected dangling asset symlink refusal, got %v", err)
		}
		if _, statErr := os.Stat(pwnAsset); !os.IsNotExist(statErr) {
			t.Fatalf("dangling asset symlink created file outside WriteRoot: %v", statErr)
		}
	}

	// Missing or empty OUT_DIR in Deps.Env must NOT fall through to process os.Getenv("OUT_DIR").
	procOut := t.TempDir()
	t.Setenv("OUT_DIR", procOut)
	noOutProj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(noOutProj, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(noOutProj, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(noOutProj, "dist", "index.html"), "<html>no-out</html>")
	if err := os.WriteFile(filepath.Join(noOutProj, "icons", "icon.png"), makeTestRGBA8PNG(2, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(noOutProj, "tauri.conf.json"), `{"identifier":"com.example.noout","build":{"frontendDist":"dist"},"bundle":{"icon":["icons/icon.png"]}}`)
	for _, tc := range []struct {
		name string
		vars map[string]string
	}{
		{name: "missing", vars: map[string]string{"DEP_TAURI_DEV": "false"}},
		{name: "empty", vars: map[string]string{"DEP_TAURI_DEV": "false", "OUT_DIR": ""}},
	} {
		wr := t.TempDir()
		_, err := NewCodegenContext().OutFile("noout.go").tryBuild(Deps{
			Env:       newFakeEnv(noOutProj, tc.vars),
			HostOS:    "linux",
			WriteRoot: wr,
		}, &BuildResult{})
		if err == nil || !strings.Contains(err.Error(), "OUT_DIR") {
			t.Fatalf("%s OUT_DIR: expected OUT_DIR error, got %v", tc.name, err)
		}
		if entries, err := os.ReadDir(procOut); err != nil || len(entries) != 0 {
			t.Fatalf("%s OUT_DIR fell through to process OUT_DIR: entries=%v err=%v", tc.name, entries, err)
		}
	}

	// 5. Missing frontendDist + unset OUT_DIR checks frontendDist first (matching upstream).
	var missDistCfg tauriutils.Config
	missDistCfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistDirectory, Directory: "does-not-exist"}
	if _, err := (defaultCodegenRunner{deps: Deps{Env: newFakeEnv(distDir, nil)}}).GenerateContext(CodegenInput{Config: missDistCfg, ConfigParent: distDir}); err == nil || !strings.Contains(err.Error(), "does-not-exist") {
		t.Fatalf("expected missing frontendDist error before OUT_DIR, got %v", err)
	}
	// Empty OUT_DIR="" fails with OUT_DIR error in both defaultCodegenRunner.GenerateContext and tryBuild.
	if _, err := (defaultCodegenRunner{deps: Deps{Env: newFakeEnv(distDir, map[string]string{"OUT_DIR": ""})}}).GenerateContext(CodegenInput{Config: tauriutils.Config{}, ConfigParent: distDir}); err == nil || !strings.Contains(err.Error(), "OUT_DIR") {
		t.Fatalf("expected OUT_DIR error for empty OUT_DIR in GenerateContext, got %v", err)
	}
	emptyOutWR := t.TempDir()
	fake := &fakeCodegenRunner{cfg: tauriutils.Config{}, cfgParent: distDir, code: "package main\n"}
	if _, err := NewCodegenContext().OutFile("empty.go").tryBuild(Deps{
		Env:           newFakeEnv(distDir, map[string]string{"DEP_TAURI_DEV": "false", "OUT_DIR": ""}),
		WriteRoot:     emptyOutWR,
		CodegenRunner: fake,
	}, &BuildResult{}); err == nil || !strings.Contains(err.Error(), "OUT_DIR") {
		t.Fatalf("expected OUT_DIR error for empty OUT_DIR in tryBuild, got %v", err)
	}

	// 6. WriteRoot=="" falls back to OUT_DIR; FrontendDistFiles and HostOS="macos" emit rerun-if-changed.
	fbOut := t.TempDir()
	filesProj := t.TempDir()
	writeTestFile(t, filepath.Join(filesProj, "a.html"), "<html>a</html>")
	if err := os.MkdirAll(filepath.Join(filesProj, "icons"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesProj, "icons", "icon.png"), makeTestRGBA8PNG(2, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(filesProj, "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict></dict></plist>`)
	writeTestFile(t, filepath.Join(filesProj, "tauri.conf.json"), `{"identifier":"com.example.files","build":{"frontendDist":["a.html"]},"bundle":{"icon":["icons/icon.png"]}}`)
	fbEnv := newFakeEnv(filesProj, map[string]string{
		"DEP_TAURI_DEV":     "false",
		"OUT_DIR":           fbOut,
		"CARGO_PKG_NAME":    "my-crate",
		"CARGO_PKG_VERSION": "3.4.5",
	})
	var fbRes BuildResult
	fbPath, err := NewCodegenContext().OutFile("fb.go").tryBuild(Deps{Env: fbEnv, HostOS: "macos"}, &fbRes)
	if err != nil {
		t.Fatalf("WriteRoot fallback + FrontendDistFiles failed: %v", err)
	}
	sawFileWatch, sawPlistWatch := false, false
	for _, d := range fbRes.Directives {
		if d.Raw == "cargo:rerun-if-changed="+rustJoin(filesProj, "a.html") {
			sawFileWatch = true
		}
		if d.Raw == "cargo:rerun-if-changed="+rustJoin(filesProj, "Info.plist") {
			sawPlistWatch = true
		}
	}
	if !sawFileWatch {
		t.Fatalf("expected FrontendDistFiles rerun-if-changed directive, got %v", fbRes.Directives)
	}
	if !sawPlistWatch {
		t.Fatalf("expected HostOS=macos Info.plist rerun-if-changed directive, got %v", fbRes.Directives)
	}
	fbSrc, err := os.ReadFile(fbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"my-crate"`, `"3.4.5"`} {
		if !strings.Contains(string(fbSrc), want) {
			t.Errorf("expected %s in generated source", want)
		}
	}
	// CARGO_FEATURE_ISOLATION="" (present) enables isolation, so a missing isolation dir must fail.
	var isoCfg tauriutils.Config
	isoCfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistFiles, Files: []string{"a.html"}}
	isoCfg.App.Security.Pattern = tauriutils.PatternKind{Use: "isolation", Dir: "iso-missing"}
	isoCfg.Bundle.Icon = []string{"icons/icon.png"}
	isoOut := t.TempDir()
	_, err = (defaultCodegenRunner{deps: Deps{
		Env:       newFakeEnv(filesProj, map[string]string{"OUT_DIR": isoOut, "CARGO_FEATURE_ISOLATION": ""}),
		WriteRoot: isoOut,
	}}).GenerateContext(CodegenInput{Config: isoCfg, ConfigParent: filesProj})
	if err == nil || !strings.Contains(err.Error(), "isolation") {
		t.Fatalf("expected isolation error when CARGO_FEATURE_ISOLATION is set, got %v", err)
	}
	// Configured app.security.capabilities must be forwarded through convertCapabilityEntries.
	var capCfg tauriutils.Config
	capCfg.Build.FrontendDist = &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistFiles, Files: []string{"a.html"}}
	capCfg.Bundle.Icon = []string{"icons/icon.png"}
	capCfg.App.Security.Capabilities = []tauriutils.CapabilityEntry{{IsInlined: false, Reference: "missing-cap"}}
	capOut := t.TempDir()
	_, err = (defaultCodegenRunner{deps: Deps{
		Env:       newFakeEnv(filesProj, map[string]string{"OUT_DIR": capOut}),
		WriteRoot: capOut,
	}}).GenerateContext(CodegenInput{Config: capCfg, ConfigParent: filesProj})
	if err == nil || !strings.Contains(err.Error(), "missing-cap") {
		t.Fatalf("expected missing-cap error when capabilities are forwarded, got %v", err)
	}

	// 7. Direct unit assertions for every tauriConfigAdapter field.
	pName, pVer, devURL := "Demo", "1.0.0", "http://localhost:3000"
	bName, bVer := "DemoBundle", "9.9.9"
	csp := tauriutils.Csp{IsPolicy: true, Policy: "default-src 'self'"}
	devCsp := tauriutils.Csp{IsPolicy: true, Policy: "default-src *"}
	fullCfg := tauriutils.Config{
		ProductName: &pName,
		Version:     &pVer,
		Build: tauriutils.BuildConfig{
			DevURL:       &devURL,
			FrontendDist: &tauriutils.FrontendDist{Kind: tauriutils.FrontendDistFiles, Files: []string{"index.html"}},
		},
		App: tauriutils.AppConfig{
			WithGlobalTauri: true,
			TrayIcon:        &tauriutils.TrayIconConfig{IconPath: "icons/tray.png"},
			Security: tauriutils.SecurityConfig{
				Csp:                                  &csp,
				DevCsp:                               &devCsp,
				Pattern:                              tauriutils.PatternKind{Use: "isolation", Dir: "iso"},
				FreezePrototype:                      true,
				DangerousDisableAssetCspModification: tauriutils.DisabledCspModificationKind{IsList: true, List: []string{"script-src"}},
			},
		},
		Bundle: tauriutils.BundleConfig{
			Icon:  []string{"icons/a.png"},
			MacOS: tauriutils.MacConfig{BundleName: &bName, BundleVersion: &bVer},
		},
	}
	caps := []acl.CapabilityEntry{{Reference: "main"}}
	ad := tauriConfigAdapter{cfg: fullCfg, caps: caps}
	if v, ok := ad.ProductName(); !ok || v != pName {
		t.Errorf("ProductName = (%q, %v)", v, ok)
	}
	if v, ok := ad.Version(); !ok || v != pVer {
		t.Errorf("Version = (%q, %v)", v, ok)
	}
	if v, ok := ad.BuildDevURL(); !ok || v != devURL {
		t.Errorf("BuildDevURL = (%q, %v)", v, ok)
	}
	if fd, ok := ad.BuildFrontendDist(); !ok || fd.Kind != tauricodegen.FrontendDistFiles || len(fd.Files) != 1 {
		t.Errorf("BuildFrontendDist = (%+v, %v)", fd, ok)
	}
	if v, ok := ad.AppCSP(); !ok || v != "default-src 'self'" {
		t.Errorf("AppCSP = (%q, %v)", v, ok)
	}
	if v, ok := ad.AppDevCSP(); !ok || v != "default-src *" {
		t.Errorf("AppDevCSP = (%q, %v)", v, ok)
	}
	if p := ad.AppSecurityPattern(); p.Use != tauricodegen.PatternIsolation || p.Dir != "iso" {
		t.Errorf("AppSecurityPattern = %+v", p)
	}
	if !ad.AppFreezePrototype() {
		t.Error("AppFreezePrototype = false, want true")
	}
	if d := ad.AppDangerousDisableAssetCSPModification(); !d.IsList || len(d.List) != 1 || d.List[0] != "script-src" {
		t.Errorf("AppDangerousDisableAssetCSPModification = %+v", d)
	}
	if !ad.AppWithGlobalTauri() {
		t.Error("AppWithGlobalTauri = false, want true")
	}
	if v, ok := ad.AppTrayIconPath(); !ok || v != "icons/tray.png" {
		t.Errorf("AppTrayIconPath = (%q, %v)", v, ok)
	}
	if icons := ad.BundleIcons(); len(icons) != 1 || icons[0] != "icons/a.png" {
		t.Errorf("BundleIcons = %v", icons)
	}
	if v, ok := ad.MacOSBundleName(); !ok || v != bName {
		t.Errorf("MacOSBundleName = (%q, %v)", v, ok)
	}
	if v, ok := ad.MacOSBundleVersion(); !ok || v != bVer {
		t.Errorf("MacOSBundleVersion = (%q, %v)", v, ok)
	}
	if cc := ad.ConfiguredCapabilities(); len(cc) != 1 || cc[0].Reference != "main" {
		t.Errorf("ConfiguredCapabilities = %+v", cc)
	}
}
