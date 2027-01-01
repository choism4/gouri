package migrate

import (
	"fmt"
	"go/format"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// GenerateMainGo returns a gofmt-formatted, bootable package main entrypoint
// that embeds dist/ and gouri.conf.json, wires migrated commands and built-in
// plugins, and supports --smoke-test verification.
func GenerateMainGo() ([]byte, error) {
	return GenerateMainGoWithConfig(core.Config{}, nil)
}

// GenerateMainGoWithMenus returns a gofmt-formatted, bootable package main
// entrypoint, emitting a compilable guidance comment block for any discovered
// Rust menus ready to wire into gourirt.WithMenu(...) alongside
// plugin.WithWindowController(windowController).
func GenerateMainGoWithMenus(menus []MigratedMenu) ([]byte, error) {
	return GenerateMainGoWithConfig(core.Config{}, menus)
}

// GenerateMainGoWithConfig returns a gofmt-formatted, bootable package main
// entrypoint incorporating discovered Rust menus and migrated plugin configs
// (such as plugins.updater with Minisign verification and atomic bundle swap).
func GenerateMainGoWithConfig(cfg core.Config, menus []MigratedMenu) ([]byte, error) {
	return generateMainGo(cfg, menus, pluginCode{}, nil)
}

// A wire name can select different argument and thread policies depending
// on the target. Group names that share a guard, as generated apps with
// separate desktop and mobile entry points often have many such commands.
func commandDispatchOptions(commands []RustCommand) (plain, conditional string) {
	type options struct {
		synchronous, requests []string
	}
	groups := make(map[string]*options)
	var guards []string
	for _, cmd := range commands {
		if cmd.plugin != nil {
			continue
		}
		group := groups[cmd.platform]
		if group == nil {
			group = &options{}
			guards = append(guards, cmd.platform)
			groups[cmd.platform] = group
		}
		name := fmt.Sprintf("%q", cmd.Name)
		if !cmd.IsAsync {
			group.synchronous = append(group.synchronous, name)
		}
		if len(cmd.Params) > 0 || cmd.takesRequest() {
			group.requests = append(group.requests, name)
		}
	}
	var target strings.Builder
	for _, guard := range guards {
		group := groups[guard]
		var opts []string
		if len(group.synchronous) > 0 {
			opts = append(opts, "gourirt.WithMainThreadCommands("+strings.Join(uniqueSorted(group.synchronous), ", ")+")")
		}
		if len(group.requests) > 0 {
			opts = append(opts, "gourirt.WithTauriRequestCommands("+strings.Join(uniqueSorted(group.requests), ", ")+")")
		}
		if len(opts) == 0 {
			continue
		}
		if guard == "" {
			plain = "\n\t\t" + strings.Join(opts, ",\n\t\t") + ","
		} else {
			fmt.Fprintf(&target, "\nif %s { opts = append(opts, %s) }\n", guard, strings.Join(opts, ", "))
		}
	}
	return plain, target.String()
}

func generateMainGo(cfg core.Config, menus []MigratedMenu, pluginBlock pluginCode, commands []RustCommand) ([]byte, error) {
	commandOptions, targetOptions := commandDispatchOptions(commands)

	backendSetup, channelHelper, channelImport := "", "", ""
	if len(commands) != 0 {
		backendSetup = "\n\tbackend.app = app"
	}
	if hasCommandChannels(commands) {
		backendSetup += "\n\tbackend.windowEval = gourirt.WindowEval(app)\n\tbackend.trackChannels = true"
		channelImport = "\n\t\"github.com/choism4/gouri/pkg/ipc/tauricmd\""
		channelHelper = `
// openChannel returns a stream to the native caller. Never route callback
// tokens using a window label supplied in the page's JSON.
func (b *MigratedBackend) openChannel(ctx context.Context, token string) (*ipc.Channel[any], error) {
	label := ipc.NativeWindowLabelFromContext(ctx)
	if label == "" {
		return nil, fmt.Errorf("missing channel caller")
	}
	id, err := tauricmd.TakeChannelID(ctx,token)
	if err != nil {
		return nil, err
	}
	if sender := ipc.ChannelSenderFromContext(ctx); sender != nil {
		return ipc.NewTauriChannel[any](id, sender), nil
	}
	if b.windowEval == nil || ipc.NativeWebviewLabelFromContext(ctx) != label {
		return nil, fmt.Errorf("missing channel caller")
	}
	return ipc.NewTauriChannel[any](id, ipc.ChannelSenderFunc(func(js string) error { return b.windowEval(label, js) })), nil
}
`
	}
	desktopOptions := pluginBlock.assetOptions + pluginBlock.desktop.option()
	pluginImport := ""
	if pluginBlock.calls != "" || strings.Contains(maskRustLiterals(desktopOptions), "tauriplugin.") {
		pluginImport = "\n\t\"github.com/choism4/gouri/pkg/tauriplugin\""
	}
	for _, driver := range pluginBlock.drivers {
		pluginImport += "\n\t\"github.com/choism4/gouri/pkg/tauriplugin/" + driver + "\""
	}
	if len(pluginBlock.desktop.setupCrates()) != 0 {
		pluginBlock.calls = "\nsetupPlugins:=map[string]gourirt.TauriPlugin{}\n" + pluginBlock.calls
	}
	if pluginBlock.sourcePlugins || len(commandPlugins(commands)) != 0 {
		desktopOptions = "\nopts=append(opts,gourirt.WithTauriPlugins(MigratedPlugins(backend)...))\n" + desktopOptions
	}
	run := "err := app.Run()"
	if pluginBlock.desktop.runReturn {
		run = "_,err := gourirt.RunReturn(app)"
	}
	slicesImport := ""
	for _, v := range append(pluginBlock.desktop.managedValues(), desktopOptions) {
		code := maskRustLiterals(v)
		if strings.Contains(code, "slices.Repeat(") {
			slicesImport = "\n\t\"slices\""
		}
		if strings.Contains(code, "tauricmd.") {
			channelImport = "\n\t\"github.com/choism4/gouri/pkg/ipc/tauricmd\""
		}
	}
	menuHelper := ""
	if strings.Contains(desktopOptions, "menuBool(") {
		menuHelper = "func menuBool(value bool) *bool {return &value}\n\n"
	}
	if strings.Contains(desktopOptions, "trayString(") {
		menuHelper += "func trayString(value string) *string {return &value}\n\n"
	}
	menuComment := ""
	if pluginBlock.desktop.menu == "" && (!pluginBlock.desktop.setMenu && !pluginBlock.desktop.tray || len(pluginBlock.desktop.steps) == 0) {
		menuComment = formatMenuGuidanceComments(menus)
	}
	windowControllerComment := ""
	if len(menus) > 0 {
		windowControllerComment = "\n\t// Multi-window lifecycle and event routing use the native window controller."
	}

	hasUpdater := cfg.Plugins != nil && cfg.Plugins.Updater != nil
	updaterImport := ""
	updaterBlock := ""
	if hasUpdater {
		updaterImport = "\n\t\"github.com/choism4/gouri/pkg/plugin/updater\""
		updaterBlock = `
	if cfg.Plugins != nil && cfg.Plugins.Updater != nil {
		updaterOpts := []updater.Option{
			updater.WithApp(app),
			updater.WithConfig(updater.Config{
				Endpoints:            cfg.Plugins.Updater.Endpoints,
				PublicKey:            cfg.Plugins.Updater.PubKey,
				CurrentVersion:       cfg.Version,
				RequireSignedVersion: cfg.Plugins.Updater.RequireSignedVersion,
				AllowDowngrades:      cfg.Plugins.Updater.AllowDowngrades,
			}),
		}
		if w := cfg.Plugins.Updater.Windows; w != nil {
			updaterOpts = append(updaterOpts, updater.WithWindowsConfig(updater.WindowsConfig{
				InstallMode:   updater.WindowsInstallMode(w.InstallMode),
				InstallerArgs: w.InstallerArgs,
			}))
		}
		if bundlePath := updater.CurrentAppBundlePath(); bundlePath != "" {
			updaterOpts = append(updaterOpts, updater.WithInstaller(updater.NewBundleInstaller(bundlePath, false)))
		}
		updaterPlugin := updater.New(updaterOpts...)
		if err := updaterPlugin.RegisterOnRouter(router); err != nil {
			logger.Error("register_updater_failed", "error", err.Error())
			os.Exit(1)
		}
	}`
	}
	rawSrcHead := `package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"runtime"` + slicesImport + `
	"strings"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"` + channelImport + `
	"github.com/choism4/gouri/pkg/plugin"` + updaterImport + `
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"` + pluginImport + `
)

//go:embed all:dist
var embeddedDist embed.FS

// gouri.conf.json plus optional gouri.<platform>.conf.json overlays (RFC 7396 merge patches).
//go:embed gouri*.conf.json
var embeddedConfig embed.FS

// Tauri capabilities from this build (or the generated copies for plain go build).
//
//go:embed all:capabilities
var embeddedCapabilities embed.FS

const smokeProbeScript = ` + "`" + `(function () {
  var proto = window.location && window.location.protocol;
  if (proto !== "gouri:" && proto !== "tauri:" && proto !== "http:" && proto !== "https:") {
    return;
  }
  if (window.__GOURI_SMOKE_PROBE_INSTALLED__) {
    return;
  }
  window.__GOURI_SMOKE_PROBE_INSTALLED__ = true;
  var sent = false;
  function sendSmokeResult() {
    if (sent) {
      return;
    }
    sent = true;
    Promise.resolve()
      .then(function () {
        if (!window.__GOURI__ || typeof window.__GOURI__.invoke !== "function") {
          throw new Error("window.__GOURI__.invoke is not available");
        }
        return window.__GOURI__.invoke("__gouri_smoke_version");
      })
      .then(function (version) {
        return window.__GOURI__.invoke("__gouri_smoke_done", {
          ok: true,
          readyState: String(document.readyState || ""),
          version: String(version || ""),
          title: String(document.title || "")
        });
      })
      .catch(function (err) {
        if (window.__GOURI__ && typeof window.__GOURI__.invoke === "function") {
          window.__GOURI__.invoke("__gouri_smoke_done", {
            ok: false,
            readyState: String(document.readyState || ""),
            error: String(err && err.message ? err.message : err)
          });
        }
      });
  }
  if (document.readyState === "complete") {
    sendSmokeResult();
  } else {
    window.addEventListener("load", sendSmokeResult, { once: true });
  }
})();` + "`" + `

` + menuHelper + `func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	smokeMode := hasSmokeTestArg(os.Args[1:]) || isEnvTruthy(os.Getenv("GOURI_SMOKE_TEST"))
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	timeout := 30 * time.Second
	if smokeMode {
		if raw := strings.TrimSpace(os.Getenv("GOURI_SMOKE_TIMEOUT")); raw != "" {
			if d, pErr := time.ParseDuration(raw); pErr == nil && d > 0 {
				timeout = d
			}
		}
		failsafeTimeout := timeout + 5*time.Second
		smokeFailsafe := time.AfterFunc(timeout+5*time.Second, func() {
			logger.Error("smoke_process_timeout",
				"timeout", failsafeTimeout.String(),
				"error", "smoke test process timed out before exit",
			)
			os.Exit(1)
		})
		defer smokeFailsafe.Stop()
	}

	cfg, err := core.ParseConfigFS(embeddedConfig, runtime.GOOS)
	if err != nil {
		logger.Error("parse_config_failed", "error", err.Error())
		os.Exit(1)
	}

	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		logger.Error("sub_dist_failed", "error", err.Error())
		os.Exit(1)
	}
	cfg.Assets = distFS

	router := ipc.NewRouter()
	binaries := ipc.NewBinaryRegistry()

	// Enforce the Tauri capabilities (ACL + scopes) exactly like the Tauri
	// runtime would. Invalid capability files abort startup instead of
	// silently granting or dropping permissions.
	ipcPolicy, err := ipc.LoadProjectCapabilities(embeddedCapabilities, "capabilities", cfg)
	if err != nil {
		logger.Error("capabilities_invalid", "error", err.Error())
		os.Exit(1)
	}
	if ipcPolicy == nil {
		logger.Warn("capabilities_missing", "detail", "core and plugin commands are refused until there is a capability file in capabilities/")
	} else if smokeMode {
		// The two commands of the smoke test work whatever the capabilities say.
		ipcPolicy.Rules = append(ipcPolicy.Rules, ipc.CapabilityRule{
			ID:              "smoke-test",
			Windows:         []string{"*"},
			Local:           true,
			AllowedCommands: []string{"__gouri_smoke_version", "__gouri_smoke_done"},
		})
	}
	router.SetPolicy(ipcPolicy)
	backend := &MigratedBackend{}
	if err := RegisterMigratedCommands(router, backend); err != nil {
		logger.Error("register_migrated_commands_failed", "error", err.Error())
		os.Exit(1)
	}

	// The desktop runtime registers asset:// from app.security.assetProtocol.
	// Its scope also tracks file selections, drops and restored permissions.
	// Registering a separate asset handler would shadow that live scope.
	protoRouter, err := protocol.NewFromConfig(cfg, false, binaries)
	if err != nil {
		logger.Error("protocol_router_failed", "error", err.Error())
		os.Exit(1)
	}

	opts := []gourirt.AppOption{
		gourirt.WithLogger(logger),
		gourirt.WithIPCPolicy(ipcPolicy),
		gourirt.WithCapabilityRouter(router),` + commandOptions + `
		// Tauri 2.12.7 core commands dispatched on the event loop.
		gourirt.WithMainThreadCommands(
			"plugin:app|app_hide", "plugin:app|app_show", "plugin:app|bundle_type",
			"plugin:app|default_window_icon", "plugin:app|exit", "plugin:app|identifier",
			"plugin:app|name", "plugin:app|supports_multiple_windows", "plugin:app|tauri_version",
			"plugin:app|version",
			"plugin:path|basename", "plugin:path|dirname", "plugin:path|extname",
			"plugin:path|is_absolute", "plugin:path|join", "plugin:path|normalize",
			"plugin:path|resolve", "plugin:path|resolve_directory", "plugin:path|resolve_external_bin",
			"plugin:image|from_bytes", "plugin:image|from_path", "plugin:image|new", "plugin:image|rgba",
			"plugin:image|size",
			"plugin:resources|close",
			"plugin:menu|append", "plugin:menu|create_default", "plugin:menu|get", "plugin:menu|insert",
			"plugin:menu|is_checked", "plugin:menu|is_enabled", "plugin:menu|items", "plugin:menu|new",
			"plugin:menu|prepend", "plugin:menu|remove", "plugin:menu|remove_at",
			"plugin:menu|set_accelerator", "plugin:menu|set_as_help_menu_for_nsapp",
			"plugin:menu|set_as_windows_menu_for_nsapp", "plugin:menu|set_checked",
			"plugin:menu|set_enabled", "plugin:menu|set_icon", "plugin:menu|set_text",
			"plugin:menu|text",
			"plugin:tray|get_by_id", "plugin:tray|new", "plugin:tray|remove_by_id",
			"plugin:tray|set_icon", "plugin:tray|set_icon_as_template", "plugin:tray|set_icon_templated",
			"plugin:tray|set_native_icon", "plugin:tray|show_menu", "plugin:tray|set_show_menu_on_right_click",
			"plugin:tray|set_icon_with_as_template", "plugin:tray|set_menu",
			"plugin:tray|set_show_menu_on_left_click", "plugin:tray|set_temp_dir_path",
			"plugin:tray|set_title", "plugin:tray|set_tooltip", "plugin:tray|set_visible",
		),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithDirectIPCHandler(router.DirectIPCHandler()),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			return resp.StatusCode, resp.Headers, resp.Data
		}),
	}` + targetOptions + pluginBlock.calls + desktopOptions + menuComment + `
	if smokeMode {
		opts = append(opts, gourirt.WithSmokeTest(timeout))
		opts = append(opts, gourirt.WithInitScript(smokeProbeScript))
	}

	app, err := gourirt.NewApp(opts...)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		os.Exit(1)
	}` + backendSetup + windowControllerComment + `

	windowController, _ := app.(plugin.WindowController)
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAppConfig(cfg), plugin.WithWindowController(windowController)); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		os.Exit(1)
	}` + updaterBlock + `

	var smokePassed atomic.Bool
	if smokeMode {
		router.Bind("__gouri_smoke_version", func(context.Context, json.RawMessage) (any, error) {
			return cfg.Version, nil
		})
		router.Bind("__gouri_smoke_done", func(_ context.Context, raw json.RawMessage) (any, error) {
			var res struct {
				OK         bool   ` + "`json:\"ok\"`" + `
				ReadyState string ` + "`json:\"readyState\"`" + `
				Version    string ` + "`json:\"version\"`" + `
				Title      string ` + "`json:\"title\"`" + `
				Error      string ` + "`json:\"error\"`" + `
			}
			if err := json.Unmarshal(raw, &res); err != nil {
				logger.Error("smoke_decode_failed", "error", err.Error())
				app.Quit()
				return nil, err
			}
			if res.OK && res.ReadyState == "complete" && res.Version != "" {
				smokePassed.Store(true)
				line, _ := json.Marshal(map[string]any{
					"event":      "smoke.pass",
					"readyState": res.ReadyState,
					"version":    res.Version,
					"title":      res.Title,
				})
				fmt.Fprintln(os.Stderr, string(line))
			} else {
				logger.Error("smoke_failed",
					"ok", res.OK,
					"readyState", res.ReadyState,
					"version", res.Version,
					"error", res.Error,
				)
			}
			app.Quit()
			return map[string]any{"recorded": true}, nil
		})
	}

	if ` + run + `; err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		os.Exit(1)
	}
	if smokeMode && !smokePassed.Load() {
		logger.Error("smoke_not_verified")
		os.Exit(1)
	}
}

func hasSmokeTestArg(args []string) bool {
	for _, arg := range args {
		if arg == "--smoke-test" || arg == "-smoke-test" {
			return true
		}
		if strings.HasPrefix(arg, "--smoke-test=") {
			return isEnvTruthy(strings.TrimPrefix(arg, "--smoke-test="))
		}
		if strings.HasPrefix(arg, "-smoke-test=") {
			return isEnvTruthy(strings.TrimPrefix(arg, "-smoke-test="))
		}
	}
	return false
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

	formatted, err := format.Source([]byte(rawSrcHead + channelHelper))
	if err != nil {
		return nil, fmt.Errorf("gofmt main.go: %w", err)
	}
	return formatted, nil
}

func formatMenuGuidanceComments(menus []MigratedMenu) string {
	if len(menus) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\t// Discovered Tauri Rust menus (use gourirt.WithAppMenu before startup or gourirt.SetAppMenu in gourirt.WithSetup):\n")
	b.WriteString("\t// opts = append(opts, gourirt.WithAppMenu(gourirt.AppMenu{\n")
	b.WriteString("\t// \tItems: []core.MenuItem{\n")
	for _, m := range menus {
		loc := ""
		if m.SourceFile != "" {
			loc = fmt.Sprintf(" // %s:%d", sanitizeCommentText(m.SourceFile), m.Line)
		}
		if m.ID != "" {
			fmt.Fprintf(&b, "\t// \t\t{ID: %q, Label: %q, Submenu: []core.MenuItem{%s\n", sanitizeCommentText(m.ID), sanitizeCommentText(m.Title), loc)
		} else {
			fmt.Fprintf(&b, "\t// \t\t{Label: %q, Submenu: []core.MenuItem{%s\n", sanitizeCommentText(m.Title), loc)
		}
		for _, item := range m.Items {
			switch item.Kind {
			case "separator":
				b.WriteString("\t// \t\t\t{Role: \"Separator\"},\n")
			case "predefined":
				role := rustIdentToGoPascal(sanitizeCommentText(item.Predefined))
				if item.Label != "" {
					fmt.Fprintf(&b, "\t// \t\t\t{Role: %q, Label: %q},\n", role, sanitizeCommentText(item.Label))
				} else {
					fmt.Fprintf(&b, "\t// \t\t\t{Role: %q},\n", role)
				}
			case "submenu":
				fmt.Fprintf(&b, "\t// \t\t\t{Label: %q, Submenu: []core.MenuItem{}}, // nested items omitted; port from Rust source\n", sanitizeCommentText(item.Label))
			default:
				var fields []string
				if item.ID != "" {
					fields = append(fields, fmt.Sprintf("ID: %q", sanitizeCommentText(item.ID)))
				}
				fields = append(fields, fmt.Sprintf("Label: %q", sanitizeCommentText(item.Label)))
				if item.Accelerator != "" {
					fields = append(fields, fmt.Sprintf("Accelerator: %q", sanitizeCommentText(item.Accelerator)))
				}
				fmt.Fprintf(&b, "\t// \t\t\t{%s},\n", strings.Join(fields, ", "))
			}
		}
		b.WriteString("\t// \t\t}},\n")
	}
	b.WriteString("\t// \t},\n")
	b.WriteString("\t// }))\n")
	b.WriteString("\t// Replace with gourirt.SetAppMenu(app, gourirt.AppMenu{...}) inside gourirt.WithSetup when changing menus after startup.")
	return b.String()
}

func sanitizeCommentText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// Older generated entrypoints installed a second, static asset handler. A
// preserved main.go can also contain user code, so warn without rewriting it.
func hasStaticAssetHandler(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	s := string(contents)
	return strings.Contains(s, "assetScope := plugin.NewFSScope(ap.Scope,") &&
		strings.Contains(s, "assetHandler := protocol.NewAssetHandler(assetScope)") &&
		strings.Contains(s, `gourirt.WithProtocolHandler("asset",`)
}

// EnsureMainGo writes <outDir>/main.go if it does not already exist.
func EnsureMainGo(outDir string) (mainGoPath string, written []string, err error) {
	return EnsureMainGoWithMenus(outDir, nil)
}

// EnsureMainGoWithMenus writes <outDir>/main.go if it does not already exist,
// embedding menu guidance comments for any discovered Rust menus.
func EnsureMainGoWithMenus(outDir string, menus []MigratedMenu) (mainGoPath string, written []string, err error) {
	return EnsureMainGoWithConfig(outDir, core.Config{}, menus)
}

// EnsureMainGoWithConfig writes <outDir>/main.go if it does not already exist,
// embedding menu guidance comments and migrated plugin wiring (such as updater).
func EnsureMainGoWithConfig(outDir string, cfg core.Config, menus []MigratedMenu) (mainGoPath string, written []string, err error) {
	return ensureMainGo(outDir, cfg, menus, pluginCode{}, nil)
}

func ensureMainGo(outDir string, cfg core.Config, menus []MigratedMenu, pluginBlock pluginCode, commands []RustCommand) (mainGoPath string, written []string, err error) {
	mainGoPath = filepath.Join(outDir, "main.go")
	if _, statErr := os.Stat(mainGoPath); statErr == nil {
		return mainGoPath, nil, nil
	} else if !os.IsNotExist(statErr) {
		return "", nil, fmt.Errorf("stat %s: %w", mainGoPath, statErr)
	}

	src, err := generateMainGo(cfg, menus, pluginBlock, commands)
	if err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(mainGoPath, src, 0o644); err != nil {
		return "", nil, fmt.Errorf("write %s: %w", mainGoPath, err)
	}
	return mainGoPath, []string{mainGoPath}, nil
}

// EnsurePlaceholderDist creates a minimal <outDir>/dist/index.html placeholder
// only when <outDir>/dist does not exist or is empty, so go:embed all:dist
// compiles immediately after migration without overwriting a real frontend build.
func EnsurePlaceholderDist(outDir, productName string) ([]string, error) {
	distDir := filepath.Join(outDir, "dist")
	info, err := os.Stat(distDir)
	if err == nil {
		if !info.IsDir() {
			return nil, fmt.Errorf("%s exists and is not a directory", distDir)
		}
		entries, readErr := os.ReadDir(distDir)
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", distDir, readErr)
		}
		if len(entries) > 0 {
			return nil, nil
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat %s: %w", distDir, err)
	} else {
		if mkErr := os.MkdirAll(distDir, 0o755); mkErr != nil {
			return nil, fmt.Errorf("create %s: %w", distDir, mkErr)
		}
	}

	title := strings.TrimSpace(productName)
	if title == "" {
		title = "Gouri App"
	}
	safeTitle := html.EscapeString(title)
	placeholder := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>%s</title>
</head>
<body>
  <main id="app">%s</main>
</body>
</html>
`, safeTitle, safeTitle)

	indexPath := filepath.Join(distDir, "index.html")
	if err := os.WriteFile(indexPath, []byte(placeholder), 0o644); err != nil {
		return nil, fmt.Errorf("write %s: %w", indexPath, err)
	}
	return []string{indexPath}, nil
}
