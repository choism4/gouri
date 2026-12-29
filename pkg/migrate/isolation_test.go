package migrate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

func TestIsolationConfig(t *testing.T) {
	root := t.TempDir()
	src, out := filepath.Join(root, "src-tauri"), filepath.Join(root, "backend")
	writeFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","app":{"security":{"pattern":{"use":"isolation","options":{"dir":"guard"}}}}}`)
	writeFile(t, filepath.Join(src, "tauri.windows.conf.json"), `{"app":{"security":{"pattern":{"options":{"dir":"guard-win"}}}}}`)
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: src, OutputDir: out})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range result.Warnings {
		if strings.Contains(w, "app.security.pattern") {
			t.Fatal(w)
		}
	}
	for os, dir := range map[string]string{"windows": "guard-win", "linux": "guard", "darwin": "guard"} {
		data := result.ConfigJSON
		if overlay := result.PlatformOverlays[core.PlatformConfigFileName(os)]; overlay != nil {
			data, err = core.MergeConfigJSON(data, overlay)
			if err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := core.ParseConfig(data)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: os})
		if err != nil {
			t.Fatal(err)
		}
		p := app.Config.App.Security.Pattern
		if p.Use != "isolation" || filepath.ToSlash(p.Dir) != "../src-tauri/"+dir {
			t.Errorf("%s pattern %+v", os, p)
		}
		if app.Isolation != nil {
			t.Fatal("migration should not require the frontend to be built yet")
		}
	}
}

func TestIsolationPatternValidation(t *testing.T) {
	for _, pattern := range []string{`null`, `{}`, `{"use":"typo"}`, `{"use":"isolation"}`, `{"use":"isolation","options":{}}`, `{"use":"isolation","options":{"dir":true}}`} {
		_, _, err := TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","app":{"security":{"pattern":`+pattern+`}}}`), "Notes")
		if err == nil || !strings.Contains(err.Error(), "app.security.pattern") {
			t.Errorf("%s: %v", pattern, err)
		}
	}
}
