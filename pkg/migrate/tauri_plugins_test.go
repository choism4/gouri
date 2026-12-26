package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func pluginApp(t *testing.T, conf, cargo, rust string) (Report, string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "src-tauri")
	for name, text := range map[string]string{"tauri.conf.json": conf, "Cargo.toml": cargo, "src/lib.rs": rust} {
		file := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := Run(Options{SourcePath: dir, OutputDir: filepath.Join(dir, "out")})
	if err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile(filepath.Join(dir, "out", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	return report, string(main)
}

func TestMigrateAddsTheTranslatedPlugins(t *testing.T) {
	report, main := pluginApp(t, `{"identifier":"com.example.app","productName":"App","plugins":{
		"updater":{"pubkey":"a2V5","endpoints":["https://example.com/u"]},"shell":{"open":"^https://"},"opener":{"requireLiteralLeadingDot":false}}}`, `
[package]
name = "app"

[dependencies]
tauri = "2"
tauri-plugin-dialog = "2"
tauri-plugin-sql = "2"
state = { package = "tauri-plugin-window-state", version = "2" }

[dependencies.tauri-plugin-shell]
version = "2"

[target.'cfg(not(any(target_os = "android", target_os = "ios")))'.dependencies]
tauri-plugin-updater = "2"
tauri-plugin-single-instance = "2"
`, `fn run() { b.plugin(tauri_plugin_window_state::Builder::new().with_denylist(&["x"]).build()) }`)
	want := []string{"single-instance", "window-state", "dialog", "shell", "updater"}
	if !slices.Equal(report.TauriPlugins, want) {
		t.Errorf("%q, want %q", report.TauriPlugins, want)
	}
	last := -1
	for _, call := range []string{"gourirt.WithTauriPlugins(", "tauriplugin.SingleInstance(", "tauriplugin.WindowState()", "tauriplugin.Dialog()", "tauriplugin.Shell()", "tauriplugin.Updater()"} {
		at := strings.Index(main, call)
		if at <= last {
			t.Errorf("%s is missing or in the wrong place", call)
		}
		last = at
	}
	for _, no := range []string{"tauriplugin.Opener()", "tauriplugin.Process()", "tauriplugin.Notification()"} {
		if strings.Contains(main, no) {
			t.Errorf("%s is not in Cargo.toml", no)
		}
	}
	all := strings.Join(report.Warnings, "\n")
	for _, w := range []string{"callback of tauri_plugin_single_instance", "tauri_plugin_window_state with a Builder", "plugins.opener has an effect only when"} {
		if !strings.Contains(all, w) {
			t.Errorf("no warning about %q in %s", w, all)
		}
	}
	if strings.Contains(all, "plugins.shell") || strings.Contains(all, "plugins.updater") || strings.Contains(all, "tauri_plugin_updater") {
		t.Error(all)
	}
	conf, err := os.ReadFile(filepath.Join(report.OutputDir, "gouri.conf.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(conf)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(string(cfg.PluginConfig("shell"))+string(cfg.PluginConfig("opener"))), ""); got != `{"open":"^https://"}{"requireLiteralLeadingDot":false}` {
		t.Error(got)
	}
	if got := TranslatedPluginModules(report.TauriPlugins); !slices.Equal(got, []string{"@tauri-apps/plugin-window-state", "@tauri-apps/plugin-dialog", "@tauri-apps/plugin-shell", "@tauri-apps/plugin-updater"}) {
		t.Error(got)
	}
}

func TestMigrateWithoutPlugins(t *testing.T) {
	// The updater without settings would keep the application from starting.
	report, main := pluginApp(t, `{"identifier":"com.example.app","plugins":{"shell":{"open":true}}}`, "[dependencies]\ntauri = \"2\"\ntauri-plugin-updater = \"2\"\n", "")
	if len(report.TauriPlugins) != 0 || strings.Contains(main, "tauriplugin") {
		t.Error(report.TauriPlugins, main)
	}
	if !strings.Contains(strings.Join(report.Warnings, "\n"), "plugins.shell has an effect only when") {
		t.Error(report.Warnings)
	}
}
