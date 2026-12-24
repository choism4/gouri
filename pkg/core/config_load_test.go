package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

const minimalConfig = `{"productName":"App","identifier":"com.example.app"%s}`

func cfgJSON(extra string) []byte {
	if extra != "" {
		extra = "," + extra
	}
	return []byte(strings.Replace(minimalConfig, "%s", extra, 1))
}

func TestParseConfigAcceptsWithGlobalTauri(t *testing.T) {
	cfg, err := ParseConfig(cfgJSON(`"app":{"withGlobalTauri":true}`))
	if err != nil {
		t.Fatalf("app.withGlobalTauri must be accepted: %v", err)
	}
	if !cfg.App.WithGlobalTauri {
		t.Fatal("app.withGlobalTauri did not decode")
	}
}

func TestParseConfigUseTauriOriginAndHTTPSScheme(t *testing.T) {
	// Defaults remain false and omitted in JSON.
	defCfg, err := ParseConfig(cfgJSON(``))
	if err != nil {
		t.Fatalf("default config failed: %v", err)
	}
	if defCfg.App.UseTauriOrigin {
		t.Fatal("app.useTauriOrigin must default to false")
	}
	if defCfg.App.Windows[0].UseHTTPSScheme {
		t.Fatal("window.useHttpsScheme must default to false")
	}
	if err := defCfg.ValidateLegacyOriginConfig(); err != nil {
		t.Fatalf("default config must pass legacy origin validation: %v", err)
	}
	defJSON, err := json.Marshal(defCfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(defJSON), "useTauriOrigin") || strings.Contains(string(defJSON), "useHttpsScheme") {
		t.Fatalf("false origin flags should be omitted from JSON: %s", defJSON)
	}

	// Explicit true values decode and round-trip.
	cfg, err := ParseConfig(cfgJSON(`"app":{"useTauriOrigin":true,"windows":[{"label":"main","useHttpsScheme":true}]}`))
	if err != nil {
		t.Fatalf("expected useTauriOrigin and useHttpsScheme to be accepted: %v", err)
	}
	if !cfg.App.UseTauriOrigin {
		t.Fatal("app.useTauriOrigin did not decode")
	}
	if !cfg.App.Windows[0].UseHTTPSScheme {
		t.Fatal("window.useHttpsScheme did not decode")
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err := ParseConfig(encoded)
	if err != nil {
		t.Fatalf("round-tripped config failed: %v", err)
	}
	if !reparsed.App.UseTauriOrigin || !reparsed.App.Windows[0].UseHTTPSScheme {
		t.Fatalf("round-trip lost origin flags: app=%v win=%v", reparsed.App.UseTauriOrigin, reparsed.App.Windows[0].UseHTTPSScheme)
	}

	// Legacy validation rejects both independently.
	if err := cfg.ValidateLegacyOriginConfig(); err == nil || !strings.Contains(err.Error(), "useTauriOrigin") {
		t.Fatalf("expected clear useTauriOrigin legacy error, got %v", err)
	}
	winOnly := defCfg
	winOnly.App.Windows = []WindowOptions{{Label: "prefs", UseHTTPSScheme: true}}
	if err := winOnly.ValidateLegacyOriginConfig(); err == nil || !strings.Contains(err.Error(), "useHttpsScheme") || !strings.Contains(err.Error(), "prefs") {
		t.Fatalf("expected clear useHttpsScheme legacy error naming window, got %v", err)
	}
}

func TestParseConfigRejectsUnknownKeysWithPath(t *testing.T) {
	_, err := ParseConfig(cfgJSON(`"app":{"windows":[{"title":"x","tabbingIdentifier":"g"}],"enableGTKAppId":true},"bundle":{"fileAssociations":[{"ext":["x"]}]}`))
	if err == nil {
		t.Fatal("expected unknown keys to be rejected, got nil error")
	}
	for _, want := range []string{"app.windows[0].tabbingIdentifier", "app.enableGTKAppId", "bundle.fileAssociations"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	// Free-form values (Info.plist maps, resources maps) are not key-checked.
	if _, err := ParseConfig(cfgJSON(`"bundle":{"resources":{"a.txt":"b.txt"},"macOS":{"infoPlist":{"NSCameraUsageDescription":"x"}}}`)); err != nil {
		t.Fatalf("free-form maps must be accepted: %v", err)
	}
}

func TestParseConfigFrontendDistForms(t *testing.T) {
	cfg, err := ParseConfig(cfgJSON(`"build":{"frontendDist":["../index.html","../app.js"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Build.FrontendDist != "" || len(cfg.Build.FrontendDistFiles) != 2 || cfg.Build.FrontendDistFiles[1] != "../app.js" {
		t.Fatalf("file-list frontendDist not decoded: %+v", cfg.Build)
	}
	out, err := cfg.Build.MarshalJSON()
	if err != nil || !strings.Contains(string(out), `"frontendDist":["../index.html","../app.js"]`) {
		t.Fatalf("file list must round-trip, got %s (%v)", out, err)
	}

	if _, err := ParseConfig(cfgJSON(`"build":{"frontendDist":"https://example.com/app"}`)); err == nil || !strings.Contains(err.Error(), "is a URL") {
		t.Fatalf("remote frontendDist must be rejected with a clear error, got %v", err)
	}
	if _, err := ParseConfig(cfgJSON(`"build":{"frontendDist":[]}`)); err == nil {
		t.Fatal("empty frontendDist file list must be rejected")
	}
	if _, err := ParseConfig(cfgJSON(`"build":{"frontendDist":"./web","bogus":1}`)); err == nil || !strings.Contains(err.Error(), "build.bogus") {
		t.Fatalf("unknown build key must be rejected, got %v", err)
	}
}

func TestParseConfigHookCommands(t *testing.T) {
	cfg, err := ParseConfig(cfgJSON(`"build":{"beforeDevCommand":{"script":"npm run dev","cwd":"../web","wait":false},"beforeBuildCommand":"npm run build"}`))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Build.BeforeDevCommand; h == nil || h.Script != "npm run dev" || h.Cwd != "../web" || h.Wait {
		t.Fatalf("beforeDevCommand object not decoded: %+v", h)
	}
	if h := cfg.Build.BeforeBuildCommand; h == nil || h.Script != "npm run build" || h.Cwd != "" {
		t.Fatalf("beforeBuildCommand string not decoded: %+v", h)
	}
	if (&HookCommand{Script: "  "}).IsEmpty() != true || (*HookCommand)(nil).IsEmpty() != true {
		t.Fatal("blank/nil hooks must count as empty, like Tauri's \"\"")
	}
	if _, err := ParseConfig(cfgJSON(`"build":{"beforeBuildCommand":{"script":"x","wait":true}}`)); err == nil {
		t.Fatal("beforeBuildCommand.wait must be rejected (Tauri's build hook has no wait option)")
	}
	if _, err := ParseConfig(cfgJSON(`"build":{"beforeDevCommand":{"script":"x","shell":"bash"}}`)); err == nil {
		t.Fatal("unknown hook option must be rejected")
	}
}

func TestValidateIdentifier(t *testing.T) {
	for _, ok := range []string{"com.example.app", "io.github.user.my-app", "A1.b2"} {
		if err := ValidateIdentifier(ok); err != nil {
			t.Errorf("ValidateIdentifier(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"com.example.my_app", "com example", "com.example/app", ".com.example", "com..example", "com.exämple"} {
		if err := ValidateIdentifier(bad); err == nil {
			t.Errorf("ValidateIdentifier(%q) = nil, want error", bad)
		}
	}
	if _, err := ParseConfig([]byte(`{"productName":"A","identifier":"com.example.my_app"}`)); err == nil {
		t.Fatal("ParseConfig must reject an invalid identifier")
	}
}

func TestMergePatchRFC7396(t *testing.T) {
	base := map[string]any{"a": "b", "c": map[string]any{"d": "e", "f": "g"}}
	patch := map[string]any{"a": "z", "c": map[string]any{"f": nil}}
	got := MergePatch(base, patch).(map[string]any)
	if got["a"] != "z" {
		t.Fatalf("a = %v", got["a"])
	}
	c := got["c"].(map[string]any)
	if _, exists := c["f"]; exists || c["d"] != "e" {
		t.Fatalf("c = %v, want f deleted and d kept", c)
	}
	if base["a"] != "b" {
		t.Fatal("MergePatch must not mutate its input")
	}
	diff, changed := MergeDiff(base, got)
	if !changed {
		t.Fatal("expected a diff")
	}
	if round := MergePatch(base, diff).(map[string]any); round["a"] != "z" || len(round["c"].(map[string]any)) != 1 {
		t.Fatalf("MergeDiff patch does not reproduce target: %v", round)
	}
}

func TestLoadConfigForTargetAppliesPlatformOverlay(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), cfgJSON(`"app":{"windows":[{"title":"Base","width":800,"height":600}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	overlay := `{"productName":"App Mac","app":{"windows":[{"title":"Mac","width":900,"height":700,"titleBarStyle":"Overlay"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "gouri.macos.conf.json"), []byte(overlay), 0o644); err != nil {
		t.Fatal(err)
	}
	mac, err := LoadConfigForTarget(filepath.Join(dir, ConfigFileName), "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if mac.ProductName != "App Mac" || mac.App.Windows[0].TitleBarStyle != "Overlay" || mac.App.Windows[0].Width != 900 {
		t.Fatalf("macOS overlay not applied: %+v", mac)
	}
	win, err := LoadConfigForTarget(filepath.Join(dir, ConfigFileName), "windows")
	if err != nil {
		t.Fatal(err)
	}
	if win.ProductName != "App" || win.App.Windows[0].Title != "Base" {
		t.Fatalf("macOS overlay leaked into the windows config: %+v", win)
	}

	if err := os.WriteFile(filepath.Join(dir, "gouri.linux.conf.json"), []byte(`{"app":{"windows":[{"tabbingIdentifier":"g"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfigForTarget(filepath.Join(dir, ConfigFileName), "linux"); err == nil || !strings.Contains(err.Error(), "gouri.linux.conf.json") {
		t.Fatalf("an invalid overlay must fail naming the overlay file, got %v", err)
	}
}

func TestLoadConfigWithOverridesAndParseConfigFS(t *testing.T) {
	dir := t.TempDir()
	base := cfgJSON(`"version":"1.0.0","build":{"frontendDist":"./dist","beforeBuildCommand":"npm run build"}`)
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), base, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, cliPatch, err := LoadConfigWithOverrides(filepath.Join(dir, ConfigFileName), "linux", [][]byte{
		[]byte(`{"version":"2.0.0"}`),
		[]byte(`{"build":{"beforeBuildCommand":null}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != "2.0.0" || cfg.Build.BeforeBuildCommand != nil {
		t.Fatalf("overrides not applied in order: %+v", cfg)
	}
	if cliPatch == nil {
		t.Fatal("expected a CLI override patch")
	}
	// The runtime sees the same layers through the embedded FS.
	fsys := fstest.MapFS{
		ConfigFileName:            {Data: base},
		CLIOverrideConfigFileName: {Data: cliPatch},
		"gouri.windows.conf.json": {Data: []byte(`{"productName":"Win"}`)},
	}
	rt, err := ParseConfigFS(fsys, "windows")
	if err != nil {
		t.Fatal(err)
	}
	if rt.Version != "2.0.0" || rt.Build.BeforeBuildCommand != nil || rt.ProductName != "Win" {
		t.Fatalf("ParseConfigFS layers mismatch: %+v", rt)
	}
	if _, _, err := LoadConfigWithOverrides(filepath.Join(dir, ConfigFileName), "linux", [][]byte{[]byte(`[1]`)}); err == nil {
		t.Fatal("a non-object --config must be rejected")
	}
}

// plugins is an open map like Tauri's: app-defined plugin sections are kept and readable,
// while typos inside Gouri's own plugin sections are still rejected.
func TestPluginsConfigKeepsAppDefinedPlugins(t *testing.T) {
	base := `{"productName":"P","version":"1.0.0","identifier":"com.example.p","plugins":`
	cfg, err := ParseConfig([]byte(base + `{"updater":{"pubkey":"K"},"my-plugin":{"timeout":30,"names":["a"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Plugins.Updater == nil || cfg.Plugins.Updater.PubKey != "K" {
		t.Fatalf("updater = %+v", cfg.Plugins.Updater)
	}
	if got := string(cfg.PluginConfig("my-plugin")); got != `{"timeout":30,"names":["a"]}` {
		t.Fatalf("PluginConfig(my-plugin) = %s", got)
	}
	if cfg.PluginConfig("missing") != nil {
		t.Fatal("expected nil for an absent plugin")
	}
	out, err := json.Marshal(cfg.Plugins)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"my-plugin":{"timeout":30,"names":["a"]},"updater":{"pubkey":"K"}}` {
		t.Fatalf("marshal = %s", out)
	}
	if _, err := ParseConfig([]byte(base + `{"updater":{"pubky":"K"}}}`)); err == nil || !strings.Contains(err.Error(), "plugins.updater.pubky") {
		t.Fatalf("expected a typo in plugins.updater to be rejected, got %v", err)
	}
}

func TestCreateUpdaterArtifactsValues(t *testing.T) {
	for raw, want := range map[string]UpdaterArtifacts{
		`true`:           UpdaterArtifactsOn,
		`false`:          UpdaterArtifactsOff,
		`"v1Compatible"`: UpdaterArtifactsV1Compatible,
	} {
		cfg, err := ParseConfig([]byte(`{"productName":"U","version":"1.0.0","identifier":"com.example.u","bundle":{"createUpdaterArtifacts":` + raw + `}}`))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if cfg.Bundle.CreateUpdaterArtifacts != want {
			t.Fatalf("%s: got %v, want %v", raw, cfg.Bundle.CreateUpdaterArtifacts, want)
		}
		out, err := json.Marshal(cfg.Bundle)
		if err != nil {
			t.Fatal(err)
		}
		if want != UpdaterArtifactsOff && !strings.Contains(string(out), `"createUpdaterArtifacts":`+raw) {
			t.Fatalf("%s: marshalled as %s", raw, out)
		}
	}
	if _, err := ParseConfig([]byte(`{"productName":"U","version":"1.0.0","identifier":"com.example.u","bundle":{"createUpdaterArtifacts":"yes"}}`)); err == nil {
		t.Fatal("expected an invalid createUpdaterArtifacts value to be rejected")
	}
}
