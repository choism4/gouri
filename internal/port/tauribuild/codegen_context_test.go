// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauribuild

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
