package migrate

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func TestExplicitEmptyBundleDescription(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "src-tauri")
	writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname='reader'\nversion='1.0.0'\ndescription='Catalog'\n")
	writeFile(t, filepath.Join(dir, "tauri.linux.conf.json"), `{"bundle":{"longDescription":""}}`)
	writeFile(t, filepath.Join(dir, "tauri.macos.conf.json"), `{"bundle":{"longDescription":"Long text"}}`)
	writeFile(t, filepath.Join(dir, "tauri.windows.conf.json"), `{"bundle":{"longDescription":null}}`)
	for _, base := range []string{`{}`, `{"bundle":{"longDescription":"Base text"}}`, `{"bundle":{"longDescription":""}}`} {
		writeFile(t, filepath.Join(dir, "tauri.conf.json"), base)
		result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir, ProjectRoot: root})
		if err != nil {
			t.Fatal(err)
		}
		files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}}
		for name, data := range result.PlatformOverlays {
			files[name] = &fstest.MapFile{Data: data}
		}
		for system, want := range map[string]string{"linux": `""`, "darwin": `"Long text"`, "windows": ""} {
			cfg, err := core.ParseConfigFS(files, system)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(cfg.Bundle)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err = json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			if got := string(fields["longDescription"]); got != want || cfg.Bundle.ShortDescription != "Catalog" {
				t.Errorf("%s %s: longDescription = %q, want %q, summary = %q", base, system, got, want, cfg.Bundle.ShortDescription)
			}
		}
	}
}
