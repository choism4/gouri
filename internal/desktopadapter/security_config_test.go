package desktopadapter

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/buildmode"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func newSecurityTestApp(t *testing.T, pol *ipc.IPCPolicy, s Settings) (*App, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	app := &App{
		opts: Options{
			Settings: s,
			Logger:   slog.New(slog.NewTextHandler(&buf, nil)),
			Policy:   pol,
		},
	}
	return app, &buf
}

// Mirrors pkg/runtime/darwin/policy_routes_test.go: TestConfigurationWithAnUnusedCapabilityList.
func TestAdapterConfigurationWithAnUnusedCapabilityList(t *testing.T) {
	files := fstest.MapFS{
		"main.json": {Data: []byte(`{"identifier":"main","windows":["main"],"permissions":["fs:allow-remove"]}`)},
	}
	unrelated, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sec  core.SecurityConfig
	}{
		{"capabilities", core.SecurityConfig{Capabilities: []json.RawMessage{json.RawMessage(`"main"`)}}},
		{"declaredCommands", core.SecurityConfig{DeclaredCommands: []string{"own_cmd"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := core.Config{App: core.AppConfig{Security: tc.sec}}
			aNoPol, logNoPol := newSecurityTestApp(t, nil, Settings{GOOS: "darwin"})
			if err := aNoPol.Configure(cfg); err != nil || !strings.Contains(logNoPol.String(), "security_config_not_applied") {
				t.Errorf("no policy: err=%v log=%s", err, logNoPol.String())
			}

			aUnrelated, _ := newSecurityTestApp(t, unrelated, Settings{GOOS: "darwin"})
			if err := aUnrelated.Configure(cfg); err == nil {
				t.Error("a policy that ignores app.security was accepted")
			}

			loaded, err := ipc.LoadCapabilities(files, ".", tc.sec)
			if err != nil {
				t.Fatal(err)
			}
			aLoaded, _ := newSecurityTestApp(t, loaded, Settings{GOOS: "darwin"})
			if err := aLoaded.Configure(cfg); err != nil {
				t.Errorf("a policy built from LoadCapabilities was refused: %v", err)
			}

			aAllowAll, _ := newSecurityTestApp(t, ipc.AllowAll(), Settings{GOOS: "darwin"})
			if err := aAllowAll.Configure(cfg); err != nil {
				t.Errorf("AllowAll was refused: %v", err)
			}
		})
	}
}

func TestAdapterCapabilitiesAndDeclaredCommandsConverted(t *testing.T) {
	cfg := core.Config{
		App: core.AppConfig{
			Security: core.SecurityConfig{
				Capabilities: []json.RawMessage{
					json.RawMessage(`"main"`),
					json.RawMessage(`{"identifier":"inline","windows":["main"],"permissions":["core:default"]}`),
				},
				DeclaredCommands: []string{"save_doc"},
			},
		},
	}
	app, err := ConvertConfig(cfg, Settings{GOOS: "darwin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(app.Config.App.Security.Capabilities) != 2 {
		t.Fatalf("capabilities count = %d, want 2", len(app.Config.App.Security.Capabilities))
	}
	if app.Config.App.Security.Capabilities[0].Reference != "main" || !app.Config.App.Security.Capabilities[1].IsInlined {
		t.Fatalf("unexpected converted capabilities: %+v", app.Config.App.Security.Capabilities)
	}
	if len(app.DeclaredCommands) != 1 || app.DeclaredCommands[0] != "save_doc" {
		t.Fatalf("declaredCommands = %v, want [save_doc]", app.DeclaredCommands)
	}
	if refused := lateRefusals(app, Application{Config: app.Config, DeclaredCommands: []string{"other"}}, Settings{}); len(refused) != 1 || refused[0] != "app.security" {
		t.Fatalf("lateRefusals(declaredCommands) = %v, want [app.security]", refused)
	}

	bad := core.Config{App: core.AppConfig{Security: core.SecurityConfig{Capabilities: []json.RawMessage{json.RawMessage(`123`)}}}}
	if _, err := ConvertConfig(bad, Settings{GOOS: "darwin"}); err == nil {
		t.Error("invalid capability entry was accepted")
	}
}

// Mirrors the production-mark checks of pkg/runtime/darwin/policy_routes_test.go:
// TestDevelopmentServerIsOwnOnlyDuringDevelopment.
func TestAdapterProductionMarkIgnoresDevSignals(t *testing.T) {
	cfg := core.Config{Build: core.BuildConfig{DevURL: "http://192.168.0.10:1420"}}
	devSettings := Settings{GOOS: "darwin", DevMode: true, EnvDev: "1", EnvDevURL: "http://localhost:5173"}

	devApp, err := ConvertConfig(cfg, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if devApp.DevURL != "http://localhost:5173" {
		t.Fatalf("unmarked build DevURL = %q, want http://localhost:5173", devApp.DevURL)
	}

	defer buildmode.SetProductionForTest(true)()
	prodApp, err := ConvertConfig(cfg, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if prodApp.DevURL != "" {
		t.Fatalf("production build DevURL = %q, want empty", prodApp.DevURL)
	}
	if (Settings{DevMode: true, EnvDev: "1"}).readsDevURL() {
		t.Error("production build readsDevURL() = true")
	}
	win, err := ConvertWindow(&cfg, core.WindowOptions{}, devSettings)
	if err != nil {
		t.Fatal(err)
	}
	if win.Config.URL.Kind != tauriutils.WebviewUrlCustomProtocol || win.Config.URL.Value != appBaseURL {
		t.Fatalf("production build opened %+v, want %s", win.Config.URL, appBaseURL)
	}
}
