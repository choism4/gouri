package migrate

import (
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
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
