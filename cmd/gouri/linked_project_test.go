package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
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

func TestLinkedProjectRepeatMigration(t *testing.T) {
	src, dir := linkedBackend(t)
	initMod := false
	run := func() error {
		_, err := migrate.Run(migrate.Options{SourcePath: src, OutputDir: dir, NoCompat: true, InitMod: &initMod})
		return err
	}
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	config := filepath.Join(dir, core.ConfigFileName)
	original := read(config)
	link := filepath.Join(dir, migrate.ProjectLinkName)
	base := read(link)
	grant := filepath.Join(dir, "capabilities", "old", "grants.json")
	source := filepath.Join(src, "capabilities", "old", "grants.json")
	initial := read(grant)
	local := strings.Replace(initial, "allow-old", "allow-new", 1)
	writeTestFile(t, grant, local)
	writeTestFile(t, filepath.Join(src, "tauri.conf.json"), `{"identifier":"org.example.notes","productName":"New"}`)
	if err := run(); err == nil || !strings.Contains(err.Error(), "grants.json") {
		t.Fatalf("local permission: %v", err)
	}
	if read(config) != original || read(link) != base || read(grant) != local {
		t.Fatal("migration overwrote the existing files before checking permissions")
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "changed both") {
		t.Fatalf("permission conflict: %v", err)
	}
	if read(grant) != local {
		t.Fatal("local change lost after a conflicting revocation")
	}
	writeTestFile(t, grant, initial)
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(grant); !os.IsNotExist(err) || !strings.Contains(read(config), "New") {
		t.Fatal("did not propagate source-only updates")
	}
	changed := strings.Replace(read(config), "New", "Local", 1)
	writeTestFile(t, config, changed)
	if err := run(); err == nil || !strings.Contains(err.Error(), core.ConfigFileName) || read(config) != changed {
		t.Fatalf("local configuration lost: %v", err)
	}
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
			return runConfiguredGoBuild(dir, bin, first, io.Discard, p.cfg, p.buildInputs, nil)
		}); err != nil {
			t.Fatal(err)
		}
		if !guitest.Enabled() {
			return ""
		}
		out, err := exec.Command(bin).CombinedOutput()
		if err != nil {
			t.Fatalf("run: %v %s", err, out)
		}
		return string(out)
	}
	first := build(true)
	second := build(false)
	if !guitest.Enabled() {
		t.Log("built both fixtures, skipping execution of compiled binaries")
	} else {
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

// tauri-cli composes the raw -c arguments before applying them once over
// the platform. Dropping "build" and then setting an object leaves the
// platform's other build keys in place.
func TestLinkedProjectTauriOverrides(t *testing.T) {
	t.Setenv("GOURI_CONFIG", `{"build":null}`)
	src, dir := linkedBackend(t)
	file := filepath.Join(src, "tauri.linux.conf.json")
	writeTestFile(t, file, `{"build":{"devUrl":"http://localhost:8082","beforeBuildCommand":"old"},"productName":"Linux"}`)
	patches := t.TempDir()
	json5, toml := filepath.Join(patches, "settings.json5"), filepath.Join(patches, "extra.toml")
	writeTestFile(t, json5, `{build:{frontendDist:'web',beforeBuildCommand:null},app:{windows:[{title:'Config',width:710}]},}`)
	writeTestFile(t, toml, "version = '2.7.4'\n[build]\nbeforeDevCommand = 'test script'\n[bundle]\nicon = ['icons/new.png']\n")
	values, err := resolveConfigOverrides([]string{json5, toml})
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadBuildProject(dir, "linux", values)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	check := func(cfg core.Config) {
		t.Helper()
		b := cfg.Build
		if cfg.ProductName != "Linux" || cfg.Version != "2.7.4" || len(cfg.App.Windows) != 1 || cfg.App.Windows[0].Title != "Config" {
			t.Fatalf("settings lost: %s %s %+v", cfg.ProductName, cfg.Version, cfg.App.Windows)
		}
		if b.DevURL != "http://localhost:8082" || !b.RemoveUnusedCommands || !b.BeforeBuildCommand.IsEmpty() {
			t.Fatalf("incorrect merge: %q %t %+v", b.DevURL, b.RemoveUnusedCommands, b.BeforeBuildCommand)
		}
		if b.FrontendDist != "../src-tauri/web" || b.BeforeDevCommand == nil || b.BeforeDevCommand.Cwd != ".." || len(cfg.Bundle.Icon) != 1 || cfg.Bundle.Icon[0] != "../src-tauri/icons/new.png" {
			t.Fatalf("paths resolved outside original project: %s %+v %v", b.FrontendDist, b.BeforeDevCommand, cfg.Bundle.Icon)
		}
	}
	check(p.cfg)
	t.Setenv("TAURI_CONFIG", "parent")
	cmd, err := p.hookCommand(dir, p.cfg.Build.BeforeDevCommand, true)
	if err != nil {
		t.Fatal(err)
	}
	expected := "TAURI_CONFIG=" + p.tauriConfig
	if !strings.Contains(p.tauriConfig, `"frontendDist":"web"`) || !strings.Contains(p.tauriConfig, `"beforeBuildCommand":null`) || strings.Contains(p.tauriConfig, "../src-tauri") || !slices.Contains(cmd.Env, expected) || slices.Contains(cmd.Env, "TAURI_CONFIG=parent") || os.Getenv("TAURI_CONFIG") != "parent" {
		t.Errorf("wrong hook override: %q", p.tauriConfig)
	}
	if err := p.override(dir, p.patch, func() error {
		cfg, err := core.ParseConfigFS(os.DirFS(p.snapshot), "linux")
		if err == nil {
			check(cfg)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := loadBuildProject(dir, "linux", [][]byte{[]byte(`{"product-name":"Another"}`)}); err == nil || !strings.Contains(err.Error(), "productName") {
		t.Fatalf("alias collision in original config was lost: %v", err)
	}
	if _, err := loadBuildProject(dir, "linux", [][]byte{[]byte(`{} {}`)}); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}
