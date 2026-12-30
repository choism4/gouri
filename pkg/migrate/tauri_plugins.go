package migrate

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	instancecompat "github.com/choism4/gouri/internal/port/tauripluginsingleinstance/compat"
	"github.com/choism4/gouri/pkg/core"
)

type translatedPlugin struct {
	name    string
	source  string // the call in main.go
	module  string // the package of the page, if it has one
	builder bool   // its Builder has options that Rust code sets
	uses    string // what in the Rust code asks for the hint, a regular expression
	hint    string // what has to be carried over by hand
	// features are the options of the call for the features of the crate.
	features [][2]string
}

// translatedPlugins are the plugins of pkg/tauriplugin in the order in which an application adds them. The first one is
// the one that Tauri wants before all others.
var translatedPlugins = []translatedPlugin{
	{name: "single-instance", builder: true, source: `tauriplugin.SingleInstance(func(args []string, cwd string) {
			// Port the original launch handler here. Use SingleInstanceWithApp for window access.
		})`, features: [][2]string{{"deep-link", "tauriplugin.ForwardDeepLinks()"}, {"semver", "tauriplugin.SingleInstanceSemver()"}}},
	{name: "window-state", builder: true, source: "tauriplugin.WindowState()", module: "@tauri-apps/plugin-window-state"},
	{name: "autostart", builder: true, source: "tauriplugin.Autostart()", module: "@tauri-apps/plugin-autostart", uses: `\bautolaunch\(\)|\btauri_plugin_autostart::init\([^)]*(Some|AppleScript)`,
		hint: "the arguments of init go to tauriplugin.AutostartArgs, MacosLauncher::AppleScript is tauriplugin.AutostartAppleScript, and Go code uses tauriplugin.SetAutostart for app.autolaunch()"},
	{name: "deep-link", source: "tauriplugin.DeepLink()", module: "@tauri-apps/plugin-deep-link", uses: `\bdeep_link\(\)`,
		hint: "app.deep_link() of Rust code is tauriplugin.OpenedURLs, ListenOpenURLs, RegisterScheme, RegisterSchemes and UnregisterScheme in Go"},
	{name: "dialog", source: "tauriplugin.Dialog()", module: "@tauri-apps/plugin-dialog"},
	{name: "fs", source: "tauriplugin.FS()", module: "@tauri-apps/plugin-fs"},
	{name: "persisted-scope", source: "tauriplugin.PersistedScope()", features: [][2]string{{"protocol-asset", "tauriplugin.PersistedAssetScope()"}}},
	{name: "opener", builder: true, source: "tauriplugin.Opener()", module: "@tauri-apps/plugin-opener"},
	{name: "shell", source: "tauriplugin.Shell()", module: "@tauri-apps/plugin-shell"},
	{name: "biometric", source: "tauriplugin.Biometric()", module: "@tauri-apps/plugin-biometric"},
	{name: "geolocation", source: "tauriplugin.Geolocation()", module: "@tauri-apps/plugin-geolocation"},
	{name: "haptics", source: "tauriplugin.Haptics()", module: "@tauri-apps/plugin-haptics"},
	{name: "global-shortcut", builder: true, source: "tauriplugin.GlobalShortcut()", module: "@tauri-apps/plugin-global-shortcut", uses: `\bglobal_shortcut\(\)`,
		hint: "check tauriplugin.Shortcuts and the migrated setup calls, then port remaining dynamic shortcuts to tauriplugin.RegisterShortcut or tauriplugin.RegisterShortcuts"},
	{name: "positioner", source: "tauriplugin.Positioner()", module: "@tauri-apps/plugin-positioner", uses: `\bmove_window(_constrained)?\(|\bon_tray_event\b`,
		hint: "check placement calls outside migrated handlers. Use tauriplugin.MoveWindow, MoveWindowConstrained and OnTrayEvent in Go"},
	{name: "process", source: "tauriplugin.Process()", module: "@tauri-apps/plugin-process"},
	{name: "notification", source: "tauriplugin.Notification()", module: "@tauri-apps/plugin-notification"},
	{name: "log", builder: true, source: "tauriplugin.Log()", module: "@tauri-apps/plugin-log", uses: `\blog::|\b(trace|debug|info|warn|error)!`,
		hint: "Go code that writes to the log uses the default logger of log/slog, for example slog.Info"},
	{name: "os", source: "tauriplugin.OS()", module: "@tauri-apps/plugin-os"},
	{name: "store", builder: true, source: "tauriplugin.Store()", module: "@tauri-apps/plugin-store", uses: `\bStoreExt\b`,
		hint: "app.store(…) of Rust code is tauriplugin.OpenStore in Go, and app.get_store(…) is tauriplugin.GetStore"},
	{name: "sql", builder: true, source: "tauriplugin.SQL()", module: "@tauri-apps/plugin-sql", uses: `\badd_migrations\s*\(|\bDbInstances\b`,
		hint: "preserve unresolved migrations in tauriplugin.SQLMigrations with the same versions and text. Use tauriplugin.OpenSQL in Go for DbInstances"},
	{name: "cli", source: "tauriplugin.CLI()", module: "@tauri-apps/plugin-cli", uses: `\.cli\(\)`,
		hint: "app.cli().matches() and matches_from of Rust code are tauriplugin.CommandLine and tauriplugin.ParseCommandLine in Go"},
	{name: "clipboard-manager", source: "tauriplugin.ClipboardManager()", module: "@tauri-apps/plugin-clipboard-manager"},
	{name: "updater", builder: true, source: "tauriplugin.Updater()", module: "@tauri-apps/plugin-updater",
		features: [][2]string{{"-zip", "tauriplugin.UpdateWithoutZip()"}}},
	{name: "upload", source: "tauriplugin.Upload()", module: "@tauri-apps/plugin-upload"},
	{name: "websocket", builder: true, source: "tauriplugin.WebSocket()", module: "@tauri-apps/plugin-websocket"},
	{name: "http", source: "tauriplugin.HTTP()", module: "@tauri-apps/plugin-http", uses: `\btauri_plugin_http::reqwest\b`,
		hint: "requests that Rust code makes with reqwest are for net/http in Go",
		features: [][2]string{{"dangerous-settings", "tauriplugin.HTTPDangerousSettings()"}, {"unsafe-headers", "tauriplugin.HTTPUnsafeHeaders()"},
			{"-cookies", "tauriplugin.HTTPNoCookies()"},
			{"gzip", "tauriplugin.HTTPGzip()"}, {"deflate", "tauriplugin.HTTPDeflate()"},
			{"brotli", "tauriplugin.HTTPBrotli(httpbrotli.Open)"}, {"zstd", "tauriplugin.HTTPZstd(httpzstd.Open)"}}},
	{name: "localhost", source: "tauriplugin.Localhost(port)"},
}

// crate is a dependency of Cargo.toml.
type crate struct {
	requirement string // Cargo.toml version, for exact or minimum versions when a lock is absent
	features    []string
	noDefaults  bool // has default-features = false
}

// has reports whether a feature is on. With a - before the name, it reports whether a feature that is one of the defaults is
// off.
func (c crate) has(feature string) bool {
	if name, off := strings.CutPrefix(feature, "-"); off {
		return c.noDefaults && !slices.Contains(c.features, name) && !slices.Contains(c.features, "default")
	}
	return slices.Contains(c.features, feature)
}

// Before 2.5 the desktop target can only supply the JavaScript API. A
// broad Cargo requirement such as "2" also admits current releases.
func (c crate) desktopBiometric(locked string) bool {
	if locked == "" {
		requirement := strings.TrimSpace(c.requirement)
		if !strings.HasPrefix(requirement, "=") && !strings.HasPrefix(requirement, "~") {
			return true
		}
		locked = strings.TrimSpace(requirement[1:])
		if strings.Count(locked, ".") == 1 {
			locked += ".0"
		}
	}
	v, err := semver.ParseVersion(locked)
	return err != nil || v.Compare(semver.Version{Major: 2, Minor: 5}) >= 0
}

// sqlSource selects exactly the drivers compiled into the Rust application.
// SQL() is the public Go shorthand for the SQLite-only feature set.
func (c crate) sqlSource(call string) (string, []string) {
	var drivers, imports []string
	if c.has("sqlite") {
		drivers = append(drivers, "tauriplugin.SQLite()")
	}
	for _, name := range []string{"mysql", "postgres"} {
		if c.has(name) {
			imports = append(imports, "sql"+name)
			drivers = append(drivers, "sql"+name+".Driver()")
		}
	}
	if len(imports) == 0 && c.has("sqlite") {
		return call, nil
	}
	option := "tauriplugin.SQLDrivers(" + strings.Join(drivers, ", ") + ")"
	const start = "tauriplugin.SQL("
	if call != start+")" {
		option += ", "
	}
	return start + option + strings.TrimPrefix(call, start), imports
}

// cratesOf returns the dependencies by the name that they have on crates.io.
func cratesOf(srcTauriDir string, requested ...string) map[string]crate {
	return projectCrates(srcTauriDir, requested, false)
}

// Updater and CLI need their settings on the same target as the
// dependency. The localhost plugin also needs the port from the Rust code.
func (p translatedPlugin) skipReason(cfg core.Config, setup pluginSetup) string {
	if p.name == "updater" && (cfg.Plugins == nil || cfg.Plugins.Updater == nil) || p.name == "cli" && cfg.PluginConfig("cli") == nil {
		return fmt.Sprintf("tauri-plugin-%s needs plugins.%[1]s in the configuration and is omitted on targets without it", p.name)
	}
	if p.name == "localhost" && (setup.call == "" || len(setup.registrations) != 1 || setup.registrations[0].unknown) {
		return "tauri-plugin-localhost: add " + p.source + " to main.go at the original registration, preserving the host and any on_request hook. Use WindowOptions.URL for windows created in Rust"
	}
	return ""
}

// Inspect the Rust source once per plugin, independent of the target count.
func (p translatedPlugin) migrationWarnings(rust string, builder pluginSetup) (warnings []string) {
	if builder.guestOnly {
		return nil
	}
	crate := "tauri_plugin_" + strings.ReplaceAll(p.name, "-", "_")
	switch {
	case p.name == "single-instance":
		if !builder.instanceHandler {
			warnings = append(warnings, "the callback of "+crate+" has to be written in main.go, at tauriplugin.SingleInstance. Use SingleInstanceWithApp to receive the existing app handle.")
		}
		if builder.unresolved {
			warnings = append(warnings, "check the single-instance builder in main.go. Port a computed Linux bus name to tauriplugin.DBusID.")
		}
	case p.name == "store" && regexp.MustCompile(`\.(register|default)_(de)?serialize_fn\s*\(`).MatchString(maskRustLiterals(rust)):
		warnings = append(warnings, "the Rust code makes tauri_plugin_store with a Builder. Port its file format callbacks to tauriplugin.StoreWithCodecs in main.go before opening existing data. Keep the original serializeFnName and deserializeFnName registrations.")
	case p.name == "autostart" && builder.unresolved:
		warnings = append(warnings, "the Rust code makes tauri_plugin_autostart with a Builder or init. Check the launcher and arguments and port unresolved options to tauriplugin.AutostartArgs and tauriplugin.AutostartAppleScript in main.go.")
	case builder.shortcutHandler:
		warnings = append(warnings, "tauri-plugin-global-shortcut: port the Rust with_handler callback to tauriplugin.OnShortcut in main.go. The registered keys do not run any Rust code.")
	case builder.call != "":
		// Statically resolved. No Rust options remain.
	case p.name == "sql" && regexp.MustCompile(`\badd_migrations\s*\(`).MatchString(rust):
		// The migration-specific warning below explains what to port.
	case builder.unresolved, p.builder && regexp.MustCompile(`\b`+crate+`::Builder\b`).MatchString(rust):
		warnings = append(warnings, fmt.Sprintf("the Rust code makes %s with a Builder; carry its options over to tauriplugin in main.go", crate))
	}
	uses := p.uses
	if p.name == "autostart" && (builder.call != "" || builder.unresolved) {
		uses = `\bautolaunch\(\)`
	}
	if p.name == "sql" && builder.call != "" {
		uses = `\bDbInstances\b`
	}
	if uses != "" && regexp.MustCompile(uses).MatchString(rust) {
		warnings = append(warnings, "tauri-plugin-"+p.name+": "+p.hint)
	}
	return warnings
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

type pluginCode struct {
	assetOptions  string
	sourcePlugins bool
	desktop       desktopSetup
	calls         string
	drivers       []string
}

// A plugin can be absent, have different options or use different SQL
// drivers on different targets of the same project.
type pluginVariant struct {
	inSetup bool
	profile string
	before  string
	source  string
	targets []cargoTarget
}

func (p translatedPlugin) registration(c crate, setup pluginSetup, locked string) (string, []string) {
	source := p.source
	if setup.call != "" {
		source = setup.call
	}
	if p.name == "shell" {
		return "tauriplugin.ShellWithDecoder(shellencoding.Lookup)", []string{"shellencoding"}
	}
	if p.name == "positioner" && !c.has("tray-icon") {
		return "tauriplugin.PositionerWithoutTray()", nil
	}
	if p.name == "fs" {
		return c.fsSource(locked), nil
	}
	if p.name == "sql" {
		return c.sqlSource(source)
	}
	for _, f := range p.features {
		if c.has(f[0]) {
			source = strings.TrimSuffix(source, ")")
			if !strings.HasSuffix(source, "(") {
				source += ", "
			}
			source += f[1] + ")"
		}
	}
	var imports []string
	if p.name == "http" {
		for _, name := range []string{"brotli", "zstd"} {
			if c.has(name) {
				imports = append(imports, "http"+name)
			}
		}
	}
	return source, imports
}

var (
	resolverName        = regexp.MustCompile(`\b(?:asset_resolver|AssetResolver)\b|\btauri\s*::\s*Assets\b`)
	iteratorCall        = regexp.MustCompile(`(?:\.|::)\s*iter\s*\(`)
	assetContextBinding = regexp.MustCompile(`\blet\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*(?::[^=;]+)?=\s*(?:(?:::)?tauri\s*::\s*)?generate_context\s*!`)
	assetContextParam   = regexp.MustCompile(`\b([a-zA-Z_]\w*)\s*:\s*(?:&\s*(?:mut\s+)?)?(?:::)?tauri\s*::\s*Context\b`)
	assetContextUse     = regexp.MustCompile(`\b([a-zA-Z_]\w*)\s*\.\s*(set_assets\s*\(|assets\b)`)
	assetSetter         = regexp.MustCompile(`\btauri\s*::\s*Context\s*::\s*set_assets\s*\(`)
	assetMacro          = regexp.MustCompile(`\bgenerate_context\s*!\s*\(`)
	assetArgument       = regexp.MustCompile(`^assets\s*=`)
)

// Keep custom store diagnostics separate from compression. A backend can
// replace a page without ever enumerating the stored representation.
func assetUsage(rust string) (iterate, replace bool) {
	if !strings.Contains(rust, "asset") && !strings.Contains(rust, "Asset") {
		return false, false
	}
	code := maskRustLiterals(stripRustCommentsPreserveLines(rust))
	store := resolverName.MatchString(code)
	replace = assetSetter.MatchString(code)
	bindings := map[string]bool{}
	for _, pattern := range []*regexp.Regexp{assetContextBinding, assetContextParam} {
		for _, m := range pattern.FindAllStringSubmatch(code, -1) {
			bindings[m[1]] = true
		}
	}
	for _, indices := range assetContextUse.FindAllStringSubmatchIndex(code, -1) {
		if !bindings[code[indices[2]:indices[3]]] {
			continue
		}
		store = true
		rest := strings.TrimSpace(code[indices[1]:])
		if strings.HasPrefix(code[indices[4]:indices[5]], "set_assets") || strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==") {
			replace = true
		}
	}
	for _, m := range assetMacro.FindAllStringIndex(code, -1) {
		args, end := setupArguments(code, m[1]-1)
		if end == 0 {
			continue
		}
		for _, arg := range splitTopLevel(args, ',') {
			if assetArgument.MatchString(strings.TrimSpace(arg)) {
				replace = true
			}
		}
	}
	return (store || replace) && iteratorCall.MatchString(code), replace
}

// Keep one registration per distinct call in main.go. Iterate in plugin
// order so single-instance still runs before any other plugin on every OS.
func tauriPluginBlock(member cargoMember, configs map[string]core.Config, rust string, builders pluginSetups, http map[cargoTarget][]string, local ...*sourcePlugin) (names, warnings []string, code pluginCode) {
	variants := make(map[string][]pluginVariant)
	assetIterator, customAssets := assetUsage(rust)
	if customAssets {
		warnings = append(warnings, "port the custom Tauri asset store with gourirt.WithAssets(...) before gourirt.NewApp in main.go. Keep the previous store for any fallback, including iteration and page CSP hashes")
	}
	var compressed []cargoTarget
	n := 0
	for _, platform := range tauriPlatforms {
		cfg, ok := configs[core.PlatformConfigFileName(platform)]
		if !ok {
			cfg = configs[""]
		}
		selection := selectCargoFeatures(member.manifest, cfg.Build.Features)
		for _, arch := range cargoArchs(platform) {
			n++
			target := cargoTarget{platform: platform, arch: arch}
			crates := selection.dependenciesFor(member.manifest, false, target)
			if dep, ok := crates["tauri"]; assetIterator && ok && (!dep.has("-compression") || crates["tauri-macros"].has("compression")) {
				compressed = append(compressed, target)
			}
			for _, p := range member.pathPlugins {
				delete(crates, "tauri-plugin-"+p.name)
			}
			warnings = append(warnings, missingPluginWarnings(crates)...)
			for _, p := range translatedPlugins {
				dep, ok := crates["tauri-plugin-"+p.name]
				if !ok {
					continue
				}
				if extra := http[target]; p.name == "http" && len(extra) > 0 {
					dep = mergeCrate(dep, crate{requirement: dep.requirement, noDefaults: true, features: extra})
				}
				setup := builders[p.name]
				if note := p.skipReason(cfg, setup); note != "" {
					warnings = append(warnings, note)
					continue
				}
				if p.name == "updater" && cfg.Plugins.Updater.Windows != nil {
					setup = setup.withInstallerArgs()
				}
				version := member.versions["tauri-plugin-"+p.name]
				// Earlier biometric releases publish the guest script even on
				// desktop, but their Rust plugin is compiled only on mobile.
				if p.name == "biometric" && !dep.desktopBiometric(version) {
					setup = pluginSetup{guestOnly: true}
				}
				for _, mode := range setup.modes(target) {
					if !mode.active && p.name == "localhost" {
						continue // no guest API
					}
					var call, before string
					if mode.active {
						var drivers []string
						if platform == "linux" && p.name == "single-instance" {
							zbus := member.versions["tauri-plugin-single-instance/zbus"]
							if instancecompat.ReplacesLinuxInstance(version, zbus) {
								warnings = append(warnings, fmt.Sprintf("tauri-plugin-single-instance %s with zbus %s allows multiple processes on Linux. Check concurrent writes and deep links before running a second copy.", version, zbus))
							}
						}
						if p.name == "persisted-scope" {
							if v, err := semver.ParseVersion(version); err == nil && v.Major == 2 && v.Compare(semver.Version{Major: 2, Minor: 4, Patch: 3}) < 0 {
								warnings = append(warnings, fmt.Sprintf("tauri-plugin-persisted-scope %s saves on grants only. Gouri also saves revocations, as in 2.4.3 and later. A file revoked before quitting can stay blocked after restart.", version))
							}
						}
						call, drivers = p.registration(dep, setup, version)
						before = setup.before
						code.drivers = append(code.drivers, drivers...)
					} else {
						call = "tauriplugin.GuestOnly(" + p.source + ")"
					}
					list := variants[p.name]
					i := slices.IndexFunc(list, func(v pluginVariant) bool { return v.source == call && v.profile == mode.guard })
					if i < 0 {
						i = len(list)
						list = append(list, pluginVariant{source: call, before: before, profile: mode.guard, inSetup: mode.active && setup.inSetup})
					}
					list[i].targets = append(list[i].targets, target)
					variants[p.name] = list
				}
			}
		}
	}
	var body, calls, setup strings.Builder
	guard := ""
	flush := func() {
		if calls.Len() == 0 {
			return
		}
		if guard != "" {
			body.WriteString("\n\tif " + guard + " {")
		}
		body.WriteString(setup.String())
		body.WriteString("\n\topts = append(opts, gourirt.WithTauriPlugins(\n" + calls.String() + "\t))")
		if guard != "" {
			body.WriteString("\n\t}")
		}
		setup.Reset()
		calls.Reset()
	}
	for _, p := range translatedPlugins {
		list := variants[p.name]
		if len(list) == 0 {
			continue
		}
		names = append(names, p.name)
		warnings = append(warnings, p.migrationWarnings(rust, builders[p.name])...)
		for _, v := range list {
			condition := ""
			if len(v.targets) != n {
				condition = conditionForTargets(v.targets)
			}
			condition = bothTargets(condition, v.profile)
			if guard != condition {
				flush()
				guard = condition
			}
			setup.WriteString(v.before)
			if v.inSetup {
				// Cargo still contributes its guest script to the configured
				// windows. Register the native plugin only at the setup step.
				value := fmt.Sprintf("setupPlugins[%q]", p.name)
				fmt.Fprintf(&setup, "\n%s = %s\n", value, v.source)
				calls.WriteString("\t\ttauriplugin.GuestOnly(" + value + "),\n")
			} else {
				calls.WriteString("\t\t" + v.source + ",\n")
			}
		}
	}
	flush()
	if body.Len() > 0 {
		code.calls = "\n\t// Register the Cargo plugins enabled for this build target." + body.String()
	}
	for _, p := range member.pathPlugins {
		if slices.ContainsFunc(local, func(plugin *sourcePlugin) bool { return plugin.scope.dependency == p }) {
			names = append(names, p.name)
		}
		if p.global != "" {
			code.calls += fmt.Sprintf("\nopts=append(opts,gourirt.WithTauriPlugins(tauriplugin.GuestOnly(gourirt.NewPluginBuilder(%q).GlobalAPIScript(%q).Build())))", p.name, p.global)
		}
	}
	if len(compressed) != 0 {
		code.drivers = append(code.drivers, "assetbrotli")
		code.assetOptions = "\nopts=append(opts,gourirt.WithAssetEncoder(assetbrotli.Encode))\n"
		if len(compressed) != n {
			code.assetOptions = "\nif " + conditionForTargets(compressed) + "{" + code.assetOptions + "}\n"
		}
	}
	code.drivers = uniqueSorted(code.drivers)
	return names, uniqueSorted(warnings), code
}
