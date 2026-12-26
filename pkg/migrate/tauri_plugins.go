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

// translatedPlugins are the plugins of pkg/tauriplugin in the order in which an application adds them. The first one is
// the one that Tauri wants before all others.
var translatedPlugins = []struct {
	name    string
	source  string // the call in main.go
	module  string // the package of the page, if it has one
	builder bool   // its Builder has options that Rust code sets
}{
	{name: "single-instance", builder: true, source: `tauriplugin.SingleInstance(func(args []string, cwd string) {
			// What the callback of tauri_plugin_single_instance does has to be written here, for example to show the window.
			logger.Info("second_instance", "args", args, "cwd", cwd)
		})`},
	{name: "window-state", builder: true, source: "tauriplugin.WindowState()", module: "@tauri-apps/plugin-window-state"},
	{name: "dialog", source: "tauriplugin.Dialog()", module: "@tauri-apps/plugin-dialog"},
	{name: "opener", builder: true, source: "tauriplugin.Opener()", module: "@tauri-apps/plugin-opener"},
	{name: "shell", source: "tauriplugin.Shell()", module: "@tauri-apps/plugin-shell"},
	{name: "process", source: "tauriplugin.Process()", module: "@tauri-apps/plugin-process"},
	{name: "notification", source: "tauriplugin.Notification()", module: "@tauri-apps/plugin-notification"},
	{name: "updater", builder: true, source: "tauriplugin.Updater()", module: "@tauri-apps/plugin-updater"},
}

// detectTauriPlugins returns the names of the translated plugins that Cargo.toml has. A warning says what of the Rust
// code does not come along. The updater needs its settings: Tauri does not start without them either.
func detectTauriPlugins(srcTauriDir string, cfg core.Config) (names, warnings []string) {
	data, err := os.ReadFile(filepath.Join(srcTauriDir, "Cargo.toml"))
	if err != nil {
		return nil, nil
	}
	manifest, err := parseTOML(data)
	if err != nil {
		return nil, nil
	}
	crates := map[string]bool{}
	add := func(table map[string]any) {
		deps, _ := table["dependencies"].(map[string]any)
		for key, dep := range deps {
			if fields, ok := dep.(map[string]any); ok {
				if real, ok := fields["package"].(string); ok {
					key = real
				}
			}
			crates[key] = true
		}
	}
	add(manifest)
	targets, _ := manifest["target"].(map[string]any)
	for _, target := range targets {
		if table, ok := target.(map[string]any); ok {
			add(table)
		}
	}
	rust := rustText(filepath.Join(srcTauriDir, "src"))
	for _, p := range translatedPlugins {
		if !crates["tauri-plugin-"+p.name] || p.name == "updater" && (cfg.Plugins == nil || cfg.Plugins.Updater == nil) {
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
func tauriPluginBlock(names []string) string {
	var calls strings.Builder
	for _, p := range translatedPlugins {
		for _, name := range names {
			if name == p.name {
				calls.WriteString("\t\t" + p.source + ",\n")
			}
		}
	}
	if calls.Len() == 0 {
		return ""
	}
	return "\n\t// The plugins of Cargo.toml that Gouri has as translations. The pages call them with the packages of Tauri.\n" +
		"\topts = append(opts, gourirt.WithTauriPlugins(\n" + calls.String() + "\t))"
}
