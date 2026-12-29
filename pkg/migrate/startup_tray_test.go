package migrate

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

func TestTauriStartupTray(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("tauri.conf.json", []byte(`{"identifier":"org.example.tray","app":{"windows":[],"trayIcon":{"id":"primary","iconPath":"base.png","iconAsTemplate":true,"menuOnLeftClick":false,"tooltip":"Ready","title":"App"}}}`))
	put("tauri.macos.conf.json", []byte(`{"app":{"trayIcon":{"iconPath":"mac.png","showMenuOnLeftClick":false,"icon-is-template":true,"show-menu-on-right-click":false,"autosave-name":"org.example.primary"}}}`))
	for i, name := range []string{"base.png", "mac.png"} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, i+1, 1))); err != nil {
			t.Fatal(err)
		}
		put(name, b.Bytes())
	}
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}, "gouri.macos.conf.json": {Data: result.PlatformOverlays["gouri.macos.conf.json"]}}
	for _, system := range []string{"windows", "darwin", "linux"} {
		c, err := core.ParseConfigFS(files, system)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(c, desktopadapter.Settings{GOOS: system})
		if err != nil {
			t.Fatal(err)
		}
		tray := app.Config.App.TrayIcon
		if tray == nil {
			t.Fatalf("%s: missing startup tray: %v", system, result.Warnings)
		}
		want := "base.png"
		if system == "darwin" {
			want = "mac.png"
		}
		if system == "darwin" {
			if !tray.IconIsTemplate || tray.ShowMenuOnRightClick || tray.AutosaveName == nil || *tray.AutosaveName != "org.example.primary" {
				t.Errorf("2.13 overlay: %+v", tray)
			}
		} else if tray.IconIsTemplate || !tray.ShowMenuOnRightClick || tray.AutosaveName != nil {
			t.Errorf("%s default tray: %+v", system, tray)
		}
		expected, _ := os.ReadFile(filepath.Join(dir, want))
		if !bytes.Equal(app.TrayIconData, expected) {
			t.Error("wrong tray bytes on", system)
		}
		if tray.IconPath != want || tray.ID == nil || *tray.ID != "primary" || !tray.IconAsTemplate || tray.Tooltip == nil || *tray.Tooltip != "Ready" || tray.Title == nil || *tray.Title != "App" || tray.ShowMenuOnLeftClick != (system != "darwin") || tray.MenuOnLeftClick || len(app.Config.App.Windows) != 0 {
			t.Errorf("%s: %+v", system, tray)
		}
	}
}

func TestTrayImageMustBeAProjectImage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.png"), b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "invalid.png"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside.png", "invalid.png", "missing.png"} {
		if data, err := readProjectIcon(dir, name); err == nil || len(data) != 0 {
			t.Errorf("unexpected image from %s", name)
		}
	}
	if data, err := readProjectIcon("", filepath.Join(root, "outside.png")); err == nil || len(data) != 0 {
		t.Error("byte-only migration read a file")
	}
}
