package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
		if err := runConfiguredGoBuild(root, bin, true, io.Discard, current, nil); err != nil {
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
		if err := runConfiguredGoBuild(root, bin, release, io.Discard, cfg, nil); err != nil {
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
