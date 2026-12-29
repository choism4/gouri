package migrate

import (
	"bytes"
	"encoding/json"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestTranslateConfigImportsReleaseBundleDeepLinkAndUpdater(t *testing.T) {
	tauriConf := []byte(`{
		"productName": "AcmeDesktop",
		"version": "2.4.0",
		"identifier": "com.example.acmedesktop",
		"app": {"windows": [{"title": "AcmeDesktop"}]},
		"build": {
			"devUrl": "http://localhost:5173",
			"frontendDist": "../dist"
		},
		"bundle": {
			"icon": ["icons/icon.icns", "icons/128x128.png"],
			"resources": {
				"assets/models/*": "models/",
				"assets/license.txt": "license.txt"
			},
			"macOS": {
				"frameworks": [
					"frameworks/libnative_core.dylib",
					"frameworks/Helper.framework"
				],
				"signingIdentity": "Developer ID Application: Example Corp (TEAM12345)",
				"entitlements": "Entitlements.plist",
				"minimumSystemVersion": "13.0"
			}
		},
		"plugins": {
			"deep-link": {
				"desktop": {
					"schemes": ["acmedesktop", "acme-dev"]
				}
			},
			"updater": {
				"pubkey": "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk=",
				"requireSignedVersion": true,
				"windows": {"installMode": "quiet", "installerArgs": ["/D=C:\\App"]},
				"endpoints": [
					"https://releases.example.com/{{target}}/{{arch}}/{{current_version}}"
				]
			}
		}
	}`)

	cfg, confBytes, warnings, err := TranslateConfigBytesWithJSON(tauriConf, "fallback")
	if err != nil {
		t.Fatalf("TranslateConfigBytesWithJSON() failed: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("expected 0 warnings, got %v", warnings)
	}

	// Re-parse emitted gouri.conf.json through core.ParseConfig to verify lossless round-trip.
	parsed, err := core.ParseConfig(confBytes)
	if err != nil {
		t.Fatalf("core.ParseConfig(emitted gouri.conf.json) failed: %v\njson:\n%s", err, string(confBytes))
	}

	// 1. bundle.resources
	if len(parsed.Bundle.Resources) != 2 {
		t.Fatalf("len(Bundle.Resources) = %d, want 2 (%+v)", len(parsed.Bundle.Resources), parsed.Bundle.Resources)
	}
	if parsed.Bundle.Resources[0].Source != "assets/license.txt" || parsed.Bundle.Resources[0].Dest != "license.txt" {
		t.Fatalf("unexpected Resources[0]: %+v", parsed.Bundle.Resources[0])
	}

	// 2. bundle.macOS (frameworks, signingIdentity, entitlements, hardenedRuntime default true, infoPlist)
	if parsed.Bundle.MacOS == nil {
		t.Fatal("expected Bundle.MacOS to be populated")
	}
	wantFrameworks := []string{"frameworks/libnative_core.dylib", "frameworks/Helper.framework"}
	if !reflect.DeepEqual(parsed.Bundle.MacOS.Frameworks, wantFrameworks) {
		t.Fatalf("Bundle.MacOS.Frameworks = %v, want %v", parsed.Bundle.MacOS.Frameworks, wantFrameworks)
	}
	if parsed.Bundle.MacOS.SigningIdentity != "Developer ID Application: Example Corp (TEAM12345)" {
		t.Fatalf("SigningIdentity = %q", parsed.Bundle.MacOS.SigningIdentity)
	}
	if parsed.Bundle.MacOS.Entitlements != "Entitlements.plist" {
		t.Fatalf("Entitlements = %q, want Entitlements.plist", parsed.Bundle.MacOS.Entitlements)
	}
	if !parsed.Bundle.MacOS.HardenedRuntime {
		t.Fatal("expected HardenedRuntime to default to true when Developer ID signingIdentity is set")
	}

	// 3. Keep the original plugin settings for all bundlers. The macOS
	// builder reads each group before applying the user's Info.plist.
	if parsed.Bundle.MacOS.MinimumSystemVersion == nil || *parsed.Bundle.MacOS.MinimumSystemVersion != "13.0" {
		t.Fatalf("minimumSystemVersion = %#v, want 13.0", parsed.Bundle.MacOS.MinimumSystemVersion)
	}
	var links struct {
		Desktop struct{ Schemes []string }
	}
	if err := json.Unmarshal(parsed.PluginConfig("deep-link"), &links); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(links.Desktop.Schemes, []string{"acmedesktop", "acme-dev"}) {
		t.Fatalf("unexpected desktop protocols: %+v", links)
	}

	// 4. plugins.updater
	if parsed.Plugins == nil || parsed.Plugins.Updater == nil {
		t.Fatal("expected Plugins.Updater to be populated")
	}
	if parsed.Plugins.Updater.PubKey != "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk=" {
		t.Fatalf("Updater.PubKey = %q", parsed.Plugins.Updater.PubKey)
	}
	wantEndpoints := []string{"https://releases.example.com/{{target}}/{{arch}}/{{current_version}}"}
	if w := parsed.Plugins.Updater.Windows; w == nil || w.InstallMode != "quiet" || len(w.InstallerArgs) != 1 || w.InstallerArgs[0] != `/D=C:\App` {
		t.Fatalf("Updater.Windows = %+v", parsed.Plugins.Updater.Windows)
	}
	if !parsed.Plugins.Updater.RequireSignedVersion || parsed.Plugins.Updater.AllowDowngrades {
		t.Fatalf("Updater RequireSignedVersion/AllowDowngrades = %v/%v, want true/false", parsed.Plugins.Updater.RequireSignedVersion, parsed.Plugins.Updater.AllowDowngrades)
	}
	if !reflect.DeepEqual(parsed.Plugins.Updater.Endpoints, wantEndpoints) {
		t.Fatalf("Updater.Endpoints = %v, want %v", parsed.Plugins.Updater.Endpoints, wantEndpoints)
	}

	// 5. Generated main.go wires pkg/plugin/updater automatically and is valid gofmt Go.
	mainSrc, err := GenerateMainGoWithConfig(cfg, nil)
	if err != nil {
		t.Fatalf("GenerateMainGoWithConfig() failed: %v", err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "main.go", mainSrc, parser.AllErrors); err != nil {
		t.Fatalf("generated main.go is not valid Go: %v\n%s", err, string(mainSrc))
	}
	reformatted, err := format.Source(mainSrc)
	if err != nil || !bytes.Equal(mainSrc, reformatted) {
		t.Fatalf("generated main.go is not gofmt-formatted (err=%v)", err)
	}
	srcStr := string(mainSrc)
	for _, want := range []string{
		`"github.com/choism4/gouri/pkg/plugin/updater"`,
		`PublicKey:            cfg.Plugins.Updater.PubKey`,
		`Endpoints:            cfg.Plugins.Updater.Endpoints`,
		`RequireSignedVersion: cfg.Plugins.Updater.RequireSignedVersion`,
		`AllowDowngrades:      cfg.Plugins.Updater.AllowDowngrades`,
		`updater.WithWindowsConfig(updater.WindowsConfig{`,
		`updater.CurrentAppBundlePath()`,
		`updater.NewBundleInstaller(bundlePath, false)`,
		`updaterPlugin.RegisterOnRouter(router)`,
	} {
		if !strings.Contains(srcStr, want) {
			t.Fatalf("generated main.go missing %q\n%s", want, srcStr)
		}
	}
}

func TestTranslateConfigDetectsSrcTauriInfoPlistAndArrayResources(t *testing.T) {
	projectRoot := t.TempDir()
	srcTauriDir := filepath.Join(projectRoot, "src-tauri")
	if err := os.MkdirAll(filepath.Join(srcTauriDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}

	tauriConf := `{
		"productName": "PlistDetectApp",
		"version": "1.0.0",
		"identifier": "com.example.plistdetect",
		"bundle": {
			"resources": ["assets/schema.json", "templates/*"]
		}
	}`
	if err := os.WriteFile(filepath.Join(srcTauriDir, "tauri.conf.json"), []byte(tauriConf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcTauriDir, "Info.plist"), []byte("<plist version=\"1.0\"><dict/></plist>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcTauriDir, "src", "main.rs"), []byte("fn main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(projectRoot, "gouri-backend")
	rep, err := Run(Options{
		SourcePath: projectRoot,
		OutputDir:  outDir,
		NoCompat:   true,
	})
	if err != nil {
		t.Fatalf("migrate.Run() failed: %v", err)
	}

	// Paths are rebased from src-tauri/ onto the gouri-backend/ output dir.
	if rep.Config.Bundle.MacOS == nil || rep.Config.Bundle.MacOS.InfoPlist == nil || rep.Config.Bundle.MacOS.InfoPlist.Path != "../src-tauri/Info.plist" {
		t.Fatalf("expected auto-detected Info.plist path, got %+v", rep.Config.Bundle.MacOS)
	}
	// Array resources keep Tauri's Resources/ layout (source-relative destination).
	wantResources := core.BundleResources{
		{Source: "../src-tauri/assets/schema.json", Dest: "assets/schema.json"},
		{Source: "../src-tauri/templates/*", Dest: "templates/"},
	}
	if !reflect.DeepEqual(rep.Config.Bundle.Resources, wantResources) {
		t.Fatalf("resources = %+v, want %+v", rep.Config.Bundle.Resources, wantResources)
	}

	// Emitted gouri.conf.json on disk must parse identically.
	onDisk, err := core.LoadConfig(filepath.Join(outDir, "gouri.conf.json"))
	if err != nil {
		t.Fatalf("core.LoadConfig(gouri.conf.json) failed: %v", err)
	}
	if onDisk.Bundle.MacOS == nil || onDisk.Bundle.MacOS.InfoPlist == nil || onDisk.Bundle.MacOS.InfoPlist.Path != "../src-tauri/Info.plist" {
		t.Fatalf("on-disk InfoPlist mismatch: %+v", onDisk.Bundle.MacOS)
	}
}

// Every updater key migrate translates must not also be reported as untranslated,
// for the Tauri v2 plugins.updater block and the v1 tauri.updater block alike, while
// a key it does not translate is still reported.
func TestTranslateConfigUpdaterKeysAreNotReportedAsUntranslated(t *testing.T) {
	const updater = `{"pubkey":"a2V5","endpoints":["https://example.com/u"],"requireSignedVersion":true,"allowDowngrades":true,` +
		`"dangerousInsecureTransportProtocol":true,"dangerousAcceptInvalidCerts":true,"dangerousAcceptInvalidHostnames":true,` +
		`"windows":{"installMode":"quiet","installerArgs":["/D=C:\\App"],"unknownWindowsKey":true}}`
	for name, conf := range map[string]struct{ json, prefix string }{
		"v2": {`{"identifier":"com.example.app","plugins":{"updater":` + updater + `}}`, "plugins.updater."},
		"v1": {`{"tauri":{"bundle":{"identifier":"com.example.app"},"updater":` + updater + `}}`, "tauri.updater."},
	} {
		t.Run(name, func(t *testing.T) {
			_, confBytes, warnings, err := TranslateConfigBytesWithJSON([]byte(conf.json), "fallback")
			if err != nil {
				t.Fatalf("TranslateConfigBytesWithJSON() failed: %v", err)
			}
			var updaterWarnings []string
			for _, w := range warnings {
				if strings.Contains(w, conf.prefix) {
					updaterWarnings = append(updaterWarnings, w)
				}
			}
			want := conf.prefix + "windows.unknownWindowsKey is not supported"
			if len(updaterWarnings) != 1 || !strings.Contains(updaterWarnings[0], want) {
				t.Fatalf("updater warnings = %q, want only one containing %q", updaterWarnings, want)
			}
			parsed, err := core.ParseConfig(confBytes)
			if err != nil {
				t.Fatalf("core.ParseConfig() failed: %v", err)
			}
			u := parsed.Plugins.Updater
			if u == nil || !u.RequireSignedVersion || !u.AllowDowngrades || u.Windows == nil ||
				u.Windows.InstallMode != "quiet" || len(u.Windows.InstallerArgs) != 1 ||
				!u.DangerousInsecureTransportProtocol || !u.DangerousAcceptInvalidCerts || !u.DangerousAcceptInvalidHostnames {
				t.Fatalf("updater = %+v, want every key translated", u)
			}
		})
	}
}

func TestGeneratedContextUpdater(t *testing.T) {
	for _, source := range []string{
		`{"active":false,"endpoints":[]}`,
		`{"endpoints":["https://example.org/app"],"extension":{"enabled":false},"pubkey":"test"}`,
		`{"endpoints":["https://example.org/app"],"pubkey":"test"}`,
	} {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "tauri.conf.json"), `{"identifier":"org.example.viewer","plugins":{"books":{"id":4},"updater":`+source+`}}`)
		cfg, _, err := TranslateConfig(root)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		before := tauriutils.MarshalConfigJSON(app.Config)
		compiled, err := tauriutils.MarshalContextConfig(app.Config, "2.10.4", app.TauriConfigSource, false)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Plugins map[string]json.RawMessage `json:"plugins"`
		}
		if err := json.Unmarshal(compiled, &got); err != nil {
			t.Fatal(err)
		}
		if string(got.Plugins["updater"]) != source || string(got.Plugins["books"]) != `{"id":4}` {
			t.Errorf("%s: %s", source, compiled)
		}
		if tauriutils.MarshalConfigJSON(app.Config) != before || strings.Contains(before, "extension") {
			t.Errorf("project options changed: %s", before)
		}
		if strings.Contains(source, `"pubkey"`) && !strings.Contains(source, "extension") && bytes.Contains(app.TauriConfigSource, []byte(`"updater"`)) {
			t.Errorf("duplicated unchanged updater settings: %s", app.TauriConfigSource)
		}
	}
}

func TestMigratedUpdaterLeavesRelaunchToProcessPlugin(t *testing.T) {
	cfg := core.Config{Plugins: &core.PluginsConfig{Updater: &core.UpdaterPluginConfig{PubKey: "test"}}}
	src, err := GenerateMainGoWithConfig(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "updater.NewBundleInstaller(bundlePath, true)") {
		t.Fatal("installation schedules a second, unconditional relaunch")
	}
}

func TestHardenedRuntimePlatformOverride(t *testing.T) {
	dir := t.TempDir()
	for file, data := range map[string]string{
		"tauri.conf.json":       `{"identifier":"org.example.test","bundle":{"macOS":{"bundleName":"Demo"}}}`,
		"tauri.macos.conf.json": `{"bundle":{"macOS":{"hardenedRuntime":false}}}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := TranslateProjectConfig(ProjectConfigOptions{SrcTauriDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"gouri.conf.json": {Data: result.ConfigJSON}, "gouri.macos.conf.json": {Data: result.PlatformOverlays["gouri.macos.conf.json"]}}
	for _, system := range []string{"linux", "darwin"} {
		cfg, err := core.ParseConfigFS(files, system)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: system})
		if err != nil {
			t.Fatal(err)
		}
		want := system != "darwin"
		if m := cfg.Bundle.MacOS; m == nil || m.HardenedRuntime != want || app.Config.Bundle.MacOS.HardenedRuntime != want {
			t.Errorf("%s: expected hardenedRuntime=%t after applying platform configuration", system, want)
		}
	}
}
