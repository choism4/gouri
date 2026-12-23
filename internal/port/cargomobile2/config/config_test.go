// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverLoadWriteAndMetadata(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := Raw{}
	raw.App.Name = "demo"
	raw.App.Identifier = "com.example.demo"
	if err := raw.Write(root); err != nil {
		t.Fatal(err)
	}
	foundRoot, ok, err := DiscoverRoot(nested)
	if err != nil || !ok {
		t.Fatalf("DiscoverRoot = %q ok=%v err=%v", foundRoot, ok, err)
	}
	cfg, origin, err := LoadOrGen(nested, func() (Raw, error) {
		t.Fatal("should load existing mobile.toml, not generate")
		return Raw{}, nil
	})
	if err != nil || origin.FreshlyMinted() {
		t.Fatalf("LoadOrGen origin=%v err=%v", origin, err)
	}
	if cfg.App.Name() != "demo" || cfg.App.Identifier() != "com.example.demo" {
		t.Fatalf("unexpected app: %+v", cfg.App)
	}
	if err := os.WriteFile(
		filepath.Join(root, "Cargo.toml"),
		[]byte("[package]\nname = \"demo\"\nversion = \"0.1.0\"\n\n[package.metadata.cargo-android]\nsupported = false\nvulkan-validation = false\napp-sources = [\"src/a\"]\n\n[package.metadata.cargo-apple]\nsupported = true\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	meta, err := LoadMetadata(root)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Android.Supported || meta.Android.VulkanValidation == nil || *meta.Android.VulkanValidation || !meta.Apple.Supported {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	bike := cfg.BuildABike(nil)
	got, err := bike.Render("{{app.name}}:{{app.identifier}}", nil)
	if err != nil || got != "demo:com.example.demo" {
		t.Fatalf("BuildABike render = %q err %v", got, err)
	}
}
