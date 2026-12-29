package migrate

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

const tauri2Conf = `{"productName":"x","version":"1.0.0","identifier":"com.example.x","build":{"frontendDist":"../dist"},"app":{"windows":[{"title":"x"}],"security":{"csp":null%s}}}`

func conf2(security string) string { return strings.Replace(tauri2Conf, "%s", security, 1) }

// migrated migrates a small project and returns the policy its main.go loads.
func migrated(t *testing.T, files map[string]string) (pol *ipc.IPCPolicy, cfg core.Config, warnings string, outDir string) {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		"package.json":          `{"name":"x"}`,
		"dist/index.html":       "<!doctype html>",
		"src-tauri/Cargo.toml":  "[package]\nname = \"x\"\nversion = \"0.1.0\"\n[dependencies]\ntauri = \"2\"\n",
		"src-tauri/src/main.rs": "#[tauri::command]\nfn ping() -> String { String::new() }\n#[tauri::command]\nfn pong_all() -> String { String::new() }\nfn main() {}\n",
	}
	for name, body := range files {
		base[name] = body
	}
	for name, body := range base {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return remigrate(t, root)
}

func remigrate(t *testing.T, root string) (*ipc.IPCPolicy, core.Config, string, string) {
	t.Helper()
	out := filepath.Join(root, "out")
	no := false
	rep, err := Run(Options{SourcePath: root, OutputDir: out, NoCompat: true, InitMod: &no})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.LoadConfig(filepath.Join(out, "gouri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	pol, err := ipc.LoadCapabilities(os.DirFS(out), "capabilities", cfg.App.Security)
	if err != nil {
		t.Fatalf("the migrated program does not start: %v", err)
	}
	return pol, cfg, strings.Join(rep.Warnings, "\n"), out
}

func allows(pol *ipc.IPCPolicy, cmd string) bool {
	return pol.AuthorizeNative("main", "gouri://localhost", "", cmd) == nil
}

const capRemove = `{"identifier":"%s","windows":["main"],"permissions":["fs:allow-remove"]}`

func capNamed(id string) string { return strings.Replace(capRemove, "%s", id, 1) }

func TestMigrateReadsSubfolders(t *testing.T) {
	files := map[string]string{
		"src-tauri/tauri.conf.json":                conf2(""),
		"src-tauri/capabilities/nested/deep.json":  capNamed("deep"),
		"src-tauri/capabilities/schemas/gone.json": `not a capability`,
		"src-tauri/capabilities/notes.yaml":        "x",
	}
	pol, _, warnings, _ := migrated(t, files)
	if !allows(pol, "plugin:fs|remove") {
		t.Error("the file in the subfolder is not used")
	}
	if !strings.Contains(warnings, "notes.yaml") {
		t.Errorf("a file without effect is not reported: %s", warnings)
	}
}

func TestMigrateFollowsLinkedFolders(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	caps := filepath.Join(root, "src-tauri", "capabilities")
	for _, d := range []string{shared, caps} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(shared, "a.json"), []byte(capNamed("a")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(caps, "linked")); err != nil {
		t.Skipf("links are not available: %v", err)
	}
	names, _, err := capabilityFileNames(caps)
	if err != nil || !reflect.DeepEqual(names, []string{"linked/a.json"}) {
		t.Errorf("names = %v, %v", names, err)
	}
	if err := os.Symlink(caps, filepath.Join(caps, "loop")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := capabilityFileNames(caps); err == nil {
		t.Error("a folder that contains itself is accepted")
	}
}

func TestMigrateJSON5NeedsTheCargoFeature(t *testing.T) {
	files := map[string]string{
		"src-tauri/tauri.conf.json":          conf2(""),
		"src-tauri/capabilities/fs.json5":    `{identifier: 'a', windows: ['main'], permissions: ['fs:allow-remove']}`,
		"src-tauri/capabilities/main.json":   `{"identifier":"m","windows":["main"],"permissions":[]}`,
		"src-tauri/capabilities/sub/fs.toml": "identifier = \"b\"\nwindows = [\"main\"]\npermissions = [\"fs:allow-mkdir\"]\n",
	}
	pol, _, warnings, _ := migrated(t, files)
	if allows(pol, "plugin:fs|remove") || !strings.Contains(warnings, "fs.json5") {
		t.Errorf("without the feature Tauri ignores the file: %s", warnings)
	}
	if !allows(pol, "plugin:fs|mkdir") {
		t.Error("the toml file is not used")
	}
	files["src-tauri/Cargo.toml"] = "[package]\nname = \"x\"\n[dependencies]\ntauri = { version = \"2\", features = [\"config-json5\"] }\n"
	if pol, _, _, _ := migrated(t, files); !allows(pol, "plugin:fs|remove") {
		t.Error("with the feature the file is not used")
	}
}

func TestMigrateKeepsTheCapabilityList(t *testing.T) {
	two := map[string]string{
		"src-tauri/capabilities/main.json":  capNamed("main"),
		"src-tauri/capabilities/debug.json": `{"identifier":"debug","windows":["main"],"permissions":["fs:allow-mkdir"]}`,
	}
	with := func(security string) map[string]string {
		files := map[string]string{"src-tauri/tauri.conf.json": conf2(security)}
		for k, v := range two {
			files[k] = v
		}
		return files
	}
	pol, _, _, _ := migrated(t, with(`,"capabilities":["main"]`))
	if !allows(pol, "plugin:fs|remove") || allows(pol, "plugin:fs|mkdir") {
		t.Error("the list does not select")
	}
	// Written out in the configuration, with no folder at all.
	pol, _, warnings, _ := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json": conf2(`,"capabilities":[` + capNamed("inline") + `]`),
	})
	if !allows(pol, "plugin:fs|remove") || allows(pol, "plugin:fs|mkdir") {
		t.Error("the capability in the configuration does not count")
	}
	if strings.Contains(warnings, "capabilit") {
		t.Errorf("unexpected warning: %s", warnings)
	}
	// Another list on one platform reaches the overlay.
	other := "windows"
	if runtime.GOOS == other {
		other = "linux"
	}
	files := with("")
	files["src-tauri/tauri."+other+".conf.json"] = `{"app":{"security":{"capabilities":["missing"]}}}`
	_, _, warnings, out := migrated(t, files)
	overlay, err := os.ReadFile(filepath.Join(out, "gouri."+other+".conf.json"))
	if err != nil || !strings.Contains(string(overlay), `"missing"`) {
		t.Errorf("overlay = %s, %v", overlay, err)
	}
	if !strings.Contains(warnings, "gouri."+other+".conf.json") || !strings.Contains(warnings, `"missing"`) {
		t.Errorf("the unknown name is not reported: %s", warnings)
	}
}

func TestMigrateWithoutCapabilities(t *testing.T) {
	pol, _, warnings, _ := migrated(t, map[string]string{"src-tauri/tauri.conf.json": conf2("")})
	if pol != nil || allows(pol, "plugin:fs|remove") || allows(pol, "plugin:window|close") || !allows(pol, "ping") {
		t.Errorf("policy = %+v", pol)
	}
	if !strings.Contains(warnings, "src-tauri/capabilities/default.json") {
		t.Errorf("the warning does not name the file: %s", warnings)
	}
}

func TestMigrateTauri1(t *testing.T) {
	const v1 = `{"package":{"productName":"x","version":"1.0.0"},"build":{"distDir":"../dist"},"tauri":{"bundle":{"identifier":"com.example.x"},"allowlist":{"fs":{"readFile":true,"scope":["$HOME"]},"dialog":{"open":true,"save":false}},"windows":[{"title":"x"}]}}`
	pol, _, warnings, out := migrated(t, map[string]string{"src-tauri/tauri.conf.json": v1})
	if !allows(pol, "plugin:window|title") || allows(pol, "plugin:fs|read_text_file") || !allows(pol, "ping") {
		t.Errorf("policy = %+v", pol)
	}
	if !strings.Contains(warnings, "dialog.open, fs.readFile") || strings.Contains(warnings, "dialog.save") {
		t.Errorf("the warning does not list the allowlist: %s", warnings)
	}
	// The developer's file stays when migrate runs again.
	file := filepath.Join(out, "capabilities", "default.json")
	if err := os.WriteFile(file, []byte(capNamed("default")), 0o644); err != nil {
		t.Fatal(err)
	}
	if pol, _, _, _ := remigrate(t, filepath.Dir(out)); !allows(pol, "plugin:fs|remove") {
		t.Error("the changed file was overwritten")
	}
}

func TestMigrateDeclaredCommands(t *testing.T) {
	build := func(manifest string) string {
		return "// AppManifest::new().commands(&[\"commented\"])\nfn main() {\n  tauri_build::try_build(tauri_build::Attributes::new()" + manifest + ").unwrap();\n}\n"
	}
	granted := `{"identifier":"m","windows":["main"],"permissions":["allow-pong-all"]}`
	for name, tc := range map[string]struct {
		files map[string]string
		want  []string
		warn  string
	}{
		"nothing declared": {map[string]string{"src-tauri/build.rs": build("")}, nil, ""},
		"written out": {map[string]string{
			"src-tauri/build.rs": build(".app_manifest(\n tauri_build::AppManifest::new().commands(&[\n \"ping\", \"pong_all\",\n ]))"),
		}, []string{"ping", "pong_all"}, ""},
		"renamed": {map[string]string{
			"src-tauri/build.rs": "use tauri_build::AppManifest as M;\n" + build(".app_manifest(M::new().commands(&[\"ping\", \"pong_all\"]))"),
		}, []string{"ping", "pong_all"}, ""},
		"constant": {map[string]string{"src-tauri/build.rs": build(".app_manifest(tauri_build::AppManifest::new().commands(COMMANDS))")},
			[]string{"ping", "pong_all"}, "declaredCommands"},
		"constant, generated files": {map[string]string{
			"src-tauri/build.rs": build(".app_manifest(tauri_build::AppManifest::new().commands(COMMANDS))"),
			"src-tauri/permissions/autogenerated/pong_all.toml": "x", "src-tauri/permissions/autogenerated/extra.toml": "x",
		}, []string{"extra", "pong_all"}, ""},
	} {
		tc.files["src-tauri/tauri.conf.json"] = conf2("")
		tc.files["src-tauri/capabilities/m.json"] = `{"identifier":"m","windows":["main"],"permissions":[]}`
		if tc.want != nil {
			tc.files["src-tauri/capabilities/m.json"] = granted
		}
		pol, cfg, warnings, _ := migrated(t, tc.files)
		if !reflect.DeepEqual(cfg.App.Security.DeclaredCommands, tc.want) {
			t.Errorf("%s: declared %v, want %v", name, cfg.App.Security.DeclaredCommands, tc.want)
		}
		if (tc.warn == "") != !strings.Contains(warnings, "declare") || !strings.Contains(warnings, tc.warn) {
			t.Errorf("%s: warnings: %s", name, warnings)
		}
		if got := allows(pol, "ping"); got != (tc.want == nil) {
			t.Errorf("%s: ping allowed = %v", name, got)
		}
		if !allows(pol, "pong_all") {
			t.Errorf("%s: pong_all refused", name)
		}
	}
}

func TestMigrateDeclaredCommandsWithoutAPermission(t *testing.T) {
	pol, _, _, _ := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":     conf2(""),
		"src-tauri/capabilities/m.json": `{"identifier":"m","windows":["main"],"permissions":["core:default"]}`,
		"src-tauri/build.rs":            "fn main() {\n  tauri_build::try_build(tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(&[\"ping\"]))).unwrap();\n}\n",
	})
	if allows(pol, "ping") {
		t.Error("a declared command runs although no capability allows it")
	}
}

func TestCapabilityFileExtensions(t *testing.T) {
	// Rust checks the final extension exactly. A dotfile may have an
	// extension of its own, but its initial dot does not count.
	policy, _, _, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":                 conf2(""),
		"src-tauri/capabilities/.desktop.json":      `{"identifier":"desktop","windows":["main"],"permissions":["core:app:allow-name"]}`,
		"src-tauri/capabilities/.json":              capNamed("bare"),
		"src-tauri/capabilities/nested/active.JSON": capNamed("upper"),
		"src-tauri/capabilities/nested/extra.ToML": `identifier="more"
windows=["main"]
permissions=["fs:allow-remove"]`,
	})
	if !allows(policy, "plugin:app|name") || allows(policy, "plugin:fs|remove") {
		t.Fatal("capability extension mismatch")
	}
	for _, name := range []string{".json", "nested/active.JSON", "nested/extra.ToML"} {
		if _, err := os.Stat(filepath.Join(out, "capabilities", name)); !os.IsNotExist(err) {
			t.Errorf("copied %s: %v", name, err)
		}
	}
}

func TestJSON5CapabilitySelectionPerTarget(t *testing.T) {
	const config = `{"identifier":"org.example.features"}`
	const optional = `{identifier:"optional",windows:["main"],permissions:["core:app:allow-version"],}`
	_, _, _, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":         config,
		"src-tauri/tauri.windows.conf.json": `{"build":{"features":["extra"]}}`,
		"src-tauri/Cargo.toml": `[package]
name="app"
version="1.0.0"
edition="2021"
[features]
extra=["shell/config-json5"]
[dependencies]
shell={package="tauri",version="2"}
tauri-utils={version="2",features=["config-json5"]}
[build-dependencies]
tauri-build="2"
[target.'cfg(all(target_os = "linux", target_arch="aarch64"))'.build-dependencies]
utils={package="tauri-utils",version="2",features=["config-json5"]}
[target.'cfg(target_os="macos")'.build-dependencies]
tauri-build={version="2",features=["config-json5"]}`,
		"src-tauri/capabilities/base.json":           `{"identifier":"base","windows":["main"],"permissions":["core:app:allow-name"]}`,
		"src-tauri/capabilities/more/features.json5": optional,
	})
	if b, err := os.ReadFile(filepath.Join(out, "capabilities/more/features.json5")); err != nil || string(b) != optional {
		t.Fatal("must preserve the file for the targets where it applies", err)
	}
	for _, tc := range []struct {
		os, arch string
		version  bool
	}{
		{"windows", "amd64", true}, {"darwin", "arm64", true},
		{"linux", "arm64", true}, {"linux", "amd64", false}, {"android", "arm64", false},
	} {
		cfg, err := core.LoadConfigForTarget(filepath.Join(out, core.ConfigFileName), tc.os)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := ipc.LoadProjectCapabilitiesForArch(os.DirFS(out), "capabilities", cfg, tc.arch)
		if err != nil {
			t.Fatal(err)
		}
		if !allows(policy, "plugin:app|name") || allows(policy, "plugin:app|version") != tc.version {
			t.Errorf("%s/%s: want JSON5 enabled = %v", tc.os, tc.arch, tc.version)
		}
	}
}

func TestJSON5CapabilityForwardedOnlyByOverlay(t *testing.T) {
	_, _, _, out := migrated(t, map[string]string{
		"src-tauri/tauri.conf.json":       conf2(""),
		"src-tauri/tauri.linux.conf.json": `{"build":{"features":["more"]}}`,
		"src-tauri/Cargo.toml": `[package]
name="app"
version="1.0.0"
[dependencies]
tauri="2"
[features]
more=["tauri/config-json5"]`,
		"src-tauri/capabilities/base.json":      `{"identifier":"base","windows":["main"],"permissions":["core:app:allow-name"]}`,
		"src-tauri/capabilities/features.json5": `{identifier:"info",windows:["main"],permissions:["core:app:allow-version"]}`,
	})
	for _, target := range []string{"linux", "windows"} {
		cfg, err := core.LoadConfigForTarget(filepath.Join(out, core.ConfigFileName), target)
		if err != nil {
			t.Fatal(err)
		}
		policy, err := ipc.LoadProjectCapabilities(os.DirFS(out), "capabilities", cfg)
		if err != nil || allows(policy, "plugin:app|version") != (target == "linux") {
			t.Fatalf("%s: overlay did not select capabilities, %v", target, err)
		}
	}
}
