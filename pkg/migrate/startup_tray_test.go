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
	put("tauri.macos.conf.json", []byte(`{"app":{"trayIcon":{"iconPath":"mac.png","showMenuOnLeftClick":false}}}`))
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
		expected, _ := os.ReadFile(filepath.Join(dir, want))
		if !bytes.Equal(app.TrayIconData, expected) {
			t.Error("wrong tray bytes on", system)
		}
		if tray.IconPath != want || tray.ID == nil || *tray.ID != "primary" || !tray.IconAsTemplate || tray.Tooltip == nil || *tray.Tooltip != "Ready" || tray.Title == nil || *tray.Title != "App" || tray.ShowMenuOnLeftClick != (system != "darwin") || tray.MenuOnLeftClick || len(app.Config.App.Windows) != 0 {
			t.Errorf("%s: %+v", system, tray)
		}
	}
}
