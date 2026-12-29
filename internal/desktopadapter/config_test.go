package desktopadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

var update = flag.Bool("update", false, "write testdata/converted.json")

type configCase struct {
	Name                              string
	Base, Macos, Windows, Linux       json.RawMessage
	MacosText, WindowsText, LinuxText string
}

func cases(t *testing.T) []configCase {
	t.Helper()
	var list []configCase
	readJSON(t, "testdata/cases.json", &list)
	return list
}

func readJSON(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err == nil {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		err = d.Decode(into)
	}
	if err != nil {
		t.Fatal(name, err)
	}
}

// parse reads the case as an application does that embeds gouri*.conf.json.
func (c configCase) parse(goos string) (core.Config, error) {
	files := fstest.MapFS{core.ConfigFileName: {Data: c.Base}}
	for _, f := range []struct {
		goos, text string
		patch      json.RawMessage
	}{{"darwin", c.MacosText, c.Macos}, {"windows", c.WindowsText, c.Windows}, {"linux", c.LinuxText, c.Linux}} {
		data := []byte(f.text)
		if f.text == "" {
			data = f.patch
		}
		if data != nil {
			files[core.PlatformConfigFileName(f.goos)] = &fstest.MapFile{Data: data}
		}
	}
	return core.ParseConfigFS(files, goos)
}

type answer struct {
	Config map[string]any `json:"config,omitempty"`
	Error  string         `json:"error,omitempty"`
}

func convertCase(t *testing.T, c configCase, goos string) answer {
	t.Helper()
	cfg, err := c.parse(goos)
	if err != nil {
		return answer{Error: err.Error()}
	}
	app, err := ConvertConfig(cfg, Settings{GOOS: goos})
	if err != nil {
		return answer{Error: err.Error()}
	}
	return answer{Config: pruned(t, app.Config)}
}

// pruned is prune of the recorder: it leaves out what has its default value.
func pruned(t *testing.T, c tauriutils.Config) map[string]any {
	t.Helper()
	window := toMap(t, tauriutils.DefaultWindowConfig())
	var prune func(value, def map[string]any)
	prune = func(value, def map[string]any) {
		for key, v := range value {
			d, known := def[key]
			if key != "label" && known && reflect.DeepEqual(v, d) {
				delete(value, key)
				continue
			}
			if list, ok := v.([]any); ok && key == "windows" {
				for _, w := range list {
					prune(w.(map[string]any), window)
				}
			} else if v, ok := v.(map[string]any); ok && key != "plugins" && known {
				d, _ := d.(map[string]any)
				prune(v, d)
			}
		}
	}
	value := toMap(t, c)
	prune(value, toMap(t, tauriutils.DefaultConfig()))
	return value
}

func toMap(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	var out map[string]any
	if err := d.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

var systems = []string{"darwin", "windows", "linux"}

// goField is how encoding/json names the place of an error, which is another way since Go 1.27.
var goField = regexp.MustCompile(`Go struct field \S+ `)

// TestConvertedConfigs holds every result of the conversion, and every refusal, for the three
// systems.
func TestConvertedConfigs(t *testing.T) {
	got := map[string]map[string]answer{}
	for _, c := range cases(t) {
		if got[c.Name] != nil {
			t.Fatalf("case %q twice", c.Name)
		}
		got[c.Name] = map[string]answer{}
		for _, goos := range systems {
			got[c.Name][goos] = convertCase(t, c, goos)
		}
	}
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	const file = "testdata/converted.json"
	if *update {
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var want map[string]map[string]answer
	readJSON(t, file, &want)
	if len(want) != len(got) {
		t.Errorf("%d cases, %d recorded", len(got), len(want))
	}
	for name := range got {
		for _, goos := range systems {
			g, _ := json.Marshal(got[name][goos])
			w, _ := json.Marshal(want[name][goos])
			if goField.ReplaceAllString(string(g), "") != goField.ReplaceAllString(string(w), "") {
				t.Errorf("%s on %s:\n got %s\nwant %s", name, goos, g, w)
			}
		}
	}
}

// Where Gouri answers other than Tauri does. Each entry is a promise of the public API, a limit
// of core.ParseConfig or a setting that only the gouri command reads.
var deliberate = []struct{ path, reason string }{
	{`app\.windows`, "without windows core makes one, Tauri makes none"},
	{`app\.windows\[\d+\]\.url`, "the page of the application keeps its address gouri://localhost/"},
	{`app\.windows\[\d+\]\.(width|height)`, "the default size is 1024 x 768"},
	{`app\.windows\[\d+\]\.title`, "the default title is the product name"},
	{`app\.windows\[\d+\]\.label`, "labels are trimmed, and the second window is window-1"},
	{`app\.windows\[\d+\]\.resizable`, "a configured window without the key is not resizable"},
	{`app\.windows\[\d+\]\.theme`, "a theme that is not known means the system theme, for Tauri light"},
	{`app\.windows\[\d+\]\.decorations`, "on Linux the title bar goes with hiddenTitle or a titleBarStyle"},
	{`app\.windows\[\d+\]\.backgroundColor`, "on Linux a transparent window has no background color"},
	{`version`, "the default version is 0.1.0, and any text is a version"},
	{`build\.frontendDist`, "the default directory is ./dist"},
}

// Cases that only one of the two takes, with a part of the message.
// A platform file matters on its system only.
var refusals = map[string]struct{ gouri, tauri string }{
	"platform file is not JSON":            {"gouri.macos.conf.json", "unable to parse JSON Tauri config file"},
	"platform file is a list":              {"cannot unmarshal array", "invalid type: integer"},
	"platform file removes the identifier": {"identifier is required", "missing field `identifier`"},
	"label with a space":                   {`window label "my window" must include only`, ""},
	"label with a dot":                     {`window label "a.b" must include only`, ""},
	"label twice":                          {`duplicate window label "a"`, ""},
	"short color with alpha":               {"", "Invalid hex color length"},
	"wrong color":                          {`backgroundColor "red"`, "Invalid hex color"},
	"unknown throttling":                   {`backgroundThrottling "never"`, "unknown variant `never`"},
	"negative width":                       {"width must be non-negative", ""},
	"width is text":                        {"cannot unmarshal string", "invalid type: string"},
	"wrong address":                        {`window "main": invalid URL "http://"`, ""},
	"wrong development address":            {"", "relative URL without a base"},
	"short version":                        {"", "must be a semver string"},
	"no product name":                      {"productName is required", ""},
	"no identifier":                        {"identifier is required", "missing field `identifier`"},
	"wrong identifier":                     {`identifier "org.example/demo"`, ""},
	"unknown key":                          {"unsupported key(s) app.windows[0].colour", "unknown field `colour`"},
	"key only Gouri has":                   {"", "unknown field `disableIpc`"},
}

type recording struct {
	Tauri    map[string]map[string]answer
	Accepted map[string]map[string]json.RawMessage
}

// TestConfigsLikeTauri compares the result of every case with what the published tauri-utils reads
// from the same files, platform files included.
func TestConfigsLikeTauri(t *testing.T) {
	var rec recording
	readJSON(t, "testdata/recording.json", &rec)
	used := map[string]bool{}
	for _, c := range cases(t) {
		for _, goos := range systems {
			own, tauri := convertCase(t, c, goos), rec.Tauri[c.Name][goos]
			if tauri.Config == nil && tauri.Error == "" {
				t.Fatalf("%s on %s is not recorded", c.Name, goos)
			}
			if own.Error != "" || tauri.Error != "" {
				want, known := refusals[c.Name]
				if !known || !refusedAs(own.Error, want.gouri) || !refusedAs(tauri.Error, want.tauri) {
					t.Errorf("%s on %s: Gouri %q, Tauri %q", c.Name, goos, own.Error, tauri.Error)
				}
				continue
			}
			for _, path := range differences("", own.Config, tauri.Config) {
				reason := ""
				for _, d := range deliberate {
					if regexp.MustCompile("^" + d.path + "$").MatchString(path) {
						reason = d.reason
						used[d.path] = true
					}
				}
				if reason == "" {
					t.Errorf("%s on %s: %s differs from Tauri", c.Name, goos, path)
				}
			}
		}
	}
	for _, d := range deliberate {
		if !used[d.path] {
			t.Errorf("no case shows the difference %s", d.path)
		}
	}
}

func refusedAs(message, part string) bool {
	if part == "" {
		return message == ""
	}
	return strings.Contains(message, part)
}

func differences(path string, a, b any) []string {
	// prune leaves out an object that has only defaults.
	if _, ok := a.(map[string]any); ok && b == nil {
		b = map[string]any{}
	} else if _, ok := b.(map[string]any); ok && a == nil {
		a = map[string]any{}
	}
	if x, ok := a.(map[string]any); ok {
		if y, ok := b.(map[string]any); ok {
			var out []string
			keys := map[string]bool{}
			for k := range x {
				keys[k] = true
			}
			for k := range y {
				keys[k] = true
			}
			for k := range keys {
				out = append(out, differences(strings.TrimPrefix(path+"."+k, "."), x[k], y[k])...)
			}
			return out
		}
	}
	if x, ok := a.([]any); ok {
		if y, ok := b.([]any); ok && len(x) == len(y) {
			var out []string
			for i := range x {
				out = append(out, differences(fmt.Sprintf("%s[%d]", path, i), x[i], y[i])...)
			}
			return out
		}
	}
	if reflect.DeepEqual(a, b) {
		return nil
	}
	return []string{path}
}

// TestTauriReadsConvertedConfigs says that the result means the same to the published crate.
func TestTauriReadsConvertedConfigs(t *testing.T) {
	var rec recording
	readJSON(t, "testdata/recording.json", &rec)
	n := 0
	for _, c := range cases(t) {
		for _, goos := range systems {
			if convertCase(t, c, goos).Config == nil {
				continue
			}
			n++
			got := string(rec.Accepted[c.Name][goos])
			if c.Name == "short version" {
				if !strings.Contains(got, "must be a semver string") {
					t.Errorf("%s on %s: %s", c.Name, goos, got)
				}
			} else if got != `"same"` {
				t.Errorf("%s on %s: %s", c.Name, goos, got)
			}
		}
	}
	if n < 90 {
		t.Errorf("only %d configurations", n)
	}
}

// Fields of core.Config that ConvertConfig leaves out, as only the gouri command reads them.
var notConverted = []string{
	"Build.RunnerDevFeatures", "Build.RunnerBaseDir", // CLI-only source path
	"Build.Features",             // selected during migration and compilation
	"Build.RemoveUnusedCommands", // tauri-utils emits false after the build has selected the commands
	"Build.TauriCLIVersion",      // selects the original installer format during packaging only
	"Build.CargoTrayIcon",        // Linux installer dependencies, not a request to create a tray
	"Build.CargoBinaryName",      // only the CLI chooses the executable, independently of the package
	"Bundle.Frameworks", "Bundle.CreateUpdaterArtifacts", "Bundle.ToolsBaseDir", "Bundle.ToolsTargetDir",
	"Bundle.IOS", "Bundle.Android", "Bundle.IOSPlistDir",
	"Bundle.MacOS.BaseInfoPlist",
	"Bundle.MacOS.InfoPlist.Path", "Bundle.MacOS.InfoPlist.Values", "Bundle.MacOS.Frameworks",
	"Bundle.MacOS.SigningIdentity", "Bundle.MacOS.Entitlements",
	"Bundle.PreserveResourceGlobPaths", // CLI restores Tauri list paths when copying rebased globs
	"Bundle.Linux.Deb.Depends", "Bundle.Linux.Deb.Recommends", "Bundle.Linux.Deb.Section", "Bundle.Linux.Deb.Priority",
	"Bundle.Linux.Deb.Provides", "Bundle.Linux.Deb.Conflicts", "Bundle.Linux.Deb.Replaces", "Bundle.Linux.Deb.Files",
	"Bundle.Linux.Deb.PreInstallScript", "Bundle.Linux.Deb.PostInstallScript", "Bundle.Linux.Deb.PreRemoveScript",
	"Bundle.Linux.Deb.PostRemoveScript", "Bundle.Linux.Deb.Changelog", "Bundle.Linux.Deb.DesktopTemplate",
	"Bundle.Linux.Deb.Compression.Type", "Bundle.Linux.Deb.Compression.Level",
	"Bundle.Linux.AppImage.BundleMediaFramework", "Bundle.Linux.AppImage.Files",
	"Bundle.Linux.Pacman.Pkgname", "Bundle.Linux.Pacman.Pkgrel", "Bundle.Linux.Pacman.Epoch", "Bundle.Linux.Pacman.Maintainer",
	"Bundle.Linux.Pacman.Depends", "Bundle.Linux.Pacman.Optdepends", "Bundle.Linux.Pacman.Provides", "Bundle.Linux.Pacman.Conflicts",
	"Bundle.Linux.Pacman.Replaces", "Bundle.Linux.Pacman.Files", "Bundle.Linux.Pacman.DesktopTemplate", "Bundle.Linux.Pacman.Install",
	"Bundle.Linux.Pacman.Changelog", "Bundle.Linux.Pacman.Source",
	"Bundle.Linux.Rpm.Depends", "Bundle.Linux.Rpm.Recommends", "Bundle.Linux.Rpm.Provides", "Bundle.Linux.Rpm.Conflicts",
	"Bundle.Linux.Rpm.Obsoletes", "Bundle.Linux.Rpm.Release", "Bundle.Linux.Rpm.Epoch", "Bundle.Linux.Rpm.Files",
	"Bundle.Linux.Rpm.DesktopTemplate", "Bundle.Linux.Rpm.PreInstallScript", "Bundle.Linux.Rpm.PostInstallScript", "Bundle.Linux.Rpm.PreRemoveScript",
	"Bundle.Linux.Rpm.PostRemoveScript", "Bundle.Linux.Rpm.Compression.Type", "Bundle.Linux.Rpm.Compression.Level",
	"Bundle.Windows.DigestAlgorithm", "Bundle.Windows.CertificateThumbprint", "Bundle.Windows.TimestampURL",
	"Bundle.Windows.TSP", "Bundle.Windows.SignCommand", "Bundle.Windows.SignCommandDir",
	"Bundle.Windows.Wix.Version", "Bundle.Windows.Wix.Language", "Bundle.Windows.Wix.Template", "Bundle.Windows.Wix.FragmentPaths", "Bundle.Windows.Wix.ComponentGroupRefs",
	"Bundle.Windows.Wix.ComponentRefs", "Bundle.Windows.Wix.FeatureGroupRefs", "Bundle.Windows.Wix.FeatureRefs", "Bundle.Windows.Wix.MergeRefs", "Bundle.Windows.Wix.EnableElevatedUpdateTask",
	"Bundle.Windows.Wix.BannerPath", "Bundle.Windows.Wix.DialogImagePath", "Bundle.Windows.Wix.FipsCompliant",
	"Bundle.Windows.Wix.UpgradeCode",
	"Bundle.Windows.NSIS.Template", "Bundle.Windows.NSIS.InstallerTarget", "Bundle.Windows.NSIS.HeaderImage",
	"Bundle.Windows.NSIS.SidebarImage", "Bundle.Windows.NSIS.InstallerIcon", "Bundle.Windows.NSIS.UninstallerIcon",
	"Bundle.Windows.NSIS.UninstallerHeaderImage", "Bundle.Windows.NSIS.InstallMode", "Bundle.Windows.NSIS.Languages",
	"Bundle.Windows.NSIS.CustomLanguageFiles", "Bundle.Windows.NSIS.DisplayLanguageSelector", "Bundle.Windows.NSIS.Compression",
	"Bundle.Windows.NSIS.StartMenuFolder", "Bundle.Windows.NSIS.InstallerHooks", "Bundle.Windows.NSIS.MinimumWebview2Version",
	"Build.BeforeBundleCommand.Wait", "Build.BeforeBuildCommand.Wait", // core.ParseConfig refuses it
}

// TestEveryFieldIsConverted changes one field of core.Config after the other. A new field fails
// here until it is converted or on the list above.
func TestEveryFieldIsConverted(t *testing.T) {
	base := func() core.Config {
		no := false
		return core.Config{
			ProductName: "p", Identifier: "i",
			Build: core.BuildConfig{TauriACL: &core.TauriACL{}, TauriFeatures: &core.TauriFeatures{}, FrontendDist: "d", BeforeDevCommand: &core.HookCommand{Script: "s"}, BeforeBuildCommand: &core.HookCommand{Script: "s"}, BeforeBundleCommand: &core.HookCommand{Script: "s"}},
			App: core.AppConfig{
				TrayIcon: &core.TrayIconConfig{},
				Windows:  []core.WindowOptions{{Label: "w", TrafficLightPosition: &core.Position{X: 1, Y: 1}}},
				Security: core.SecurityConfig{
					AssetProtocol:                        &core.AssetProtocolConfig{Scope: core.FsScopeConfig{RequireLiteralLeadingDot: &no}},
					DangerousDisableAssetCSPModification: &core.DisabledCSPModification{},
				},
			},
			Bundle: core.BundleConfig{
				Resources: core.BundleResources{{Source: "a"}},
				MacOS:     &core.MacOSBundleConfig{InfoPlist: &core.InfoPlistConfig{}},
				Linux:     &core.LinuxBundleConfig{Deb: &core.DebConfig{Compression: &core.DebCompression{}}, Rpm: &core.RpmConfig{Compression: &core.RpmCompression{}}, AppImage: &core.AppImageConfig{}, Pacman: &core.PacmanConfig{}},
				Windows:   &core.WindowsBundleConfig{Wix: &core.WixConfig{}, NSIS: &core.NSISConfig{}, WebviewInstallMode: &core.WebviewInstallMode{}},
			},
			Plugins: &core.PluginsConfig{Updater: &core.UpdaterPluginConfig{Windows: &core.UpdaterWindowsConfig{}}},
		}
	}
	// Values that mean something, where any text or number would be ignored.
	special := map[string]any{
		"Build.TauriConfigSource":                          json.RawMessage(`{"icon":["source.png"]}`),
		"Build.Runner":                                     json.RawMessage(`{"cmd":"custom","args":["abc"]}`),
		"App.Security.Pattern":                             json.RawMessage(`{"use":"isolation","options":{"dir":"guard"}}`),
		"App.Security.Isolation":                           &core.IsolationPage{HTML: []byte("guard")},
		"App.Security.Headers":                             json.RawMessage(`{"Tauri-Custom-Header":"example"}`),
		"App.AppDirectoriesOverride":                       json.RawMessage(`{"data":"$HOME/example"}`),
		"App.AndroidTauriProtocolHostname":                 pointer("app.example.com"),
		"Bundle.Active":                                    pointer(true),
		"Bundle.Targets":                                   core.BundleTargets{"deb"},
		"App.Windows[].WindowEffects":                      func() *json.RawMessage { v := json.RawMessage(`{"effects":["mica"]}`); return &v }(),
		"App.Windows[].WindowBehavior.PreventOverflow":     pointer(json.RawMessage(`true`)),
		"App.Windows[].WindowBehavior.DataStoreIdentifier": pointer(json.RawMessage(`[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15]`)),
		"App.Windows[].WindowBehavior.OnNewWindow":         pointer(json.RawMessage(`{"action":"allowDefault","urls":["https://example.org"]}`)),
		"App.Windows[].WindowBehavior.ProfileIdentifier":   pointer(json.RawMessage(`[255,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15]`)),
		"App.Windows[].WindowBehavior.ProxyURL":            pointer("http://localhost:8080"),
		"App.Windows[].WindowBehavior.ScrollBarStyle":      "fluentOverlay",
		"Build.TauriACL.TargetPlugins":                     map[string][]string{runtime.GOARCH: {"fs"}},
		"Build.TauriTargets":                               map[string]core.TauriTarget{runtime.GOARCH: {Features: core.TauriFeatures{ImagePNG: true}}},
		"App.DevDockIconData":                              []byte{3},
		"App.WindowIconData":                               []byte{2},
		"App.TrayIcon.IconData":                            []byte{1},
		"Build.DevURL":                                     "http://localhost:1", "App.Windows[].URL": "x.html", "App.Windows[].Theme": "dark",
		"App.Windows[].TitleBarStyle": "overlay", "App.Windows[].BackgroundColor": "#123456",
		"App.Windows[].BackgroundThrottling": "disabled",
		"Bundle.Windows.SignCommand":         json.RawMessage(`"example %1"`),
		"Bundle.IOS":                         json.RawMessage(`{"minimumSystemVersion":"16.0"}`),
		"Bundle.Android":                     json.RawMessage(`{"minSdkVersion":26}`),
		"Bundle.MacOS.DMG":                   json.RawMessage(`{"windowSize":{"width":800,"height":550}}`),
		"Bundle.FileAssociations":            json.RawMessage(`[{"ext":["txt"]}]`),
		"Bundle.Windows.WebviewInstallMode":  &core.WebviewInstallMode{Type: core.WebviewInstallFixedRuntime, Path: "runtime"},
		"Bundle.Windows.Wix.Language":        core.NewWixLanguage(core.WixLanguageEntry{Language: "ko-KR"}),
	}
	result := func(cfg core.Config) string {
		app, err := ConvertConfig(cfg, Settings{GOOS: "darwin"})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s %+v %q %v %+v %v %v %q", tauriutils.MarshalConfigJSON(app.Config), app.Package, app.TauriCrateVersion, app.TauriPluginVersions, app.features, app.DisableIPC, app.Assets != nil, app.DeclaredCommands) + fmt.Sprint(app.TauriACL, app.AppPermissions, app.InlinedPlugins, app.TauriDependencies, app.TauriConfigSource) + string(app.TrayIconData) + string(app.WindowIconData) + string(app.DevDockIconData) + fmt.Sprintf("%+v", app.Isolation)
	}
	before := result(base())

	var ignored []string
	n := 0
	var walk func(path string, at func(*core.Config) reflect.Value)
	walk = func(path string, at func(*core.Config) reflect.Value) {
		probe := base()
		v := at(&probe)
		_, one := special[path]
		switch {
		case one:
		case v.Kind() == reflect.Struct:
			for i := range v.NumField() {
				walk(strings.TrimPrefix(path+"."+v.Type().Field(i).Name, "."), func(c *core.Config) reflect.Value { return at(c).Field(i) })
			}
			return
		case v.Kind() == reflect.Pointer && v.Type().Elem().Kind() == reflect.Struct:
			walk(path, func(c *core.Config) reflect.Value { return at(c).Elem() })
			return
		case v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Struct:
			walk(path+"[]", func(c *core.Config) reflect.Value { return at(c).Index(0) })
			return
		}
		n++
		if s, ok := special[path]; ok {
			v.Set(reflect.ValueOf(s))
		} else {
			change(t, path, v)
		}
		if result(probe) == before {
			ignored = append(ignored, path)
		}
	}
	walk("", func(c *core.Config) reflect.Value { return reflect.ValueOf(c).Elem() })

	slices.Sort(ignored)
	want := slices.Sorted(slices.Values(notConverted))
	if !slices.Equal(ignored, want) {
		t.Errorf("ignored fields:\n got %q\nwant %q", ignored, want)
	}
	if n < 80 {
		t.Errorf("only %d fields", n)
	}
}

// change gives v another value.
func change(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		v.SetString(v.String() + "other")
	case reflect.Bool:
		v.SetBool(!v.Bool())
	case reflect.Int:
		v.SetInt(v.Int() + 7)
	case reflect.Uint8, reflect.Uint32:
		v.SetUint(v.Uint() + 1)
	case reflect.Float64:
		v.SetFloat(v.Float() + 0.5)
	case reflect.Pointer:
		if v.Type().Elem().Kind() != reflect.Bool {
			v.Set(reflect.New(v.Type().Elem()))
			return
		}
		b := v.IsNil() || !v.Elem().Bool()
		if v.IsNil() {
			b = false
		}
		v.Set(reflect.ValueOf(&b))
	case reflect.Slice:
		if v.Type().Elem() == reflect.TypeOf(json.RawMessage(nil)) {
			v.Set(reflect.Append(v, reflect.ValueOf(json.RawMessage(`"other"`))))
		} else {
			v.Set(reflect.Append(v, reflect.ValueOf("other")))
		}
	case reflect.Map:
		if v.Type().Elem().Kind() == reflect.Interface {
			v.Set(reflect.ValueOf(map[string]any{"other": 1}))
		} else if v.Type().Elem().Kind() == reflect.String {
			v.Set(reflect.ValueOf(map[string]string{"other": "1"}))
		} else {
			v.Set(reflect.ValueOf(map[string]json.RawMessage{"other": json.RawMessage(`1`)}))
		}
	case reflect.Interface:
		v.Set(reflect.ValueOf(fstest.MapFS{}))
	default:
		t.Fatalf("%s: no other value for %s", path, v.Type())
	}
}

// TestConfigMadeInCode has what core.ParseConfig never lets through. The current backends take it.
func TestConfigMadeInCode(t *testing.T) {
	app, err := ConvertConfig(core.Config{}, Settings{GOOS: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Config.App.Windows) != 0 || app.Config.ProductName != nil || app.Package.Version != "0.1.0" || app.Assets != nil {
		t.Errorf("empty configuration: %+v", app)
	}

	odd := core.WindowOptions{Width: -1, Height: -1, MinWidth: -1, MinHeight: -1, Theme: "blue", BackgroundColor: "red", BackgroundThrottling: "never", TitleBarStyle: "x"}
	w, err := ConvertWindow(nil, odd, Settings{GOOS: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := ConvertWindow(nil, core.WindowOptions{}, Settings{GOOS: "darwin"})
	if !reflect.DeepEqual(w, want) {
		t.Errorf("unknown values:\n got %+v\nwant %+v", w, want)
	}
	if c := w.Config; c.Label != "main" || c.Title != "Gouri" || c.Width != 1024 || c.Height != 768 || c.Resizable || !c.Visible {
		t.Errorf("defaults %+v", c)
	}

	named, err := ConvertWindow(&core.Config{ProductName: "Demo"}, core.WindowOptions{Title: " "}, Settings{})
	if err != nil || named.Config.Title != " " {
		t.Errorf("CreateWindow replaces only an empty title: %q %v", named.Config.Title, err)
	}
	_, err = ConvertConfig(core.Config{App: core.AppConfig{Windows: []core.WindowOptions{{}, {}}}}, Settings{})
	if err == nil || !strings.Contains(err.Error(), `duplicate window label "main"`) {
		t.Error("two windows without a label:", err)
	}

	app, err = ConvertConfig(core.Config{ProductName: "Demo", Identifier: " org.example.demo ", App: core.AppConfig{
		Windows:  []core.WindowOptions{{Theme: " DARK "}},
		Security: core.SecurityConfig{AssetProtocol: &core.AssetProtocolConfig{Scope: core.FsScopeConfig{Deny: []string{"secret"}}}},
	}}, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	c := app.Config
	if app.Package.CrateName != "Demo" || c.Identifier != "org.example.demo" || c.Build.FrontendDist.Directory != core.DefaultFrontendDist {
		t.Errorf("crate %q, identifier %q, frontend %+v", app.Package.CrateName, c.Identifier, c.Build.FrontendDist)
	}
	if w := c.App.Windows[0]; w.Title != "Demo" || w.Theme == nil || *w.Theme != tauriutils.ThemeDark {
		t.Errorf("title %q, theme %v", w.Title, w.Theme)
	}
	if deny := c.App.Security.AssetProtocol.Scope.Deny; !reflect.DeepEqual(deny, []string{"secret"}) {
		t.Errorf("a scope that only denies lost its paths: %q", deny)
	}

	bad := &core.PluginsConfig{Other: map[string]json.RawMessage{"own": json.RawMessage(`{`)}}
	if _, err := ConvertConfig(core.Config{Plugins: bad}, Settings{}); err == nil || !strings.Contains(err.Error(), "config: plugins:") {
		t.Error("broken plugin configuration:", err)
	}
}

func TestWindowLabel(t *testing.T) {
	for label, want := range map[string]string{"": "main", "  ": "main", " a ": "a", "창-1": "창-1", "ä/ٲ:_": "ä/ٲ:_"} {
		if w, err := ConvertWindow(nil, core.WindowOptions{Label: label}, Settings{}); err != nil || w.Config.Label != want {
			t.Errorf("%q gives %q, %v", label, w.Config.Label, err)
		}
	}
	for _, label := range []string{"a b", "a.b", "a\n b", "*", "a👍"} {
		_, err := ConvertConfig(core.Config{App: core.AppConfig{Windows: []core.WindowOptions{{Label: label}}}}, Settings{})
		var refused InvalidLabelError
		if !errors.As(err, &refused) || refused.Label != label || !strings.Contains(err.Error(), "alphanumeric") {
			t.Errorf("%q: %v", label, err)
		}
	}
}

func TestWindowSettings(t *testing.T) {
	for _, tc := range []struct{ own, app, want string }{{"", "", ""}, {" ", " App ", "App"}, {" Own ", "App", "Own"}} {
		w, err := ConvertWindow(nil, core.WindowOptions{UserAgent: tc.own}, Settings{UserAgent: tc.app})
		if got := w.Config.UserAgent; err != nil || (got == nil) != (tc.want == "") || got != nil && *got != tc.want {
			t.Errorf("%+v: %v %v", tc, got, err)
		}
	}
	for name, want := range map[string]string{"sidebar": "sidebar", " HudWindow ": "hudWindow", "under-window": "appearanceBased", "mica": "appearanceBased"} {
		for _, goos := range systems {
			w, err := ConvertWindow(nil, core.WindowOptions{Vibrancy: name}, Settings{GOOS: goos})
			if e := w.Config.WindowEffects; err != nil || (e != nil) != (goos == "darwin") || e != nil && (len(e.Effects) != 1 || string(e.Effects[0]) != want) {
				t.Errorf("vibrancy %q on %s: %+v %v", name, goos, e, err)
			}
		}
	}
	for goos, want := range map[string]bool{"darwin": true, "windows": true, "linux": false} {
		for _, o := range []core.WindowOptions{{HiddenTitle: true}, {TitleBarStyle: "overlay"}} {
			if w, err := ConvertWindow(nil, o, Settings{GOOS: goos}); err != nil || w.Config.Decorations != want {
				t.Errorf("%+v on %s: decorations %v, %v", o, goos, w.Config.Decorations, err)
			}
		}
	}
	w, err := ConvertWindow(nil, core.WindowOptions{DisableIPC: true}, Settings{})
	if err != nil || !w.DisableIPC {
		t.Error("DisableIPC lost", err)
	}
}

// TestConvertedConfigIsACopy changes the source afterwards.
func TestConvertedConfigIsACopy(t *testing.T) {
	dot := true
	cfg := core.Config{ProductName: "p",
		Build:   core.BuildConfig{FrontendDistFiles: []string{"a"}},
		App:     core.AppConfig{Security: core.SecurityConfig{AssetProtocol: &core.AssetProtocolConfig{Scope: core.FsScopeConfig{Allow: []string{"a"}, Deny: []string{"a"}, RequireLiteralLeadingDot: &dot}}}},
		Bundle:  core.BundleConfig{Icon: []string{"a"}, ExternalBin: []string{"a"}, Resources: core.BundleResources{{Source: "a"}}},
		Plugins: &core.PluginsConfig{Other: map[string]json.RawMessage{"own": json.RawMessage(`"a"`)}},
	}
	cfg.Build.TauriACL = &core.TauriACL{Plugins: []string{"fs"}, TargetPlugins: map[string][]string{"arm64": {"fs", "dialog"}}}
	cfg.App.Security.InlinedPlugins = map[string]json.RawMessage{"reader": json.RawMessage(`{}`)}
	cfg.Build.TauriPluginVersions = map[string]string{"fs": "2.4.5"}
	cfg.Build.TauriDependencies = map[string]string{"tauri-plugin-autostart/auto-launch": "0.6.0"}
	cfg.Build.TauriConfigSource = json.RawMessage(`{"icon":["original.png"]}`)
	app, err := ConvertConfig(cfg, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.App.Security.InlinedPlugins["reader"][0] = 'x'
	if app.InlinedPlugins["reader"] != "{}" {
		t.Fatal("inlined permissions share input bytes")
	}
	cfg.Build.TauriACL.Plugins[0] = "os"
	cfg.Build.TauriACL.TargetPlugins["arm64"][0] = "os"
	delete(cfg.Build.TauriACL.TargetPlugins, "arm64")
	if app.TauriACL == nil || app.TauriACL.Plugins[0] != "fs" || len(app.TauriACL.TargetPlugins["arm64"]) != 2 || app.TauriACL.TargetPlugins["arm64"][0] != "fs" {
		t.Fatal("converted permission manifests share storage with the input")
	}
	cfg.Build.TauriConfigSource[0] = 'x'
	if string(app.TauriConfigSource) != `{"icon":["original.png"]}` {
		t.Error("source config shares input bytes")
	}
	delete(cfg.Build.TauriDependencies, "tauri-plugin-autostart/auto-launch")
	if app.TauriDependencies["tauri-plugin-autostart/auto-launch"] != "0.6.0" {
		t.Fatal("plugin dependency changed with source")
	}
	cfg.Build.TauriPluginVersions["fs"] = "2.7.1"
	if app.TauriPluginVersions["fs"] != "2.4.5" {
		t.Error("plugin version changed with source")
	}
	before := tauriutils.MarshalConfigJSON(app.Config)
	scope := cfg.App.Security.AssetProtocol.Scope
	cfg.Build.FrontendDistFiles[0], scope.Allow[0], scope.Deny[0], dot = "b", "b", "b", false
	cfg.Bundle.Icon[0], cfg.Bundle.ExternalBin[0], cfg.Bundle.Resources[0].Source = "b", "b", "b"
	cfg.Plugins.Other["own"][1] = 'b'
	if after := tauriutils.MarshalConfigJSON(app.Config); after != before {
		t.Errorf("changed with its source:\n%s\n%s", before, after)
	}
}

func TestCargoPackageNameIsIndependentOfTheBinary(t *testing.T) {
	cfg, err := core.ParseConfig([]byte(`{"productName":"Desktop","identifier":"org.example.reader","mainBinaryName":"viewer","build":{"cargoPackageName":"reader","cargoBinaryName":"reader-cli"}}`))
	if err != nil {
		t.Fatal(err)
	}
	app, err := ConvertConfig(cfg, Settings{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if app.Package.Name != "Desktop" || app.Package.CrateName != "reader" || app.Config.MainBinaryName == nil || *app.Config.MainBinaryName != "viewer" {
		t.Fatalf("package %+v, binary %v", app.Package, app.Config.MainBinaryName)
	}
}

func TestPackageUsesCargoMetadata(t *testing.T) {
	for _, tt := range []struct {
		build                core.BuildConfig
		authors, description string
	}{
		{core.BuildConfig{CargoPackageName: "reader", CargoAuthors: []string{"A", "B"}, CargoDescription: "Original"}, "A:B", "Original"},
		{core.BuildConfig{CargoPackageName: "reader"}, "", ""},
		{core.BuildConfig{}, "Publisher", "Bundle"},
	} {
		app, err := ConvertConfig(core.Config{Build: tt.build, Bundle: core.BundleConfig{Publisher: "Publisher", ShortDescription: "Bundle"}}, Settings{})
		if err != nil {
			t.Fatal(err)
		}
		if app.Package.Authors != tt.authors || app.Package.Description != tt.description {
			t.Errorf("metadata %+v", app.Package)
		}
	}
}

func TestBundleActivationAndTargetList(t *testing.T) {
	cfg := core.Config{Bundle: core.BundleConfig{Active: pointer(true), Targets: core.BundleTargets{"deb", "dmg"}}}
	app, err := ConvertConfig(cfg, Settings{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	b := app.Config.Bundle
	if !b.Active || !slices.Equal(b.Targets.ToVec(), []tauriutils.BundleType{tauriutils.BundleTypeDeb, tauriutils.BundleTypeDmg}) {
		t.Fatalf("activation %v, targets %v", b.Active, b.Targets)
	}
}

func TestProductionFrontendURL(t *testing.T) {
	const prod = "http://127.0.0.1:18763/root/"
	const dev = "http://127.0.0.1:18764/dev/"
	cfg := core.Config{Build: core.BuildConfig{FrontendDist: prod, DevURL: dev}}
	cfg.App.UseTauriOrigin, cfg.App.TauriWindowDefaults = true, true
	cfg.App.Windows = []core.WindowOptions{{Label: "main", URL: "subdir/index.html?s=123#here"}}
	release, err := ConvertConfig(cfg, Settings{})
	if err != nil {
		t.Fatal(err)
	}
	d := release.Config.Build.FrontendDist
	if d == nil || d.Kind != tauriutils.FrontendDistURL || d.URL != prod || release.FrontendURL != prod || release.DevURL != "" {
		t.Fatalf("production URL = %+v (frontend %q, dev %q)", d, release.FrontendURL, release.DevURL)
	}
	// Tauri 2.12.7 resolves this path at window creation using the configured base.
	u := release.Config.App.Windows[0].URL
	if u.Kind != tauriutils.WebviewUrlApp || u.Value != cfg.App.Windows[0].URL {
		t.Fatalf("lost relative URL: %+v", u)
	}
	for _, s := range []Settings{{DevMode: true}, {EnvDev: "1"}, {EnvDevURL: dev}} {
		app, err := ConvertConfig(cfg, s)
		if err != nil {
			t.Fatal(err)
		}
		if got := app.Config.App.Windows[0].URL.Value; got != dev+cfg.App.Windows[0].URL || app.FrontendURL != "" || app.DevURL != dev {
			t.Errorf("dev window = %q, frontend %q, dev %q", got, app.FrontendURL, app.DevURL)
		}
	}
}

func TestWindowsWebviewInstallMode(t *testing.T) {
	for _, tc := range []struct {
		input core.WebviewInstallMode
		want  tauriutils.WebviewInstallMode
	}{
		{core.WebviewInstallMode{Type: "fixedRuntime", Path: "./tools/Runtime 123", Source: "../src-tauri/tools/Runtime 123"}, tauriutils.WebviewInstallMode{Type: "fixedRuntime", Path: "./tools/Runtime 123"}},
		{core.WebviewInstallMode{Type: "skip"}, tauriutils.WebviewInstallMode{Type: "skip"}},
		{core.WebviewInstallMode{Type: "embedBootstrapper"}, tauriutils.WebviewInstallMode{Type: "embedBootstrapper", Silent: true}},
		{core.WebviewInstallMode{Type: "downloadBootstrapper", Silent: pointer(false)}, tauriutils.WebviewInstallMode{Type: "downloadBootstrapper"}},
		{core.WebviewInstallMode{Type: "offlineInstaller", Silent: pointer(true)}, tauriutils.WebviewInstallMode{Type: "offlineInstaller", Silent: true}},
	} {
		cfg := core.BundleConfig{Windows: &core.WindowsBundleConfig{WebviewInstallMode: &tc.input}}
		if got := convertBundle(cfg).Windows.WebviewInstallMode; got != tc.want {
			t.Errorf("got %+v, want %+v", got, tc.want)
		}
	}
}

func TestCargoPluginFeatures(t *testing.T) {
	for _, tt := range []struct {
		name                           string
		imported, tray, icon, disabled bool
	}{
		{"native", false, false, false, false},
		{"plain", true, false, false, true},
		{"feature", true, true, false, false},
		{"configured", true, false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var cfg core.Config
			if tt.imported {
				cfg.Build.TauriFeatures = &core.TauriFeatures{ImagePNG: true, Devtools: true}
			}
			cfg.Build.CargoTrayIcon = tt.tray
			if tt.icon {
				cfg.App.TrayIcon = &core.TrayIconConfig{}
			}
			app, err := ConvertConfig(cfg, Settings{GOOS: "linux"})
			if err != nil {
				t.Fatal(err)
			}
			if tt.imported {
				*cfg.Build.TauriFeatures = core.TauriFeatures{}
			}
			f := app.features
			if f.source != tt.imported || f.disableTray != tt.disabled || f.Devtools != tt.imported || f.ImagePNG != tt.imported || f.ImageICO {
				t.Errorf("converted features %+v", f)
			}
		})
	}
}
