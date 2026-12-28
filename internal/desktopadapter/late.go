package desktopadapter

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// LateConfigureError is the refusal of Configure once the application is built. Fields are the
// settings, named as in gouri.conf.json, that would have to change in what is built already.
// Nothing of the new configuration is taken then.
type LateConfigureError struct{ Fields []string }

func (e LateConfigureError) Error() string {
	return fmt.Sprintf("runtime: Configure cannot change %s any more; call it right after NewApp", strings.Join(e.Fields, ", "))
}

// lateUse says what becomes of a setting that changes when the application is built already.
type lateUse int

const (
	lateTaken   lateUse = iota // for the windows that are made from now on, as in the current backends
	lateRefused                // the port has it since the build
	lateUnread                 // only the gouri command reads it
)

// lateSettings has every setting of core.Config. Each value comes from the converted configuration, so
// two ways to write the same are no change.
var lateSettings = []struct {
	field string
	use   lateUse
	value func(Application) any
}{
	{"$schema", lateUnread, nil},
	{"productName", lateTaken, nil}, // see lateIgnored for the name of the application
	{"mainBinaryName", lateRefused, func(a Application) any { return a.Config.MainBinaryName }},
	{"version", lateRefused, func(a Application) any { return a.Config.Version }},
	{"identifier", lateRefused, func(a Application) any { return a.Config.Identifier }},
	{"build", lateUnread, nil}, // see frontendDist, devUrl and tauriCrateVersion
	{"app.windows", lateTaken, nil},
	{"app.androidTauriProtocolHostname", lateUnread, nil}, // Android only
	{"app.appDirectoriesOverride", lateRefused, func(a Application) any { return a.Config.App.AppDirectoriesOverride }},
	{"app.enableGTKAppId", lateRefused, func(a Application) any { return a.Config.App.EnableGTKAppID }},
	{"app.devDockIconData", lateRefused, func(a Application) any { return a.DevDockIconData }},
	{"app.windowIconData", lateRefused, func(a Application) any { return a.WindowIconData }},
	{"app.trayIcon", lateRefused, func(a Application) any { return []any{a.Config.App.TrayIcon, a.TrayIconData} }},
	{"app.tauriWindowDefaults", lateTaken, nil},
	{"app.withGlobalTauri", lateTaken, nil},
	{"app.macOSPrivateApi", lateTaken, nil},
	{"app.security", lateRefused, func(a Application) any { return []any{a.Config.App.Security, a.Isolation, a.PolicyOfTauri} }},
	{"app.useTauriOrigin", lateRefused, func(a Application) any { return a.UseTauriOrigin }},
	{"bundle", lateUnread, nil},
	{"plugins", lateRefused, func(a Application) any { return a.Config.Plugins }},
	{"assets", lateTaken, nil}, // see lateAssets
}

// lateRefusals are the settings that keep Configure from replacing built with next.
func lateRefusals(built, next Application, s Settings) (fields []string) {
	for _, l := range lateSettings {
		if l.use != lateRefused {
			continue
		}
		if !reflect.DeepEqual(l.value(built), l.value(next)) ||
			(l.field == "app.security" && (!slices.Equal(built.DeclaredCommands, next.DeclaredCommands) || !slices.Equal(built.AppPermissions, next.AppPermissions) || !maps.Equal(built.InlinedPlugins, next.InlinedPlugins))) {
			fields = append(fields, l.field)
		}
	}
	// The port decides with this address which pages are its own.
	if s.readsDevURL() && !reflect.DeepEqual(built.Config.Build.DevURL, next.Config.Build.DevURL) {
		fields = append(fields, "build.devUrl")
	}
	if built.FrontendURL != next.FrontendURL {
		fields = append(fields, "build.frontendDist")
	}
	if built.features != next.features {
		fields = append(fields, "build.tauriFeatures")
	}
	if built.TauriCrateVersion != next.TauriCrateVersion {
		fields = append(fields, "build.tauriCrateVersion")
	}
	if !maps.Equal(built.TauriPluginVersions, next.TauriPluginVersions) {
		fields = append(fields, "build.tauriPluginVersions")
	}
	if !maps.Equal(built.TauriPluginCrates, next.TauriPluginCrates) {
		fields = append(fields, "build.tauriPluginCrates")
	}
	if !reflect.DeepEqual(built.TauriACL, next.TauriACL) {
		fields = append(fields, "build.tauriAcl")
	}
	if next.Assets != nil && built.Assets == nil && !s.AppScheme {
		fields = append(fields, "assets")
	}
	return fields
}

// lateIgnored are the settings that change without an effect. The current backends ignore them in
// the same way, but without a word.
func lateIgnored(built, next Application, s Settings, entered bool) (fields []string) {
	if built.Package.Name != next.Package.Name {
		fields = append(fields, "productName (except for the titles of new windows)")
	}
	if entered && !reflect.DeepEqual(built.Config.App.Windows, next.Config.App.Windows) {
		fields = append(fields, "app.windows")
	}
	if next.Assets != nil && (built.Assets != nil || s.AppScheme) && !reflect.DeepEqual(built.Assets, next.Assets) {
		fields = append(fields, "assets")
	}
	return fields
}

// configureLate needs the lock. It returns what the log has to say.
func (a *App) configureLate(cfg core.Config, next Application) (ignored []string, err error) {
	if fields := lateRefusals(a.built, next, a.opts.Settings); fields != nil {
		return nil, LateConfigureError{fields}
	}
	ignored = lateIgnored(a.built, next, a.opts.Settings, a.entered)
	if a.entered { // Run has taken the list
		cfg.App.Windows = a.config.App.Windows
		next.Config.App.Windows, next.DisableIPC = a.converted.Config.App.Windows, a.converted.DisableIPC
	}
	a.config, a.configured, a.converted = cfg, true, next
	return ignored, nil
}

// SetAppScheme says that something answers for gouri:// now, see Settings.AppScheme. After the build it is too late,
// and the answer is false.
func (a *App) SetAppScheme() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase != collecting {
		return false
	}
	if a.opts.Settings.AppScheme {
		return true
	}
	a.opts.Settings.AppScheme = true
	if a.configured {
		// It was converted before, so it can be converted.
		if converted, err := ConvertConfig(a.config, a.opts.Settings); err == nil {
			a.converted = converted
		}
	}
	return true
}
