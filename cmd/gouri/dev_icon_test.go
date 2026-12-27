package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestEmbedDevDockIcon(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "go")
	src := filepath.Join(root, "src-tauri")
	for _, d := range []string{app, filepath.Join(src, "icons")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	icns := []byte("icns\x00\x00\x00\x08")
	png := []byte("\x89PNG\r\n\x1a\n")
	for name, raw := range map[string][]byte{"one.icns": icns, "icons/icon.png": png, "other.icns": []byte("other")} {
		if err := os.WriteFile(filepath.Join(src, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	patch := []byte(`{"app":{"enableGTKAppId":true}}`)
	for _, tc := range []struct {
		name  string
		icons []string
		want  []byte
	}{
		{"first", []string{"a.png", "../src-tauri/one.icns", "../src-tauri/other.icns"}, icns},
		{"conventional", []string{"a.png"}, png},
		{"missing first falls back to window icon", []string{"missing.icns", "../src-tauri/one.icns"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg core.Config
			cfg.App.TauriWindowDefaults = true
			cfg.Bundle.Icon = tc.icons
			data, err := embedDevDockIcon(app, cfg, patch)
			if err != nil {
				t.Fatal(err)
			}
			got, err := core.ParseConfigWithOverlay([]byte(`{"productName":"Dock","identifier":"org.example.dock","version":"1.0.0"}`), data)
			if err != nil {
				t.Fatal(err)
			}
			if !got.App.EnableGTKAppID || !bytes.Equal(got.App.DevDockIconData, tc.want) {
				t.Errorf("unexpected dev patch: %s", data)
			}
		})
	}
	var cfg core.Config
	cfg.Bundle.Icon = []string{"../src-tauri/other.icns"}
	if raw, err := embedDevDockIcon(app, cfg, patch); err != nil || !bytes.Equal(raw, patch) {
		t.Errorf("native: %q, %v", raw, err)
	}
	cfg.App.TauriWindowDefaults = true
	if _, err := embedDevDockIcon(app, cfg, nil); err == nil {
		t.Fatal("embedded unrelated data")
	}
}
