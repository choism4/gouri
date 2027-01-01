package main

import (
	"context"
	"embed"
	"encoding/json"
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
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
	"github.com/choism4/gouri/pkg/tauriplugin"
	"github.com/choism4/gouri/pkg/tauriplugin/shellencoding"
)

//go:embed all:dist
var embeddedDist embed.FS

// gouri.conf.json plus optional gouri.<platform>.conf.json overlays (RFC 7396 merge patches).
//
//go:embed gouri*.conf.json
var embeddedConfig embed.FS

// Tauri capabilities from this build (or the generated copies for plain go build).
//
//go:embed all:capabilities
var embeddedCapabilities embed.FS

const smokeProbeScript = `(function () {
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
})();`

func main() {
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
		gourirt.WithCapabilityRouter(router),
		gourirt.WithMainThreadCommands("basic_cmd", "camel_arg", "channel_tagged_enum", "cmd_a", "cmd_b", "cmd_with_state", "emit_download", "emit_filter_window", "emit_to_window", "get_diagnostics", "increase_counter", "login", "mod_cmd", "raw_request", "read_app_data", "read_resource_hello", "result_unit_err", "return_bytes", "return_string", "snake_arg", "thiserror_str", "thiserror_tagged"),
		gourirt.WithTauriRequestCommands("async_borrowed", "async_owned", "camel_arg", "channel_bytes", "channel_tagged_enum", "combined_custom_resp", "emit_download", "emit_filter_window", "emit_to_window", "login", "raw_request", "snake_arg", "thiserror_tagged"),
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
	}
	// Register the Cargo plugins enabled for this build target.
	opts = append(opts, gourirt.WithTauriPlugins(
		tauriplugin.ShellWithDecoder(shellencoding.Lookup),
	))
	opts = append(opts, gourirt.WithState(ManagedMyState{Value: "some state value"}))

	opts = append(opts, gourirt.WithState(tauricmd.AsyncMutex[ManagedAsyncState]{Value: ManagedAsyncState{Counter: uint32(0)}}))
	opts = append(opts, gourirt.WithState(ManagedDatabase{}))
	opts = append(opts, gourirt.WithState(tauricmd.Mutex[ManagedAppState]{}))
	opts = append(opts, gourirt.WithMenu(core.NewMenuBuilder().Submenu("File",
		core.MenuItem{ID: "open", Label: "Open"},
		core.MenuItem{ID: "close", Label: "Close"},
	).Build()))
	opts = append(opts, gourirt.WithOnMenuEvent(func(app gourirt.MenuApp, id string) {
		if st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](app); ok {
			mu := st.Inner()
			mu.Lock()
			mu.Value.MenuEvents = append(mu.Value.MenuEvents, id)
			mu.Unlock()
		}
	}))
	opts = append(opts, gourirt.WithOnWindowEvent(func(w gourirt.EventWindow, ev gourirt.WindowEvent) {
		if st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](w); ok {
			mu := st.Inner()
			mu.Lock()
			mu.Value.WindowEvents++
			mu.Unlock()
		}
		if req, ok := ev.(gourirt.WindowEventCloseRequested); ok {
			_ = req.PreventClose()
			if evs, err := gourirt.EventsFor(w); err == nil {
				_ = evs.Emit("close-prevented", "stay-open")
			}
		}
	}))
	opts = append(opts, gourirt.WithSetup(func(app core.App) error {
		gourirt.Manage(app, ManagedAppData{WelcomeMessage: "Welcome to Tauri!"})
		trayID := "main-tray"
		showLeft := true
		_ = gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{
			ID:                  &trayID,
			Menu:                &core.AppMenu{Items: []core.MenuItem{{ID: "quit", Label: "Quit"}}},
			ShowMenuOnLeftClick: &showLeft,
			OnMenuEvent: func(ma gourirt.MenuApp, id string) {
				if id == "quit" {
					_ = ma.Exit(0)
				}
			},
		})
		if ev, err := gourirt.EventsFor(app); err == nil {
			_, _ = ev.Listen("rust-ping", func(e gourirt.Event) {
				p := e.Payload()
				if st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](app); ok {
					mu := st.Inner()
					mu.Lock()
					mu.Value.RustHeard = append(mu.Value.RustHeard, p)
					mu.Unlock()
				}
				if p == `"stop"` {
					ev.Unlisten(e.ID())
				}
			})
			_, _ = ev.Once("rust-once", func(e gourirt.Event) {
				p := e.Payload()
				if st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](app); ok {
					mu := st.Inner()
					mu.Lock()
					mu.Value.RustOnce = &p
					mu.Unlock()
				}
			})
		}
		if h, err := gourirt.AppHandleFor(app); err == nil {
			if w, ok := h.GetWebviewWindow("main"); ok {
				_ = w.Eval("window.__EVAL_FROM_SETUP__ = 'hello from Rust';")
			}
		}
		go func() {
			time.Sleep(150 * time.Millisecond)
			if st, ok := gourirt.TryState[tauricmd.Mutex[ManagedAppState]](app); ok {
				mu := st.Inner()
				mu.Lock()
				mu.Value.ThreadEmitted = true
				mu.Unlock()
			}
			if ev, err := gourirt.EventsFor(app); err == nil {
				_ = ev.Emit("setup-thread-ping", "from-thread")
			}
		}()
		if sh, err := tauriplugin.ShellFor(app); err == nil {
			if cmd, err := sh.Sidecar("my-sidecar"); err == nil {
				go func() {
					if out, err := cmd.Output(); err == nil {
						if ev, err := gourirt.EventsFor(app); err == nil {
							_ = ev.Emit("sidecar-line", strings.TrimSpace(string(out.Stdout)))
						}
					}
				}()
			}
		}
		if p, err := gourirt.PathFor(app); err == nil {
			_, _ = p.Resolve("lang/de.json", gourirt.BaseDirectoryResource)
		}
		return nil
	}))

	// Discovered Tauri Rust menus (ready to wire into gourirt.WithMenu(...)):
	//   Submenu "File" (src/lib.rs:385):
	//     - "Open" (id: "open")
	//     - "Close" (id: "close")
	//   Submenu "Menu":
	//     - "Quit" (id: "quit")
	// Add gourirt.WithMenu(...) to opts above to attach these native menus.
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
	}
	backend.app = app
	backend.windowEval = gourirt.WindowEval(app)
	backend.trackChannels = true
	// Multi-window lifecycle and event routing use the native window controller.

	windowController, _ := app.(plugin.WindowController)
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAppConfig(cfg), plugin.WithWindowController(windowController)); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		os.Exit(1)
	}

	var smokePassed atomic.Bool
	if smokeMode {
		router.Bind("__gouri_smoke_version", func(context.Context, json.RawMessage) (any, error) {
			return cfg.Version, nil
		})
		router.Bind("__gouri_smoke_done", func(_ context.Context, raw json.RawMessage) (any, error) {
			var res struct {
				OK         bool   `json:"ok"`
				ReadyState string `json:"readyState"`
				Version    string `json:"version"`
				Title      string `json:"title"`
				Error      string `json:"error"`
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

	if err := app.Run(); err != nil {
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

// openChannel returns a stream to the native caller. Never route callback
// tokens using a window label supplied in the page's JSON.
func (b *MigratedBackend) openChannel(ctx context.Context, token string) (*ipc.Channel[any], error) {
	label := ipc.NativeWindowLabelFromContext(ctx)
	if label == "" {
		return nil, fmt.Errorf("missing channel caller")
	}
	id, err := tauricmd.TakeChannelID(ctx, token)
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
