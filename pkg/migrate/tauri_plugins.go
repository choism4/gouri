package migrate

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

type translatedPlugin struct {
	name    string
	source  string // the call in main.go
	module  string // the package of the page, if it has one
	builder bool   // its Builder has options that Rust code sets
	uses    string // what in the Rust code asks for the hint, a regular expression
	hint    string // what has to be carried over by hand
}

// translatedPlugins are the plugins of pkg/tauriplugin in the order in which an application adds them. The first one is
// the one that Tauri wants before all others.
var translatedPlugins = []translatedPlugin{
	{name: "single-instance", builder: true, source: `tauriplugin.SingleInstance(func(args []string, cwd string) {
			// What the callback of tauri_plugin_single_instance does has to be written here, for example to show the window.
			logger.Info("second_instance", "args", args, "cwd", cwd)
		})`},
	{name: "window-state", builder: true, source: "tauriplugin.WindowState()", module: "@tauri-apps/plugin-window-state"},
	{name: "autostart", builder: true, source: "tauriplugin.Autostart()", module: "@tauri-apps/plugin-autostart", uses: `\bautolaunch\(\)|\btauri_plugin_autostart::init\([^)]*(Some|AppleScript)`,
		hint: "the arguments of init go to tauriplugin.AutostartArgs, MacosLauncher::AppleScript is tauriplugin.AutostartAppleScript, and Go code uses tauriplugin.SetAutostart for app.autolaunch()"},
	{name: "deep-link", source: "tauriplugin.DeepLink()", module: "@tauri-apps/plugin-deep-link", uses: `\bdeep_link\(\)`,
		hint: "app.deep_link() of Rust code is tauriplugin.OpenedURLs, OnOpenURLs, RegisterScheme, RegisterSchemes and UnregisterScheme in Go"},
	{name: "dialog", source: "tauriplugin.Dialog()", module: "@tauri-apps/plugin-dialog"},
	{name: "fs", source: "tauriplugin.FS()", module: "@tauri-apps/plugin-fs"},
	{name: "opener", builder: true, source: "tauriplugin.Opener()", module: "@tauri-apps/plugin-opener"},
	{name: "shell", source: "tauriplugin.Shell()", module: "@tauri-apps/plugin-shell"},
	{name: "global-shortcut", builder: true, source: "tauriplugin.GlobalShortcut()", module: "@tauri-apps/plugin-global-shortcut", uses: `\bglobal_shortcut\(\)`,
		hint: "shortcuts that Rust code registers have to be registered in Go: with tauriplugin.Shortcuts and tauriplugin.OnShortcut at the start, or with tauriplugin.RegisterShortcut later"},
	{name: "positioner", source: "tauriplugin.Positioner()", module: "@tauri-apps/plugin-positioner", uses: `\bmove_window(_constrained)?\(|\bon_tray_event\b`,
		hint: "move_window and on_tray_event of Rust code are tauriplugin.MoveWindow and tauriplugin.TrayIconAt in Go"},
	{name: "process", source: "tauriplugin.Process()", module: "@tauri-apps/plugin-process"},
	{name: "notification", source: "tauriplugin.Notification()", module: "@tauri-apps/plugin-notification"},
	{name: "log", builder: true, source: "tauriplugin.Log()", module: "@tauri-apps/plugin-log", uses: `\blog::|\b(trace|debug|info|warn|error)!`,
		hint: "Go code that writes to the log uses the default logger of log/slog, for example slog.Info"},
	{name: "os", source: "tauriplugin.OS()", module: "@tauri-apps/plugin-os"},
	{name: "store", builder: true, source: "tauriplugin.Store()", module: "@tauri-apps/plugin-store", uses: `\bStoreExt\b`,
		hint: "app.store(…) of Rust code is tauriplugin.OpenStore in Go"},
	{name: "clipboard-manager", source: "tauriplugin.ClipboardManager()", module: "@tauri-apps/plugin-clipboard-manager"},
	{name: "updater", builder: true, source: "tauriplugin.Updater()", module: "@tauri-apps/plugin-updater"},
	{name: "upload", source: "tauriplugin.Upload()", module: "@tauri-apps/plugin-upload"},
	{name: "websocket", builder: true, source: "tauriplugin.WebSocket()", module: "@tauri-apps/plugin-websocket"},
}

// crate is a dependency of Cargo.toml.
type crate struct{ features []string }

// cratesOf returns the dependencies by the name that they have on crates.io.
func cratesOf(srcTauriDir string) map[string]crate {
	crates := map[string]crate{}
	data, err := os.ReadFile(filepath.Join(srcTauriDir, "Cargo.toml"))
	if err != nil {
		return crates
	}
	manifest, err := parseTOML(data)
	if err != nil {
		return crates
	}
	add := func(table map[string]any) {
		deps, _ := table["dependencies"].(map[string]any)
		for key, dep := range deps {
			fields, _ := dep.(map[string]any)
			if real, ok := fields["package"].(string); ok {
				key = real
			}
			c := crates[key]
			features, _ := fields["features"].([]any)
			for _, f := range features {
				if f, ok := f.(string); ok {
					c.features = append(c.features, f)
				}
			}
			crates[key] = c
		}
	}
	add(manifest)
	targets, _ := manifest["target"].(map[string]any)
	for _, target := range targets {
		if table, ok := target.(map[string]any); ok {
			add(table)
		}
	}
	return crates
}

// detectTauriPlugins returns the names of the translated plugins that Cargo.toml has. A warning says what of the Rust
// code does not come along. The updater needs its settings: Tauri does not start without them either.
func detectTauriPlugins(crates map[string]crate, rust string, cfg core.Config) (names, warnings []string) {
	for _, p := range translatedPlugins {
		if _, ok := crates["tauri-plugin-"+p.name]; !ok || p.name == "updater" && (cfg.Plugins == nil || cfg.Plugins.Updater == nil) {
			continue
		}
		names = append(names, p.name)
		crate := "tauri_plugin_" + strings.ReplaceAll(p.name, "-", "_")
		switch {
		case p.name == "single-instance":
			warnings = append(warnings, "the callback of "+crate+" has to be written in main.go, at tauriplugin.SingleInstance")
		case p.builder && regexp.MustCompile(`\b`+crate+`::Builder\b`).MatchString(rust):
			warnings = append(warnings, fmt.Sprintf("the Rust code makes %s with a Builder; carry its options over to tauriplugin in main.go", crate))
		}
		if p.uses != "" && regexp.MustCompile(p.uses).MatchString(rust) {
			warnings = append(warnings, "tauri-plugin-"+p.name+": "+p.hint)
		}
	}
	return names, warnings
}

func rustText(dir string) string {
	var all strings.Builder
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ".rs" {
			if text, err := os.ReadFile(path); err == nil {
				all.Write(text)
				all.WriteByte('\n')
			}
		}
		return nil
	})
	return all.String()
}

// TranslatedPluginModules returns the npm packages of Tauri that belong to names, as in Report.TauriPlugins. The page
// keeps these packages: an alias to @gouri-apps/tauri-compat would lead to the plugins of pkg/plugin.
func TranslatedPluginModules(names []string) []string {
	var modules []string
	for _, p := range translatedPlugins {
		for _, name := range names {
			if name == p.name && p.module != "" {
				modules = append(modules, p.module)
			}
		}
	}
	return modules
}

// tauriPluginBlock is the part of main.go that adds the plugins.
// forward says that tauri-plugin-single-instance has its feature deep-link.
func tauriPluginBlock(names []string, forward bool) string {
	var calls strings.Builder
	for _, p := range translatedPlugins {
		for _, name := range names {
			if name == p.name {
				source := p.source
				if forward && name == "single-instance" {
					source = strings.TrimSuffix(source, ")") + ", tauriplugin.ForwardDeepLinks())"
				}
				calls.WriteString("\t\t" + source + ",\n")
			}
		}
	}
	if calls.Len() == 0 {
		return ""
	}
	return "\n\t// The plugins of Cargo.toml that Gouri has as translations. The pages call them with the packages of Tauri.\n" +
		"\topts = append(opts, gourirt.WithTauriPlugins(\n" + calls.String() + "\t))"
}
