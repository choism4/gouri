package migrate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

func TestTauriStartupWindows(t *testing.T) {
	for _, tc := range []struct {
		app     string
		total   int
		startup string
	}{
		{`{}`, 0, ""}, {`{"windows":[]}`, 0, ""},
		{`{"windows":[{"label":"defer","create":false},{"label":"start"},{"label":"hidden","visible":false,"create":true}]}`, 3, "start hidden "},
	} {
		_, b, _, err := TranslateConfigBytesWithJSON([]byte(`{"identifier":"com.example.test","app":`+tc.app+`}`), "Demo")
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := core.ParseConfig(b)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "darwin"})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		for _, w := range app.Config.App.Windows {
			if w.Create {
				got += w.Label + " "
			}
		}
		if got != tc.startup || len(app.Config.App.Windows) != tc.total {
			t.Errorf("%s: startup %q, %d declarations", tc.app, got, len(app.Config.App.Windows))
		}
	}
	cfg, err := core.ParseConfig([]byte(`{"productName":"Demo","identifier":"com.example.native","app":{"windows":[]}}`))
	if err != nil || len(cfg.App.Windows) != 1 {
		t.Fatal("native default window changed", err)
	}
}

func TestSharedAndroidProtocolHostname(t *testing.T) {
	const host = "app.example.com"
	for _, key := range []string{"androidTauriProtocolHostname", "android-tauri-protocol-hostname"} {
		src := `{"identifier":"org.example.app","app":{"` + key + `":"` + host + `","windows":[{"label":"main"}]}}`
		_, data, warnings, err := TranslateConfigBytesWithJSON([]byte(src), "app")
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range warnings {
			if strings.Contains(w, key) || strings.Contains(w, "androidTauriProtocolHostname") {
				t.Fatal(w)
			}
		}
		cfg, err := core.ParseConfig(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, os := range []string{"darwin", "windows", "linux"} {
			app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: os})
			if err != nil {
				t.Fatal(err)
			}
			if v := app.Config.App.AndroidTauriProtocolHostname; v == nil || *v != host {
				t.Errorf("%s lost %s", os, key)
			}
		}
		bad := strings.Replace(src, host, "https://App.Example.com/path", 1)
		if _, _, err = TranslateConfigBytes([]byte(bad), "app"); err == nil || !strings.Contains(err.Error(), "Use `app.example.com` instead") {
			t.Errorf("%s invalid hostname: %v", key, err)
		}
	}
}

func TestStartupPlatformSettings(t *testing.T) {
	const src = `{"identifier":"org.example.app","mainBinaryName":"App-Desktop","app":{"enableGTKAppId":true,"windows":[{"windowEffects":{"effects":["fullScreenUI","mica","tabbed","blur","acrylic"],"state":"active"}}]}}`
	_, b, warnings, err := TranslateConfigBytesWithJSON([]byte(src), "app")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, os := range []string{"darwin", "windows", "linux"} {
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: os})
		if err != nil {
			t.Fatal(err)
		}
		effects := app.Config.App.Windows[0].WindowEffects
		if !app.Config.App.EnableGTKAppID || cfg.MainBinaryName != "App-Desktop" || effects == nil || len(effects.Effects) != 5 || effects.Effects[0] != "fullScreenUI" || effects.Effects[1] != "mica" || effects.State == nil || *effects.State != "active" {
			t.Errorf("%s: binary %q, GTK %t, effects %+v, warnings %v", os, cfg.MainBinaryName, app.Config.App.EnableGTKAppID, effects, warnings)
		}
	}
}

func TestTauriTitlesOnLinux(t *testing.T) {
	const src = `{"identifier":"org.example.test","app":{"windows":[{"title":"","titleBarStyle":"Overlay"},{"label":"second"},{"label":"third","title":"  "}]}}`
	_, b, _, err := TranslateConfigBytesWithJSON([]byte(src), "Demo")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"", "Tauri App", "  "} {
		w := app.Config.App.Windows[i]
		if w.Title != title || !w.Decorations {
			t.Errorf("window %d title %q, decorations %t", i, w.Title, w.Decorations)
		}
	}
}

func TestTauriDevelopmentCSP(t *testing.T) {
	const src = `{"identifier":"org.example.app","app":{"security":{"csp":"img-src 'self'","devCsp":{"img-src":["'self'","data:"]}}}}`
	_, b, warnings, err := TranslateConfigBytesWithJSON([]byte(src), "app")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, dev := range []bool{true, false} {
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux", DevMode: dev})
		if err != nil {
			t.Fatal(err)
		}
		sec := app.Config.App.Security
		if sec.DevCsp == nil || sec.Csp == nil || strings.Contains(sec.Csp.Policy, "data:") != dev {
			t.Errorf("dev=%v: %v, %v, warnings %v", dev, sec.Csp, sec.DevCsp, warnings)
		}
	}
}

func TestTauriWindowPlatformValues(t *testing.T) {
	const input = `{"productName":"Demo","identifier":"com.example.test","version":"1.0.0","app":{"windows":[{"width":-5.5,"height":-2,"minWidth":-1.5,"minHeight":-3,"transparent":true,"backgroundColor":"#12345678"}]}}`
	if _, err := core.ParseConfig([]byte(input)); err == nil || !strings.Contains(err.Error(), "non-negative") {
		t.Fatalf("native size validation: %v", err)
	}
	_, b, _, err := TranslateConfigBytesWithJSON([]byte(input), "Demo")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "darwin", "windows"} {
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: platform})
		if err != nil {
			t.Fatal(err)
		}
		w := app.Config.App.Windows[0]
		if w.Width != -5.5 || w.Height != -2 || w.MinWidth == nil || *w.MinWidth != -1.5 || w.MinHeight == nil || *w.MinHeight != -3 {
			t.Errorf("%s: changed logical dimensions: %s", platform, b)
		}
		if c := w.BackgroundColor; !w.Transparent || c == nil || c.R != 0x12 || c.G != 0x34 || c.B != 0x56 || c.A != 0x78 {
			t.Errorf("%s: transparent=%v background=%v", platform, w.Transparent, c)
		}
	}
}

func TestTauriStartupLabels(t *testing.T) {
	translate := func(windows string) ([]tauriutils.WindowConfig, error) {
		_, b, _, err := TranslateConfigBytesWithJSON([]byte(`{"identifier":"com.example.labels","app":{"windows":`+windows+`}}`), "Demo")
		if err != nil {
			return nil, err
		}
		cfg, err := core.ParseConfig(b)
		if err != nil {
			return nil, err
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux"})
		if err != nil {
			return nil, err
		}
		return app.Config.App.Windows, nil
	}
	windows, err := translate(`[{},{"label":""}]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(windows) != 2 || windows[0].Label != "main" || windows[1].Label != "" {
		t.Fatalf("lost omitted vs explicit empty label: %+v", windows)
	}
	for src, want := range map[string]string{
		`[{"label":" "}]`:       `window label " "`,
		`[{"label":"second "}]`: `window label "second "`,
		`[{},{}]`:               `duplicate window label "main"`,
	} {
		if _, err := translate(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}

func TestDeferredTauriWindowsDoNotReserveLabels(t *testing.T) {
	const src = `{"identifier":"org.example.deferred","app":{"windows":[{"create":false,"useHttpsScheme":true},{},{"label":"other ","create":false},{"create":false}]}}`
	_, b, _, err := TranslateConfigBytesWithJSON([]byte(src), "Demo")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	settings := desktopadapter.Settings{GOOS: "windows"}
	app, err := desktopadapter.ConvertConfig(cfg, settings)
	if err != nil {
		t.Fatal(err)
	}
	windows := app.Config.App.Windows
	if len(windows) != 4 || windows[0].Create || !windows[0].UseHTTPSScheme || !windows[1].Create || windows[2].Label != "other " || windows[3].Create || app.WindowHTTPS["main"] {
		t.Fatalf("deferred windows changed startup settings: %s", b)
	}
	if _, err := desktopadapter.ConvertWindow(&cfg, cfg.App.Windows[2], settings); err == nil {
		t.Fatal("a deferred declaration still needs a valid label when opened")
	}
}

func TestTauriWindowPathsUseExactIndexMatch(t *testing.T) {
	const src = `{"identifier":"org.example.paths","build":{"devUrl":"http://localhost:1430/root/?dev#here"},"app":{"windows":[{},{"label":"blank","url":""},{"label":"padded","url":" index.html "},{"label":"query","url":"index.html?x#y"}]}}`
	_, b, _, err := TranslateConfigBytesWithJSON([]byte(src), "Demo")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.ParseConfig(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dev   bool
		paths []string
	}{
		{false, []string{"index.html", "", " index.html ", "index.html?x#y"}},
		{true, []string{"http://localhost:1430/root/?dev#here", "http://localhost:1430/root/?dev", "http://localhost:1430/root/index.html", "http://localhost:1430/root/index.html?x#y"}},
	} {
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux", DevMode: tc.dev})
		if err != nil {
			t.Fatal(err)
		}
		for i, path := range tc.paths {
			if u := app.Config.App.Windows[i].URL; u.Value != path {
				t.Errorf("dev=%t window %d: got %q, want %q", tc.dev, i, u.Value, path)
			}
		}
	}
}

func TestStartupWindowUsesLockedUtils(t *testing.T) {
	const legacy = `{"create":false,"background-color":"+1+2+3","window-effects":{"effects":["blur"],"color":"+4+5+6+7","radius":2.25}}`
	for _, tc := range []struct{ utils, raw, want string }{
		{"2.10.2", legacy, ""},
		{"2.10.3", legacy, "Invalid hex color"},
		{"2.10.2", `{"backgroundColor":" fff "}`, "Invalid hex color length"},
		{"2.10.3", `{"backgroundColor":" fff "}`, ""},
		{"2.10.2", `{"on-new-window":{"action":"deny"}}`, "unknown field `onNewWindow`"},
	} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "tauri.conf.json"), `{"identifier":"com.example.app","app":{"windows":[`+tc.raw+`]}}`)
		writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name="viewer"
version="1.0.0"
[dependencies]
tauri="2"
`)
		writeFile(t, filepath.Join(dir, "Cargo.lock"), `version=4
[[package]]
name="viewer"
version="1.0.0"
dependencies=["tauri"]
[[package]]
name="tauri"
version="2.12.0"
dependencies=["tauri-utils `+tc.utils+`"]
[[package]]
name="tauri-utils"
version="2.11.0"
[[package]]
name="tauri-utils"
version="`+tc.utils+`"
`)
		_, b, _, err := TranslateConfigWithJSON(dir)
		if tc.want != "" {
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("tauri-utils %s %s: got %v, want %s", tc.utils, tc.raw, err, tc.want)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := core.ParseConfig(b)
		if err != nil {
			t.Fatal(err)
		}
		app, err := desktopadapter.ConvertConfig(cfg, desktopadapter.Settings{GOOS: "linux"})
		if err != nil {
			t.Fatal(err)
		}
		w := app.Config.App.Windows[0]
		if tc.raw == legacy {
			e := w.WindowEffects
			if w.Create || w.BackgroundColor == nil || *w.BackgroundColor != (tauriutils.Color{R: 1, G: 2, B: 3, A: 255}) ||
				e == nil || e.Radius == nil || *e.Radius != 2.25 || len(e.Effects) != 1 || e.Effects[0] != tauriutils.WindowEffectBlur ||
				e.Color == nil || *e.Color != (tauriutils.Color{R: 4, G: 5, B: 6, A: 7}) {
				t.Fatalf("legacy configuration lost after migration: %+v", w)
			}
		} else if w.BackgroundColor == nil || *w.BackgroundColor != (tauriutils.Color{R: 255, G: 255, B: 255, A: 255}) {
			t.Errorf("trimmed #fff: %+v", w.BackgroundColor)
		}
	}
}
