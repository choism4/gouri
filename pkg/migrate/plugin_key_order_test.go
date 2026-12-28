package migrate

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestPluginKeyOrder(t *testing.T) {
	const source = `{"identifier":"org.example.books","plugins":{"notes":{"z":1,"a":2,"f":3,"b":4,"data":null},"list":[{"q":"keep","a":4}],"minimal":{}}}`
	const overlay = `{"plugins":{"notes":{"a":null,"v":5,"h":{"z":1,"a":0}},"list":[{"top":"new","left":4}],"minimal":null}}`
	for _, test := range []struct {
		name, src, overlay string
	}{
		{"json", source, overlay},
		{"json5", `{identifier:'org.example.books',plugins:{notes:{z:1,a:2,f:3,b:4,data:null,},list:[{q:'keep',a:4}],minimal:{}}}`, `{plugins:{notes:{a:null,v:5,h:{z:1,a:0}},list:[{top:'new',left:4}],minimal:null,}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			d := filepath.Join(root, "src-tauri")
			writeFile(t, filepath.Join(d, "tauri.conf."+test.name), test.src)
			writeFile(t, filepath.Join(d, "tauri.linux.conf."+test.name), test.overlay)
			writeFile(t, filepath.Join(d, "Cargo.toml"), `[package]
name="books"
edition="2021"
version="0.1.0"
[dependencies]
tauri="2"
serde_json={version="1",features=["preserve_order"]}
[build-dependencies]
tools={path="../tools"}`)
			writeFile(t, filepath.Join(root, "tools", "Cargo.toml"), `[package]
name="tools"
version="0.1.0"
[target.'cfg(any(target_os="macos",target_arch="aarch64"))'.dependencies]
data={package="serde_json",version="1",features=["preserve_order"]}`)
			result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: d, ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}}
			for name, data := range result.PlatformOverlays {
				files[name] = &fstest.MapFile{Data: data}
			}
			for _, row := range []struct {
				os, arch, want string
				enabled        bool
			}{
				{"linux", "arm64", `{"list":[{"top":"new","left":4}],"notes":{"z":1,"data":null,"f":3,"b":4,"v":5,"h":{"z":1,"a":0}}}`, true},
				{"linux", "amd64", `{"list":[{"left":4,"top":"new"}],"notes":{"b":4,"data":null,"f":3,"h":{"a":0,"z":1},"v":5,"z":1}}`, false},
				{"darwin", "amd64", `{"list":[{"q":"keep","a":4}],"minimal":{},"notes":{"z":1,"a":2,"f":3,"b":4,"data":null}}`, true},
			} {
				cfg, err := core.ParseConfigFS(files, row.os)
				if err != nil {
					t.Fatal(err)
				}
				features, _ := cfg.Build.TauriForArch(row.arch)
				if features == nil || features.JSONConfigOrder != row.enabled || !features.JSONPreserveOrder {
					t.Fatalf("%s/%s: %+v", row.os, row.arch, features)
				}
				if bytes.Contains(cfg.Build.TauriConfigSource, []byte("keep")) || bytes.Contains(cfg.Build.TauriConfigSource, []byte("new")) {
					t.Fatal("order metadata contains the plugin values")
				}
				app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: row.os})
				if err != nil {
					t.Fatal(err)
				}
				data, err := tauriutils.MarshalContextConfig(app.Config, "2.10.4", app.TauriConfigSource, features.JSONConfigOrder)
				if err != nil {
					t.Fatal(err)
				}
				var body struct {
					Plugins json.RawMessage `json:"plugins"`
				}
				if err := json.Unmarshal(data, &body); err != nil {
					t.Fatal(err)
				}
				if string(body.Plugins) != row.want {
					t.Errorf("%s/%s: %s, want %s", row.os, row.arch, body.Plugins, row.want)
				}
			}
		})
	}
}
