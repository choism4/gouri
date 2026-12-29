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

func TestProjectWindowIcon(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "icons"), 0755); err != nil {
		t.Fatal(err)
	}
	put := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("tauri.conf.json", []byte(`{"identifier":"com.example.icon","bundle":{"icon":["app.ico","one.png","two.png"]}}`))
	put("tauri.linux.conf.json", []byte(`{"bundle":{"icon":["other.ico"]}}`))
	put("tauri.macos.conf.json", []byte(`{"bundle":{"icon":["app.icns","two.png"]}}`))
	data := make(map[string][]byte)
	for i, name := range []string{"one.png", "two.png", "icons/icon.png"} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, i+1, i+1))); err != nil {
			t.Fatal(err)
		}
		data[name] = b.Bytes()
		put(name, b.Bytes())
	}
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, OutputDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(result.Config.App.WindowIconData, data["one.png"]) {
		t.Fatalf("wrong first PNG, warnings %v", result.Warnings)
	}
	files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}}
	for name, b := range result.PlatformOverlays {
		files[name] = &fstest.MapFile{Data: b}
	}
	for system, icon := range map[string]string{"linux": "icons/icon.png", "darwin": "two.png", "windows": ""} {
		cfg, err := core.ParseConfigFS(files, system)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: system})
		if err != nil {
			t.Fatal(err)
		}
		clear(cfg.App.WindowIconData)
		if !bytes.Equal(app.WindowIconData, data[icon]) {
			t.Errorf("%s: want independent bytes for %s, got %d bytes", system, icon, len(app.WindowIconData))
		}
	}
	if b, err := readWindowIcon(dir, []string{"missing.png", "one.png"}); err == nil || b != nil {
		t.Error("silently skipped the first PNG")
	}
	if b, err := readWindowIcon("", []string{"one.png"}); err != nil || b != nil {
		t.Error("read a file without a project directory")
	}
}
