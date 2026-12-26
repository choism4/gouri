package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/migrate"
)

// InitReport describes the files scaffolded by `gouri init`.
type InitReport struct {
	AppName      string   `json:"appName"`
	Dir          string   `json:"dir"`
	Identifier   string   `json:"identifier"`
	GouriReplace string   `json:"gouriReplace,omitempty"`
	FilesWritten []string `json:"filesWritten"`
}

// RunInit executes the `gouri init` subcommand.
func RunInit(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)

	dir := fs.String("dir", "", "Target directory to scaffold (defaults to ./<app-name>)")
	identifier := fs.String("identifier", "", "Bundle identifier (defaults to io.github.choism4.gouri.<app-name>)")
	gouriReplace := fs.String("gouri-replace", "", "Local path to gouri repository for replace directive in go.mod (overrides GOURI_REPO_PATH and built-in default)")
	jsonOut := fs.Bool("json", false, "Emit structured JSON summary to stdout")

	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: gouri init <app-name> [--dir <path>] [--identifier <bundle-id>] [--gouri-replace <local-path>] [--json]")
		fs.PrintDefaults()
	}

	reordered := reorderFlagsFirst(args, map[string]bool{
		"dir":           true,
		"identifier":    true,
		"gouri-replace": true,
	})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	positional := fs.Args()
	if len(positional) == 0 {
		fs.Usage()
		return fmt.Errorf("missing <app-name>")
	}
	if len(positional) > 1 {
		return fmt.Errorf("unexpected extra arguments: %s", strings.Join(positional[1:], " "))
	}

	appName := strings.TrimSpace(positional[0])
	if appName == "" {
		return fmt.Errorf("app-name must not be empty")
	}

	targetDir := strings.TrimSpace(*dir)
	if targetDir == "" {
		targetDir = appName
	}
	absDir, err := filepath.Abs(targetDir)
	if err != nil {
		return fmt.Errorf("resolve target dir: %w", err)
	}

	bundleID := strings.TrimSpace(*identifier)
	if bundleID == "" {
		bundleID = "io.github.choism4.gouri." + sanitizeIdentifierPart(appName)
	}

	replaceAbs, err := resolveGouriRepoReplace(*gouriReplace)
	if err != nil {
		return err
	}

	written, err := scaffoldProject(absDir, appName, bundleID, replaceAbs)
	if err != nil {
		return err
	}

	report := InitReport{
		AppName:      appName,
		Dir:          absDir,
		Identifier:   bundleID,
		GouriReplace: replaceAbs,
		FilesWritten: written,
	}

	if *jsonOut {
		return encodeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Initialized Gouri app %q\n", report.AppName)
	fmt.Fprintf(stdout, "  Directory:  %s\n", report.Dir)
	fmt.Fprintf(stdout, "  Identifier: %s\n", report.Identifier)
	if report.GouriReplace != "" {
		fmt.Fprintf(stdout, "  Replace:    %s\n", report.GouriReplace)
	}
	fmt.Fprintln(stdout, "  Files:")
	for _, f := range report.FilesWritten {
		fmt.Fprintf(stdout, "    - %s\n", f)
	}
	maybePrintStarHint(stdout, *jsonOut)
	return nil
}

func scaffoldProject(dir, appName, identifier, gouriReplace string) ([]string, error) {
	for _, sub := range []string{"dist", "capabilities"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create project directories: %w", err)
		}
	}

	modName := sanitizeModuleName(appName)
	goMod := renderInitGoMod(modName, gouriReplace)
	confJSON, err := renderInitConfig(appName, identifier)
	if err != nil {
		return nil, err
	}

	files := []struct {
		rel     string
		content string
	}{
		{"go.mod", goMod},
		{"gouri.conf.json", confJSON},
		{filepath.Join("capabilities", "default.json"), initCapability},
		{"main.go", renderInitMainGo()},
		{filepath.Join("dist", "index.html"), renderInitIndexHTML(appName)},
		{filepath.Join("dist", "app.js"), renderInitAppJS()},
	}

	var written []string
	for _, f := range files {
		fullPath := filepath.Join(dir, f.rel)
		if err := os.WriteFile(fullPath, []byte(f.content), 0o644); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.rel, err)
		}
		written = append(written, fullPath)
	}

	if gouriReplace != "" {
		srcSum := filepath.Join(gouriReplace, "go.sum")
		if sumBytes, err := os.ReadFile(srcSum); err == nil {
			dstSum := filepath.Join(dir, "go.sum")
			if err := os.WriteFile(dstSum, sumBytes, 0o644); err != nil {
				return nil, fmt.Errorf("write go.sum: %w", err)
			}
			written = append(written, dstSum)
		}
	}

	return written, nil
}

// gouriRequires is what go.mod of Gouri requires. An application lists it too, or go build asks for go mod tidy.
var gouriRequires = []string{"github.com/ebitengine/purego v0.11.3", "golang.org/x/net v0.58.0"}

func renderInitGoMod(moduleName, gouriReplace string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "module %s\n\n", moduleName)
	b.WriteString("go 1.25.0\n\n")
	b.WriteString("require (\n")
	fmt.Fprintf(&b, "\tgithub.com/choism4/gouri %s\n", migrate.DefaultGouriModuleVersion)
	indirects := readIndirectRequires(gouriReplace)
	if len(indirects) == 0 {
		indirects = gouriRequires
	}
	for _, dep := range indirects {
		fmt.Fprintf(&b, "\t%s // indirect\n", dep)
	}
	b.WriteString(")\n")
	if gouriReplace != "" {
		fmt.Fprintf(&b, "\nreplace github.com/choism4/gouri => %s\n", gouriReplace)
	}
	return b.String()
}

func readIndirectRequires(gouriReplace string) []string {
	if gouriReplace == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(gouriReplace, "go.mod"))
	if err != nil {
		return nil
	}
	var deps []string
	inBlock := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if line == "require (" {
			inBlock = true
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			deps = append(deps, line)
			continue
		}
		if strings.HasPrefix(line, "require ") && !strings.Contains(line, "(") {
			deps = append(deps, strings.TrimSpace(strings.TrimPrefix(line, "require ")))
		}
	}
	return deps
}

func renderInitConfig(appName, identifier string) (string, error) {
	cfg := core.Config{
		Schema:      "https://gouri.dev/schema/v1.json",
		ProductName: appName,
		Version:     core.DefaultVersion,
		Identifier:  identifier,
		Build: core.BuildConfig{
			FrontendDist: "./dist",
		},
		App: core.AppConfig{
			Windows: []core.WindowOptions{
				{
					Label:     core.DefaultWindowLabel,
					Title:     appName,
					Width:     800,
					Height:    600,
					Resizable: true,
				},
			},
			Security: core.SecurityConfig{
				CSP: "default-src 'self' gouri: 'unsafe-inline'; connect-src 'self' gouri: ipc: http://ipc.localhost",
			},
		},
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal gouri.conf.json: %w", err)
	}
	return string(data) + "\n", nil
}

// initCapability is the capability of a new project: the window may use the
// core commands. Plugins are added here by the developer.
const initCapability = `{
  "identifier": "default",
  "description": "What the page in the main window may call",
  "windows": ["main"],
  "permissions": [
    "core:default"
  ]
}
`

func renderInitMainGo() string {
	return `package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

//go:embed all:dist
var embeddedDist embed.FS

// gouri.conf.json plus optional gouri.<platform>.conf.json overlays (RFC 7396 merge patches).
//go:embed gouri*.conf.json
var configFS embed.FS

// Capability files say which core and plugin commands a window may call.
// Without one they are all refused.
//
//go:embed all:capabilities
var embeddedCapabilities embed.FS

type PingArgs struct {
	Msg string ` + "`json:\"msg\"`" + `
}

type SmokeReport struct {
	OK   bool   ` + "`json:\"ok\"`" + `
	Pong string ` + "`json:\"pong\"`" + `
}

type AppAPI struct {
	app       core.App
	logger    *slog.Logger
	smokeMode bool
	passed    *atomic.Bool
}

func (api *AppAPI) Ping(_ context.Context, args PingArgs) string {
	return "pong: " + args.Msg
}

func (api *AppAPI) ReportSmoke(_ context.Context, args SmokeReport) map[string]any {
	if api.smokeMode {
		ok := args.OK && args.Pong == "pong: hello"
		api.passed.Store(ok)
		if ok {
			payload, _ := json.Marshal(map[string]any{
				"event": "smoke.pass",
				"pong":  args.Pong,
			})
			fmt.Fprintln(os.Stderr, string(payload))
		} else {
			api.logger.Error("smoke_failed", "ok", args.OK, "pong", args.Pong)
		}
		api.app.Quit()
	}
	return map[string]any{"recorded": true}
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	smokeFlag := flag.Bool("smoke-test", false, "Run headless IPC roundtrip verification and exit")
	flag.Parse()

	smokeMode := *smokeFlag || isEnvTruthy(os.Getenv("GOURI_SMOKE_TEST"))
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	cfg, err := core.ParseConfigFS(configFS, runtime.GOOS)
	if err != nil {
		logger.Error("parse_config_failed", "error", err.Error())
		os.Exit(1)
	}
	// gouri dev sets GOURI_DEV and GOURI_DEV_URL. A program made by gouri build
	// ignores both.
	if devURL := strings.TrimSpace(os.Getenv("GOURI_DEV_URL")); devURL != "" && gourirt.IsDevelopment() {
		cfg.Build.DevURL = devURL
	}
	devMode := !smokeMode && gourirt.IsDevelopment() && strings.TrimSpace(cfg.Build.DevURL) != ""

	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		logger.Error("sub_dist_failed", "error", err.Error())
		os.Exit(1)
	}
	cfg.Assets = distFS

	router := ipc.NewRouter()
	binaries := ipc.NewBinaryRegistry()

	ipcPolicy, err := ipc.LoadCapabilities(embeddedCapabilities, "capabilities", cfg.App.Security)
	if err != nil {
		logger.Error("capabilities_invalid", "error", err.Error())
		os.Exit(1)
	}
	router.SetPolicy(ipcPolicy)

	protoRouter, err := protocol.NewFromConfig(cfg, devMode, binaries)
	if err != nil {
		logger.Error("protocol_router_failed", "error", err.Error())
		os.Exit(1)
	}

	opts := []gourirt.AppOption{
		gourirt.WithLogger(logger),
		gourirt.WithIPCPolicy(ipcPolicy),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJSContext(ctx, resp)
		}),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			return resp.StatusCode, resp.Headers, resp.Data
		}),
	}
	// Tauri adds its default menu only on macOS (the app menu every Mac app
	// has); Linux and Windows windows get a menu bar only when the app sets one.
	if runtime.GOOS == "darwin" {
		opts = append(opts, gourirt.WithMenu(core.DefaultMenu(cfg.ProductName)))
	}
	if smokeMode {
		timeout := 5 * time.Second
		if raw := strings.TrimSpace(os.Getenv("GOURI_SMOKE_TIMEOUT")); raw != "" {
			if d, pErr := time.ParseDuration(raw); pErr == nil && d > 0 {
				timeout = d
			}
		}
		opts = append(opts, gourirt.WithSmokeTest(timeout))
	} else if devMode {
		opts = append(opts, gourirt.WithDevMode(true))
	}

	app, err := gourirt.NewApp(opts...)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		os.Exit(1)
	}
	windowController, _ := app.(plugin.WindowController)
	if err := plugin.RegisterAllOnRouter(
		router,
		plugin.WithAppConfig(cfg),
		plugin.WithWindowController(windowController),
		plugin.WithAllowedDirs(os.TempDir()),
	); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		os.Exit(1)
	}

	var passed atomic.Bool
	if err := router.BindStruct(&AppAPI{
		app:       app,
		logger:    logger,
		smokeMode: smokeMode,
		passed:    &passed,
	}); err != nil {
		logger.Error("bind_struct_failed", "error", err.Error())
		os.Exit(1)
	}

	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		os.Exit(1)
	}
	if smokeMode && !passed.Load() {
		logger.Error("smoke_not_verified")
		os.Exit(1)
	}
}

func isEnvTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
`
}

func renderInitIndexHTML(appName string) string {
	safeName := html.EscapeString(appName)
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>%s</title>
  <style>
    body {
      margin: 0;
      min-height: 100vh;
      display: grid;
      place-items: center;
      background: #0f172a;
      color: #f8fafc;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
    }
    .card {
      padding: 24px 32px;
      border-radius: 12px;
      background: #1e293b;
      border: 1px solid #334155;
      min-width: 320px;
    }
    h1 { margin: 0 0 12px; font-size: 20px; }
    #status { color: #38bdf8; font-family: ui-monospace, monospace; }
  </style>
</head>
<body>
  <main class="card">
    <h1>%s</h1>
    <p id="status">Running IPC check...</p>
  </main>
  <script src="gouri://localhost/app.js"></script>
</body>
</html>
`, safeName, safeName)
}

func renderInitAppJS() string {
	return `(function () {
  async function runSmoke() {
    var statusEl = document.getElementById("status");
    try {
      var pong = await window.__GOURI__.invoke("ping", { msg: "hello" });
      var ok = pong === "pong: hello";
      if (statusEl) {
        statusEl.textContent = ok ? "IPC OK: " + pong : "IPC Mismatch: " + pong;
      }
      await window.__GOURI__.invoke("reportSmoke", { ok: ok, pong: String(pong) });
    } catch (err) {
      if (statusEl) {
        statusEl.textContent = "IPC Error: " + String(err);
      }
      await window.__GOURI__.invoke("reportSmoke", { ok: false, pong: String(err) });
    }
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", runSmoke);
  } else {
    runSmoke();
  }
})();
`
}

func sanitizeModuleName(name string) string {
	s := sanitizeIdentifierPart(name)
	if s == "" {
		return "gouri-app"
	}
	return s
}

func sanitizeIdentifierPart(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_':
			b.WriteRune('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "app"
	}
	return res
}
