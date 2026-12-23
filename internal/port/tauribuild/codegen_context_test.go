// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	if _, err := NewCodegenContext().OutFile("ctx_dev.go").tryBuild(devDeps, &devRes); err != nil {
		t.Fatalf("dev tryBuild failed: %v", err)
	}

	// 4. Missing OUT_DIR with defaultCodegenRunner fails with ErrOutDir (matching upstream order).
	noOutEnv := newFakeEnv(projDir, map[string]string{
		"DEP_TAURI_DEV": "false",
	})
	if _, err := NewCodegenContext().tryBuild(Deps{Env: noOutEnv, HostOS: "linux"}, &BuildResult{}); err == nil || !strings.Contains(err.Error(), "OUT_DIR") {
		t.Fatalf("expected OUT_DIR error, got %v", err)
	}

	// 5. WriteRoot containment rejects OUT_DIR outside WriteRoot.
	outsideRoot := filepath.Join(tmp, "other-root")
	if err := os.MkdirAll(outsideRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewCodegenContext().tryBuild(Deps{Env: relEnv, HostOS: "linux", WriteRoot: outsideRoot}, &BuildResult{}); err == nil || !strings.Contains(err.Error(), "outside output root") {
		t.Fatalf("expected WriteRoot rejection, got %v", err)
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
		if tc.name == "windows" && !strings.Contains(string(data), "DefaultWindowIconFromResource") && !strings.Contains(string(data), "loadGeneratedAssets") {
			t.Errorf("unexpected windows generated source")
		}
	}
}
