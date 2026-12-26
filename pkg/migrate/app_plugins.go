package migrate

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// appPlugins are the packages of pkg/plugin that plugin.RegisterAllOnRouter does not have, by the name of the plugin.
var appPlugins = []struct {
	name, pkg string
	before    string // statements before the list, which fail with err
	source    string // the element of the list in main.go
	hint      string // what has to be carried over by hand
}{
	{name: "autostart", pkg: "autostart", source: "autostart.New(autostart.WithIdentifier(cfg.Identifier), autostart.WithAppName(cfg.ProductName))",
		hint: "arguments for the start at login go to autostart.WithArgs in main.go"},
	{name: "cli", pkg: "cli", before: "arguments, err := cli.FromAppConfig(cfg)", source: "arguments"},
	{name: "deep-link", pkg: "deep_link", source: "deepLinks"},
	{name: "global-shortcut", pkg: "global_shortcut", source: "global_shortcut.New()",
		hint: "shortcuts that Rust code registers have to be registered in Go, with RegisterShortcut"},
	{name: "http", pkg: "http", source: "http.New()"},
	{name: "log", pkg: "log", before: `logDir, err := plugin.NewTauriBaseDirResolver(cfg.Identifier, "")(plugin.BaseDirAppLog)`,
		source: `log.New(log.WithLevel(log.LevelTrace), log.WithWriter(os.Stdout), log.WithFile(filepath.Join(logDir, cfg.ProductName+".log"), 40000, 1))`,
		hint:   "main.go logs to stdout and the log folder, the default of Tauri; carry other targets and levels over"},
	{name: "sql", pkg: "sql", before: `configDir, err := plugin.NewTauriBaseDirResolver(cfg.Identifier, "")(plugin.BaseDirAppConfig)`,
		source: "sql.New(sql.WithBaseDir(configDir))",
		hint:   "main.go has to import a driver of database/sql and name it with sql.WithDriver; migrations have to be run in Go"},
	{name: "store", pkg: "store", source: "store.New(store.WithIdentifier(cfg.Identifier))"},
	{name: "upload", pkg: "upload", source: "upload.New(upload.WithWindowEval(gourirt.WindowEval(app)))"},
	{name: "websocket", pkg: "websocket", source: "websocket.New(websocket.WithWindowEval(gourirt.WindowEval(app)))"},
}

// alwaysThere are the plugins that every generated main.go has.
var alwaysThere = []string{"clipboard-manager", "fs", "os"}

// detectAppPlugins returns the names of appPlugins that Cargo.toml has, and warns about plugins that Gouri does not have.
func detectAppPlugins(crates map[string]crate, cfg core.Config) (names, warnings []string) {
	for _, p := range appPlugins {
		if _, ok := crates["tauri-plugin-"+p.name]; !ok {
			continue
		}
		if p.name == "cli" && cfg.PluginConfig("cli") == nil {
			warnings = append(warnings, "tauri-plugin-cli needs plugins.cli in the configuration; it was not added to main.go")
			continue
		}
		names = append(names, p.name)
		if p.hint != "" {
			warnings = append(warnings, "tauri-plugin-"+p.name+": "+p.hint)
		}
	}
	var missing []string
	for name := range crates {
		plugin, ok := strings.CutPrefix(name, "tauri-plugin-")
		if !ok || slices.Contains(names, plugin) || slices.Contains(alwaysThere, plugin) || plugin == "cli" ||
			slices.ContainsFunc(translatedPlugins, func(p translatedPlugin) bool { return p.name == plugin }) {
			continue
		}
		missing = append(missing, name)
	}
	slices.Sort(missing)
	for _, name := range missing {
		warnings = append(warnings, fmt.Sprintf("%s has no counterpart in Gouri: its commands answer with an error until there is one in Go", name))
	}
	return names, warnings
}

// deepLinkBlock makes the plugin before the application, because it hears of the URLs that the system opens.
func deepLinkBlock(cfg core.Config) string {
	var schemes string
	var settings tauriDeepLinkRaw
	_ = json.Unmarshal(cfg.PluginConfig("deep-link"), &settings)
	for _, s := range extractDeepLinkSchemes(settings.Desktop) {
		schemes += ", " + strconv.Quote(s)
	}
	if schemes != "" {
		schemes = ", deep_link.WithSchemes(" + schemes[2:] + ")"
	}
	return "\n\n\tdeepLinks := deep_link.New(deep_link.WithIdentifier(cfg.Identifier), deep_link.WithAppName(cfg.ProductName)" + schemes +
		", deep_link.WithStartupArgs(os.Args[1:]))\n\topts = append(opts, gourirt.WithOnOpenURLs(deepLinks.HandleOpenURLs))"
}

// appPluginBlock is the part of main.go that adds the plugins, and its imports.
func appPluginBlock(names []string) (block, imports string) {
	var before, list strings.Builder
	for _, p := range appPlugins {
		if !slices.Contains(names, p.name) {
			continue
		}
		imports += "\n\t\"github.com/choism4/gouri/pkg/plugin/" + p.pkg + "\""
		if p.before != "" {
			before.WriteString("\t" + p.before + "\n\tif err != nil {\n\t\tlogger.Error(\"" + p.pkg + "_failed\", \"error\", err.Error())\n\t\tos.Exit(1)\n\t}\n")
		}
		list.WriteString("\t\t" + p.source + ",\n")
	}
	if imports == "" {
		return "", ""
	}
	return "\n\n\t// The other plugins of Cargo.toml. The pages call them with @gouri-apps/tauri-compat. They send their events with app.\n" + before.String() +
		"\tfor _, p := range []plugin.RouterPlugin{\n" + list.String() + "\t} {\n" +
		"\t\tif err := errors.Join(p.Register(app), p.RegisterOnRouter(router)); err != nil {\n\t\t\tlogger.Error(\"register_plugin_failed\", \"plugin\", p.Name(), \"error\", err.Error())\n\t\t\tos.Exit(1)\n\t\t}\n\t}", imports
}
