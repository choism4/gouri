package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

func linkedBackend(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join(root, "src-tauri")
	writeTestFile(t, filepath.Join(src, "src", "lib.rs"), "")
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","productName":"Original","build":{"removeUnusedCommands":true}}`)
	writeTestFile(t, filepath.Join(src, "tauri.windows.conf.json"), `{"productName":"StalePlatform"}`)
	writeTestFile(t, filepath.Join(src, "build.rs"), `fn main() {
      tauri_build::try_build(tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(&["old","new"]))).unwrap();
    }`)
	writeTestFile(t, filepath.Join(src, "capabilities", "old", "grants.json"), `{"identifier":"old-grant","windows":["main"],"permissions":["allow-old"]}`)
	initMod := false
	report, err := migrate.Run(migrate.Options{SourcePath: root, NoCompat: true, InitMod: &initMod})
	if err != nil {
		t.Fatal(err)
	}
	return src, report.OutputDir
}

func TestLinkedProjectEmbed(t *testing.T) {
	src, dir := linkedBackend(t)
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.org/notes\n\ngo 1.25\n")
	// Run a plain executable with the same embed directives as the generated
	// app. Check what Go embedded, not just the overlay's replacement map.
	const main = `package main
import ("embed";"fmt";"io/fs")
//go:embed gouri*.conf.json all:capabilities
var assets embed.FS
func main(){
    r:=router{}
    RegisterMigratedCommands(r)
    for _,f:=range r{fmt.Println(f())}
    fs.WalkDir(assets,".",func(p string,d fs.DirEntry,err error)error{
        if d!=nil && !d.IsDir(){b,_:=assets.ReadFile(p);fmt.Println(p,string(b))}
        return err
    })
}
`
	const handlers = `package main
type router map[string]func()string
func(r router)Bind(name string,h func()string){ r[name]=h }
func RegisterMigratedCommands(target router){
    target.Bind("old",func()string{return "old-handler"})
    target.Bind("new",func()string{return "new-handler"})
}
`
	writeTestFile(t, filepath.Join(dir, "main.go"), main)
	writeTestFile(t, filepath.Join(dir, "backend_migrated.go"), handlers)
	original := filepath.Join(src, "tauri.conf.json")
	platform := filepath.Join(src, "tauri.windows.conf.json")
	removed := filepath.Join(src, "capabilities", "old", "grants.json")
	added := filepath.Join(src, "capabilities", "nested", "new.toml")
	for _, name := range []string{platform, removed} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, original, `{"identifier":"org.example.notes","productName":"Renamed","build":{"removeUnusedCommands":true},"bundle":{"windows":{"certificateThumbprint":"BUILD_ONLY"}}}`)
	writeTestFile(t, added, "identifier=\"new-grant\"\nwindows=[\"main\"]\npermissions=[\"allow-new\"]\n")
	// Exercise a platform file created after migration, on every host.
	writeTestFile(t, filepath.Join(src, "tauri.linux.conf.json"), `{"productName":"OnLinux"}`)
	bin := filepath.Join(t.TempDir(), "linked"+hostExeSuffix())
	build := func(first bool) string {
		t.Helper()
		p, err := loadBuildProject(dir, "linux", [][]byte{[]byte(`{"identifier":"org.example.override"}`)})
		if err != nil {
			t.Fatal(err)
		}
		defer p.close()
		if p.snapshot == "" || p.cfg.ProductName != "OnLinux" || p.cfg.Identifier != "org.example.override" {
			t.Fatalf("incorrect layers: %s %s %s", p.snapshot, p.cfg.ProductName, p.cfg.Identifier)
		}
		if first {
			// Simulate a save between validation and compilation. The next
			// build sees the removal, the one already underway must not.
			if err := os.Remove(added); err != nil {
				t.Fatal(err)
			}
		}
		if err := p.override(dir, p.patch, func() error {
			return runConfiguredGoBuild(dir, bin, first, io.Discard, p.cfg, p.snapshot, nil)
		}); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(bin).CombinedOutput()
		if err != nil {
			t.Fatalf("run: %v %s", err, out)
		}
		return string(out)
	}
	first := build(true)
	second := build(false)
	for _, out := range []string{first, second} {
		for _, want := range []string{"Renamed", "OnLinux", "org.example.override", "capabilities/.gitkeep"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %s from %s on %s", want, out, runtime.GOOS)
			}
		}
		for _, stale := range []string{"Original", "StalePlatform", "old-grant", "old-handler", "BUILD_ONLY", "gouri.windows.conf.json"} {
			if strings.Contains(out, stale) {
				t.Errorf("embedded %s from %s", stale, out)
			}
		}
	}
	for _, grant := range []string{"new-grant", "new-handler", "nested/new.toml"} {
		if !strings.Contains(first, grant) || strings.Contains(second, grant) {
			t.Errorf("%s did not follow the grant\nfirst: %s\nsecond: %s", grant, first, second)
		}
	}
	for file, want := range map[string]string{"main.go": main, "backend_migrated.go": handlers, core.ConfigFileName: "Original", "gouri.windows.conf.json": "StalePlatform", "capabilities/old/grants.json": "old-grant"} {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !bytes.Contains(b, []byte(want)) {
			t.Errorf("%s modified: %v", file, err)
		}
	}
	for _, name := range []string{"gouri.linux.conf.json", core.CLIOverrideConfigFileName, "capabilities/nested/new.toml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s left behind", name)
		}
	}
}

func TestLinkedProjectLocalChanges(t *testing.T) {
	src, dir := linkedBackend(t)
	local := filepath.Join(dir, core.ConfigFileName)
	data, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, local, strings.ReplaceAll(string(data), "Original", "Local"))
	writeTestFile(t, filepath.Join(src, "tauri.linux.conf.json"), `{"identifier":"org.example.linux"}`)
	p, err := loadBuildProject(dir, "linux", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if p.cfg.ProductName != "Local" || p.cfg.Identifier != "org.example.linux" {
		t.Fatalf("%s %s", p.cfg.ProductName, p.cfg.Identifier)
	}
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","productName":"FromTauri"}`)
	if _, err := loadBuildProject(dir, "linux", nil); err == nil || !strings.Contains(err.Error(), "changed both") {
		t.Fatalf("conflict: %v", err)
	}
	if err := os.Remove(filepath.Join(src, "tauri.conf.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := (&devProject{dir: dir}).buildForRun(filepath.Join(t.TempDir(), "absent"), io.Discard); err == nil || !strings.Contains(err.Error(), migrate.ProjectLinkName) {
		t.Fatalf("missing source must fail before go build: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, migrate.ProjectLinkName)); err != nil {
		t.Fatal(err)
	}
	detached, err := loadBuildProject(dir, "linux", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer detached.close()
	if detached.snapshot != "" || detached.cfg.ProductName != "Local" {
		t.Error("standalone copies not restored")
	}
}

func TestLinkedProjectWatch(t *testing.T) {
	src, dir := linkedBackend(t)
	watch, err := newDevWatcher(dir)
	if err != nil {
		t.Fatal(err)
	}
	check := func(file string, want bool) {
		t.Helper()
		if changed, err := watch.poll(); err != nil || changed != want {
			t.Fatalf("%s: changed=%t error=%v", file, changed, err)
		}
		if changed, err := watch.poll(); err != nil || changed {
			t.Fatalf("%s triggered another build: %v", file, err)
		}
	}
	for _, name := range []string{"tauri.conf.json", "tauri.linux.conf.json5", "Tauri.macos.toml", "capabilities/nested/new.toml", "permissions/service.json", "Cargo.toml", "Cargo.lock", "build.rs"} {
		file := filepath.Join(src, name)
		writeTestFile(t, file, "edited")
		check(file, true)
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		check(file, true)
	}
	writeTestFile(t, filepath.Join(src, "build.rs"), `fn main(){tauri_build::try_build(tauri_build::Attributes::new().capabilities_path_pattern("grants/**/*.json")).unwrap();}`)
	check("build.rs", true)
	writeTestFile(t, filepath.Join(src, "grants", "nested", "custom.json"), "{}")
	check("custom", true)
	for _, name := range []string{"target/build/info.json", "gen/schemas/windows-schema.json", "capabilities/ignored.json", "dist/index.html"} {
		writeTestFile(t, filepath.Join(src, name), "edited")
		check(name, false)
	}
}
