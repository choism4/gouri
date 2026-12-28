package desktopadapter

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

// A new setting of core.Config must get a rule for a late Configure.
func TestLateSettingsAreComplete(t *testing.T) {
	var want, got []string
	names := func(prefix string, typ reflect.Type) {
		for i := range typ.NumField() {
			f := typ.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			switch {
			case f.Name == "App":
				continue
			case name == "-":
				name = strings.ToLower(f.Name)
			}
			want = append(want, prefix+name)
		}
	}
	names("", reflect.TypeFor[core.Config]())
	names("app.", reflect.TypeFor[core.AppConfig]())
	for _, l := range lateSettings {
		got = append(got, l.field)
		if (l.use == lateRefused) != (l.value != nil) {
			t.Error(l.field, "has no value to compare, or one that nobody reads")
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestLateChanges(t *testing.T) {
	base := func() core.Config {
		return core.Config{ProductName: "Demo", Identifier: "org.example.demo", Version: "1.0.0",
			Build: core.BuildConfig{DevURL: "http://localhost:5173"}}
	}
	files := fstest.MapFS{"index.html": {Data: []byte("x")}}
	dev := Settings{GOOS: "linux", DevMode: true}
	for name, c := range map[string]struct {
		settings         Settings
		old, change      func(*core.Config)
		entered          bool
		refused, ignored []string
	}{
		"nothing": {},
		"inlined plugins": {change: func(c *core.Config) {
			c.App.Security.InlinedPlugins = map[string]json.RawMessage{"reader": json.RawMessage(`{}`)}
		}, refused: []string{"app.security"}},
		"permission manifests": {change: func(c *core.Config) { c.Build.TauriACL = &core.TauriACL{BuildVersion: "2.7.6"} }, refused: []string{"build.tauriAcl"}},
		"plugin dependency":    {change: func(c *core.Config) { c.Build.TauriPluginCrates = map[string]string{"autostart/auto-launch": "0.6.0"} }, refused: []string{"build.tauriPluginCrates"}},
		"plugin version":       {change: func(c *core.Config) { c.Build.TauriPluginVersions = map[string]string{"fs": "2.4.5"} }, refused: []string{"build.tauriPluginVersions"}},
		"crate version":        {change: func(c *core.Config) { c.Build.TauriCrateVersion = "2.12.1" }, refused: []string{"build.tauriCrateVersion"}},
		"change directory":     {change: func(c *core.Config) { c.App.AppDirectoriesOverride = []byte(`"$DATA/other"`) }, refused: []string{"app.appDirectoriesOverride"}},
		"directory alias":      {old: func(c *core.Config) { c.App.AppDirectoriesOverride = []byte(`{"local-data":"$HOME/local"}`) }, change: func(c *core.Config) { c.App.AppDirectoriesOverride = []byte(`{"localData":"$HOME/local"}`) }},
		"window icon":          {settings: dev, change: func(c *core.Config) { c.App.WindowIconData = []byte{1} }, refused: []string{"app.windowIconData"}},
		"spaces":               {change: func(c *core.Config) { c.Identifier = " org.example.demo " }},
		"identifier":           {change: func(c *core.Config) { c.Identifier = "" }, refused: []string{"identifier"}},
		"several": {change: func(c *core.Config) {
			c.Version, c.MainBinaryName, c.App.Security.CSP = "2.0.0", "demo", "default-src 'self'"
			c.Plugins = &core.PluginsConfig{Updater: &core.UpdaterPluginConfig{}}
		}, refused: []string{"mainBinaryName", "version", "app.security", "plugins"}},
		"for the command only": {change: func(c *core.Config) {
			c.Schema, c.Bundle.Publisher, c.Build.FrontendDist, c.Build.DevURL = "x", "x", "x", "http://localhost:1"
		}},
		"for later windows": {change: func(c *core.Config) {
			c.App.WithGlobalTauri, c.App.MacOSPrivateApi = true, true
			c.App.Windows = []core.WindowOptions{{Label: "a"}}
		}},
		"windows in Run": {entered: true, change: func(c *core.Config) {
			c.App.Windows = []core.WindowOptions{{Label: "a"}}
		}, ignored: []string{"app.windows"}},
		"name": {change: func(c *core.Config) { c.ProductName = "Other" },
			ignored: []string{"productName (except for the titles of new windows)"}},
		"production base URL": {change: func(c *core.Config) { c.Build.FrontendDist = "https://example.org/root/" },
			refused: []string{"build.frontendDist"}},
		"unused production URL": {settings: dev, change: func(c *core.Config) { c.Build.FrontendDist = "https://example.org/root/" }},
		"development server": {settings: dev, change: func(c *core.Config) { c.Build.DevURL = "http://localhost:1" },
			refused: []string{"build.devUrl"}},
		"development server in a smoke test": {settings: Settings{GOOS: "linux", DevMode: true, SmokeTest: true},
			change: func(c *core.Config) { c.Build.DevURL = "http://localhost:1" }},
		"development server of the environment": {settings: Settings{GOOS: "linux", DevMode: true, EnvDevURL: "http://localhost:2"},
			change: func(c *core.Config) { c.Build.DevURL = "http://localhost:1" }},
		"first assets": {change: func(c *core.Config) { c.Assets = files }, refused: []string{"assets"}},
		"assets beside a provider": {settings: Settings{GOOS: "linux", AppScheme: true},
			change: func(c *core.Config) { c.Assets = files }, ignored: []string{"assets"}},
		"other assets": {old: func(c *core.Config) { c.Assets = files },
			change: func(c *core.Config) { c.Assets = fstest.MapFS{} }, ignored: []string{"assets"}},
		"same assets": {old: func(c *core.Config) { c.Assets = files }, change: func(c *core.Config) { c.Assets = files }},
		"no assets":   {old: func(c *core.Config) { c.Assets = files }, change: func(c *core.Config) { c.Assets = nil }},
	} {
		old, next := base(), base()
		if c.old != nil {
			c.old(&old)
		}
		if c.change != nil {
			c.change(&next)
		}
		if c.settings.GOOS == "" {
			c.settings.GOOS = "linux"
		}
		built, err1 := ConvertConfig(old, c.settings)
		converted, err2 := ConvertConfig(next, c.settings)
		if err1 != nil || err2 != nil {
			t.Fatal(name, err1, err2)
		}
		if got := lateRefusals(built, converted, c.settings); !slices.Equal(got, c.refused) {
			t.Errorf("%s: refused %q, want %q", name, got, c.refused)
		}
		if got := lateIgnored(built, converted, c.settings, c.entered); !slices.Equal(got, c.ignored) {
			t.Errorf("%s: ignored %q, want %q", name, got, c.ignored)
		}
	}
}
