package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

func TestRemoveUnusedCommands(t *testing.T) {
	cfg, raw, warnings, err := migrate.TranslateConfigBytesWithJSON([]byte(`{"identifier":"org.example.notes","build":{"remove-unused-commands":true}}`), "Notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range warnings {
		if strings.Contains(w, "removeUnusedCommands") {
			t.Error(w)
		}
	}
	cfg, err = core.ParseConfig(raw)
	if err != nil || !cfg.Build.RemoveUnusedCommands {
		t.Fatal("lost build.removeUnusedCommands", err)
	}
	for _, v := range []string{`"true"`, `null`, `1`} {
		if _, _, err := migrate.TranslateConfigBytes([]byte(`{"build":{"removeUnusedCommands":`+v+`}}`), "Notes"); err == nil || !strings.Contains(err.Error(), "build.removeUnusedCommands") {
			t.Errorf("%s: %v", v, err)
		}
	}
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module example.org/notes\n\ngo 1.25\n")
	const source = `package main
import "fmt"
type router map[string]func()string
func(r router)Bind(name string,h func()string){ r[name]=h }
func RegisterMigratedCommands(target router) {
    target.Bind("keep",func()string{return "included-handler-1234"})
    target.Bind("unused",func()string{return "unused-handler-1234"})
    // Tauri function: "open_record"
    target.Bind("open-note",func()string{return "renamed-handler-1234"})
}
func main(){
    target:=router{}
    RegisterMigratedCommands(target)
    target.Bind("extra",func()string{return "manual-handler-1234"})
    for _,handler:=range target{fmt.Println(handler())}
}
`
	file := filepath.Join(root, "backend_migrated.go")
	writeTestFile(t, file, source)
	writeTestFile(t, filepath.Join(root, "capabilities", "base.toml"), `identifier="main"
windows=["main"]
permissions=["allow-keep","allow-open-record"]
`)
	cfg.App.Security.DeclaredCommands = []string{"keep", "unused", "open_record"}
	for _, c := range []struct{ trim, appACL bool }{{true, true}, {false, true}, {true, false}} {
		current := cfg
		current.Build.RemoveUnusedCommands = c.trim
		if !c.appACL {
			current.App.Security.DeclaredCommands = nil
		}
		bin := filepath.Join(t.TempDir(), "notes"+hostExeSuffix())
		if err := runConfiguredGoBuild(root, bin, true, io.Discard, current, buildInputs{}, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]bool{"included": true, "unused": !c.trim || !c.appACL, "renamed": true, "manual": true} {
			if bytes.Contains(data, []byte(name+"-handler-1234")) != want {
				t.Errorf("%+v: wrong selection for %s", c, name)
			}
		}
		if after, err := os.ReadFile(file); err != nil || string(after) != source {
			t.Fatal("modified source", err)
		}
	}
}

func TestProjectFeaturesAreBuildTags(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module example.org/notes\n\ngo 1.25\n")
	writeTestFile(t, filepath.Join(root, "main.go"), "package main\nfunc main(){println(feature)}\n")
	writeTestFile(t, filepath.Join(root, "feature.go"), "//go:build document_view\n\npackage main\nconst feature=\"features-enabled-marker\"\n")
	writeTestFile(t, filepath.Join(root, "other.go"), "//go:build !document_view\n\npackage main\nconst feature=\"features-disabled-marker\"\n")
	cfg, _, err := migrate.TranslateConfigBytes([]byte(`{"identifier":"org.example.notes","build":{"features":["document_view","tauri/tray-icon","custom-protocol"]}}`), "Notes")
	if err != nil {
		t.Fatal(err)
	}
	for _, release := range []bool{false, true} {
		bin := filepath.Join(t.TempDir(), "notes"+hostExeSuffix())
		if err := runConfiguredGoBuild(root, bin, release, io.Discard, cfg, buildInputs{}, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte("features-enabled-marker")) || bytes.Contains(data, []byte("features-disabled-marker")) {
			t.Fatalf("feature selection for release=%v", release)
		}
	}
}

func TestMacOSProxyBuildTags(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src-tauri")
	writeTestFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"org.example.editor","build":{"features":["document_view"]}}`)
	writeTestFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="editor"
version="1.0.0"
[dependencies]
tauri="2"
[features]
document_view=[]
[target.'cfg(all(target_os="macos",target_arch="aarch64"))'.dependencies]
tauri={version="2",features=["macos-proxy"]}
`)
	project, err := migrate.TranslateProjectConfig(migrate.ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{core.ConfigFileName: {Data: project.ConfigJSON}}
	for path, data := range project.PlatformOverlays {
		files[path] = &fstest.MapFile{Data: data}
	}
	cfg, err := core.ParseConfigFS(files, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	original := []string{"document_view"}
	want := []string{"document_view", "macos_proxy"}
	for _, tt := range []struct {
		os, arch string
		tags     []string
	}{
		{"darwin", "arm64", want}, {"darwin", "amd64", original}, {"linux", "arm64", original}, {"windows", "arm64", original},
	} {
		if got := projectBuildTags(cfg.Build, tt.os, tt.arch); !slices.Equal(got, tt.tags) {
			t.Errorf("%s/%s: %v, want %v", tt.os, tt.arch, got, tt.tags)
		}
	}
	if !slices.Equal(cfg.Build.Features, original) {
		t.Fatal("changed runner features", cfg.Build.Features)
	}
	cfg.Build.Features = slices.Clone(want)
	if got := projectBuildTags(cfg.Build, "darwin", "arm64"); !slices.Equal(got, want) {
		t.Fatal("tag repeated", got)
	}
}

func TestTrimCommandsUsesTargetJSON5(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "capabilities", "base.json"), `{"identifier":"base","windows":["main"],"permissions":["allow-name"]}`)
	writeTestFile(t, filepath.Join(dir, "capabilities", "extra.json5"), `{identifier:'extra',windows:['main'],permissions:['allow-info']}`)
	src := []byte(`package main
func RegisterMigratedCommands(target router) {
 target.Bind("name", func(){})
 target.Bind("info", func(){})
}`)
	var cfg core.Config
	cfg.App.Security.DeclaredCommands = []string{"name", "info"}
	cfg.Build.RemoveUnusedCommands = true
	cfg.Build.TauriFeatures = &core.TauriFeatures{}
	cfg.Build.TauriTargets = map[string]core.TauriTarget{"arm64": {Features: core.TauriFeatures{ConfigJSON5: true}}}
	for _, arch := range []string{"arm64", "amd64"} {
		t.Setenv("GOARCH", arch)
		policy, err := buildCapabilities(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		out, changed, err := trimAppCommands(src, policy)
		want := src
		if arch == "amd64" {
			want = bytes.Replace(src, []byte(`target.Bind("info", func(){})`), []byte(`if false { target.Bind("info", func(){}) }`), 1)
		}
		if err != nil || !bytes.Equal(out, want) || changed != (arch == "amd64") {
			t.Fatalf("%s: %s, %v", arch, out, err)
		}
	}
}

func TestBuildChecksSelectedCapabilities(t *testing.T) {
	dir := t.TempDir()
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	cfg.Build.TauriFeatures = &core.TauriFeatures{}
	cfg.Build.TauriCrateVersion = "2.12.7"
	writeTestFile(t, filepath.Join(dir, "capabilities", "main.json"), `{"identifier":"s","platforms":["windows"],"permissions":["core:app:allow-versiom"]}`)
	for _, target := range []string{"linux", "windows", "darwin"} {
		t.Setenv("GOOS", target)
		for _, trim := range []bool{false, true} {
			cfg.Build.RemoveUnusedCommands = trim
			_, clean, err := projectBuildOverlay(dir, cfg, "")
			if clean != nil {
				clean()
			}
			if target == "windows" {
				if err == nil || !strings.Contains(err.Error(), "allow-versiom") {
					t.Errorf("%s trim=%v: %v", target, trim, err)
				}
			} else if err != nil {
				t.Errorf("%s trim=%v: %v", target, trim, err)
			}
		}
	}
}
