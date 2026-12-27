package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/gstasset"
)

func TestGStreamerAssetTargets(t *testing.T) {
	for _, tc := range []struct{ cli, arch, want string }{
		{"", "amd64", ""}, {"2.12.8", "arm64", ""}, {"2.13.1", "386", ""}, {"2.13.0", "arm64", "aarch64"}, {"2.13.1", "amd64", "x86_64"},
	} {
		got, ok := gstAssetFor(tc.cli, tc.arch)
		if got.Arch != tc.want || ok != (tc.want != "") || ok && len(got.SHA256) != 64 {
			t.Errorf("%s/%s: got %+v, %v", tc.cli, tc.arch, got, ok)
		}
	}
}

func TestGStreamerAssetFiles(t *testing.T) {
	dir := t.TempDir()
	good := []byte("fixture")
	target := gstasset.Target{Arch: "aarch64", SHA256: sha256Hex(good)}
	cached := filepath.Join(target.Cache(dir), gstAssetName)
	writeTestFile(t, cached, string(good))
	t.Setenv(gstAssetOverride, "")
	got, err := loadGSTAsset(target, dir)
	if err != nil || !bytes.Equal(got, good) {
		t.Fatalf("existing cache: %s, %v", got, err)
	}
	override := filepath.Join(dir, "plugin.so")
	writeTestFile(t, override, "different")
	t.Setenv(gstAssetOverride, override)
	if _, err := loadGSTAsset(target, dir); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("unrecognized override: %v", err)
	}
	writeTestFile(t, override, string(good))
	if got, err := loadGSTAsset(target, dir); err != nil || !bytes.Equal(got, good) {
		t.Fatalf("local plugin: %s, %v", got, err)
	}
	if b, err := os.ReadFile(cached); err != nil || !bytes.Equal(b, good) {
		t.Fatalf("changed Tauri cache: %q, %v", b, err)
	}
}

func TestGStreamerAssetLayout(t *testing.T) {
	const plugin = "usr/lib/Notes Viewer/gstreamer-1.0/libgsttauriasset.so"
	files, err := addLinuxAssetPlugin(nil, "Notes Viewer", []byte("plugin"), 0644)
	if err != nil || len(files) != 1 || files[0].rel != plugin || files[0].mode != 0644 {
		t.Fatalf("deb: %+v, %v", files, err)
	}
	if _, err := addLinuxAssetPlugin(files, "Notes Viewer", []byte("again"), 0644); err == nil {
		t.Fatal("duplicate plugin was accepted")
	}
	if _, err := addLinuxAssetPlugin(nil, "../app", []byte("plugin"), 0644); err == nil {
		t.Fatal("non-local product name")
	}
	dir, app := newInstallerFixture(t, "demo-app", "libx.so")
	cfg := installerTestConfig()
	cfg.ProductName = "Notes Viewer"
	cfg.Build.CargoPackageName = "viewer"
	rpm, err := rpmPayloadFiles(dir, cfg, app, rpmConfig(cfg), []byte("plugin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/usr/lib/Notes Viewer", "/usr/lib/Notes Viewer/gstreamer-1.0", "/" + plugin} {
		if !slices.ContainsFunc(rpm, func(f rpmFile) bool { return f.path == p && f.mode == 0755 && f.dir == (p != "/"+plugin) }) {
			t.Errorf("missing %s", p)
		}
	}
}

func TestGStreamerDevEnvironment(t *testing.T) {
	env := []string{"KEEP=1", "GST_PLUGIN_PATH=previous"}
	cmd, clean, err := (devProject{mediaDir: "plugins"}).launchCommand(filepath.Join(t.TempDir(), "app"), env)
	if err != nil {
		t.Fatal(err)
	}
	defer clean()
	want := "GST_PLUGIN_PATH=plugins" + string(os.PathListSeparator) + "previous"
	if !slices.Equal(cmd.Env, []string{"KEEP=1", want}) || env[1] != "GST_PLUGIN_PATH=previous" {
		t.Fatalf("command env %v, parent %v", cmd.Env, env)
	}
}
