// Command app is the Gouri half of the parity sample app: the same frontend
// (dist/), config (src-tauri/tauri.conf.json, translated by `gouri migrate`
// into gouri.conf.json) and capabilities as the Tauri half in src-tauri/.
//
// The wiring is what `gouri migrate` generates, minus its smoke-test mode, plus
// two trace commands, one that uses the plugins from Go (native_plugins.go), a native view the page can place (nativeview.go) and a
// stdin pipe that forwards driver commands to the page. It must stay
// equivalent to src-tauri/src/main.rs: anything one side
// does and the other does not would show up as a false runtime difference.
package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/notification"
	"github.com/choism4/gouri/pkg/plugin/single_instance"
	"github.com/choism4/gouri/pkg/plugin/tray"
	"github.com/choism4/gouri/pkg/plugin/updater"
	"github.com/choism4/gouri/pkg/plugin/window_state"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

//go:embed all:dist
var embeddedDist embed.FS

//go:embed gouri.conf.json
var embeddedConfig []byte

//go:embed all:src-tauri/capabilities
var embeddedCapabilities embed.FS

var outMu sync.Mutex

func writeLine(v any) {
	line, err := json.Marshal(v)
	if err != nil {
		return
	}
	outMu.Lock()
	defer outMu.Unlock()
	_, _ = os.Stdout.Write(append(line, '\n'))
}

func host(event string, data map[string]any) {
	writeLine(map[string]any{"kind": "host", "event": event, "data": data})
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("parity_app_failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	rawConfig, err := withWindows(embeddedConfig, os.Getenv("PARITY_WINDOWS"))
	if err != nil {
		return err
	}
	cfg, err := core.ParseConfig(rawConfig)
	if err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return err
	}
	cfg.Assets = distFS
	configureUpdater(&cfg)

	router := ipc.NewRouter()
	policy, err := ipc.LoadProjectCapabilities(embeddedCapabilities, "src-tauri/capabilities", cfg)
	if err != nil {
		return fmt.Errorf("capabilities: %w", err)
	}
	router.SetPolicy(policy)
	bindTrace(router)

	protoRouter, err := protocol.NewFromConfig(cfg, false, ipc.NewBinaryRegistry())
	if err != nil {
		return fmt.Errorf("protocol router: %w", err)
	}
	var rawRunObserver bool
	opts := []gourirt.AppOption{
		gourirt.WithLogger(logger),
		gourirt.WithIPCPolicy(policy),
		gourirt.WithTauriPlugins(tauriPlugins()...),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
		}),
		// These are not async in src-tauri, so the notes of a page stay in order there.
		gourirt.WithMainThreadCommands("trace_obs", "trace_reply", "native_view"),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			return resp.StatusCode, resp.Headers, resp.Data
		}),
		// Observers only: both let the runtime's default behaviour happen.
		// When attachHostObserver connects directly to tauri.RunEvent below,
		// skip these so events are not emitted twice or synthesized on exit.
		gourirt.WithOnWindowCloseRequested(func(label string) bool {
			if !rawRunObserver {
				host("close-requested", map[string]any{"label": label})
			}
			return true
		}),
		gourirt.WithOnWindowDestroyed(func(label string) {
			if !rawRunObserver {
				host("destroyed", map[string]any{"label": label})
			}
		}),
		gourirt.WithOnExitRequested(func() bool {
			if !rawRunObserver {
				host("exit-requested", map[string]any{"code": nil})
			}
			return true
		}),
	}

	if os.Getenv("PARITY_SETUP_TRAY") == "1" {
		opts = append(opts, gourirt.WithOnTrayIconEvent(trayClick("tray-global")), gourirt.WithSetup(setupTray))
	}
	opts = append(opts, gourirt.WithSetup(func(app core.App) error {
		i := 0
		_, err := gourirt.NewWebviewWindowBuilder(app, "main", "popup.html").Title("opener").OnNewWindow(func(u gourirt.NavigationURL, _ gourirt.NewWindowFeatures) gourirt.NewWindowResponse {
			i++
			host("handler", map[string]any{"url": u.String(), "call": i})
			if i == 6 {
				return gourirt.NewWindowDeny{}
			}
			return gourirt.NewWindowAllow{}
		}).Build()
		return err
	}))
	app, err := gourirt.NewApp(opts...)
	if err != nil {
		return fmt.Errorf("new app: %w", err)
	}
	rawRunObserver = attachHostObserver(app)
	if err := app.Configure(cfg); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	windowController, _ := app.(plugin.WindowController)
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAppConfig(cfg), plugin.WithWindowController(windowController)); err != nil {
		return fmt.Errorf("register plugins: %w", err)
	}
	if err := registerTray(router, app); err != nil {
		return err
	}
	bindNativeView(router, app)
	router.Bind("native_plugins", func(_ context.Context, raw json.RawMessage) (any, error) {
		var a struct {
			Step string `json:"step"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		return nativePlugins(app, a.Step)
	})
	if err := registerExtraPlugins(router, app, cfg, windowController); err != nil {
		return err
	}
	if publicPlugins && os.Getenv("PARITY_SINGLE_INSTANCE") == "1" {
		si := single_instance.NewPlugin(cfg.Identifier, single_instance.WithOnSecondInstance(func(args []string, cwd string) {
			host("single-instance", map[string]any{"args": args, "cwd": cwd})
		}))
		primary, err := si.RegisterAndAcquire(app)
		if err != nil {
			return fmt.Errorf("single-instance: %w", err)
		}
		if !primary {
			return nil
		}
		defer si.Close()
	}

	go forwardCommands(app, logger)
	if marker := os.Getenv("PARITY_RELAUNCH_MARKER"); marker != "" {
		if f, err := os.OpenFile(marker, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
		}
	}
	host("started", map[string]any{"pid": os.Getpid()})
	if err := app.Run(); err != nil {
		return fmt.Errorf("run: %w", err)
	}
	if !rawRunObserver {
		host("exit", map[string]any{})
	}
	return nil
}

func bindTrace(router *ipc.Router) {
	router.Bind("trace_obs", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a struct {
			Doc   string          `json:"doc"`
			Seq   uint64          `json:"seq"`
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		writeLine(map[string]any{
			"kind": "page", "label": ipc.WindowLabelFromContext(ctx), "doc": a.Doc, "seq": a.Seq, "event": a.Event, "data": a.Data,
		})
		return nil, nil
	})
	router.Bind("trace_reply", func(_ context.Context, raw json.RawMessage) (any, error) {
		var a struct {
			ID   uint64          `json:"id"`
			OK   bool            `json:"ok"`
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		writeLine(map[string]any{"kind": "reply", "id": a.ID, "ok": a.OK, "data": a.Data})
		return nil, nil
	})
}

// forwardCommands emits every stdin line to the page of the window it names.
func forwardCommands(app core.App, logger *slog.Logger) {
	emitter, ok := app.(interface {
		EmitTo(label string, event string, payload any) error
	})
	if !ok {
		logger.Error("runtime_has_no_emit_to")
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var cmd struct {
			Label string `json:"label"`
		}
		if json.Unmarshal(sc.Bytes(), &cmd) != nil || cmd.Label == "" {
			continue
		}
		payload := json.RawMessage(append([]byte(nil), sc.Bytes()...))
		if err := emitter.EmitTo(cmd.Label, "parity:cmd", payload); err != nil {
			logger.Error("emit_failed", "label", cmd.Label, "error", err.Error())
		}
	}
}

// withWindows replaces app.windows with the driver's list, so one binary serves
// every scenario. An empty list keeps the config as built.
func withWindows(config []byte, windows string) ([]byte, error) {
	if windows == "" {
		return config, nil
	}
	var doc map[string]any
	if err := json.Unmarshal(config, &doc); err != nil {
		return nil, fmt.Errorf("parse embedded config: %w", err)
	}
	var list []any
	if err := json.Unmarshal([]byte(windows), &list); err != nil {
		return nil, fmt.Errorf("PARITY_WINDOWS: %w", err)
	}
	app, ok := doc["app"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("embedded config has no app object")
	}
	app["windows"] = list
	return json.Marshal(doc)
}

// setupTray and setup_tray in the Tauri app use the same bytes, items and
// listeners. Report physical button transitions through the host pipe.
func setupTray(app core.App) error {
	icon, err := embeddedDist.ReadFile("dist/tray.png")
	if err != nil {
		return err
	}
	id, tooltip, left := "parity-tray", "Parity tray", true
	return gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{
		ID: &id, IconData: icon, Tooltip: &tooltip, ShowMenuOnLeftClick: &left,
		Menu: &gourirt.AppMenu{Items: []core.MenuItem{
			{ID: "first", Label: "First item"},
			{ID: "second", Label: "Second item"},
		}},
		OnTrayIconEvent: trayClick("tray-local"),
		OnMenuEvent: func(_ gourirt.MenuApp, id string) {
			host("tray-menu", map[string]any{"id": id})
		},
	})
}

func trayClick(listener string) gourirt.TrayIconEventHandler {
	return func(_ gourirt.TrayApp, e gourirt.TrayIconEvent) {
		if e.Type == gourirt.TrayIconEventClick {
			host(listener, map[string]any{"id": e.ID, "button": e.Button.String(), "state": e.ButtonState.String()})
		}
	}
}

// registerTray adds the tray and menu commands, which Tauri has built in and
// Gouri keeps in separate plugins.
func registerTray(router *ipc.Router, app core.App) error {
	menus := menu.NewPlugin()
	trays := tray.NewPlugin(tray.WithMenuPlugin(menus))
	menus.SetApp(app)
	trays.SetApp(app)
	if err := menus.RegisterOnRouter(router); err != nil {
		return fmt.Errorf("register menu plugin: %w", err)
	}
	if err := trays.RegisterOnRouter(router); err != nil {
		return fmt.Errorf("register tray plugin: %w", err)
	}
	return nil
}

// configureUpdater takes the server and the key of the runner, as src-tauri/src/main.rs does.
func configureUpdater(cfg *core.Config) {
	endpoint := os.Getenv("PARITY_UPDATER_ENDPOINT")
	if endpoint == "" {
		return
	}
	if cfg.Plugins == nil {
		cfg.Plugins = &core.PluginsConfig{}
	}
	if cfg.Plugins.Updater == nil {
		cfg.Plugins.Updater = &core.UpdaterPluginConfig{}
	}
	u := cfg.Plugins.Updater
	u.Endpoints, u.DangerousInsecureTransportProtocol = []string{endpoint}, true
	if key, ok := os.LookupEnv("PARITY_UPDATER_PUBKEY"); ok {
		u.PubKey = key
	}
}

// registerExtraPlugins wires the Stage 6 plugins matching src-tauri/src/main.rs.
func registerExtraPlugins(router *ipc.Router, app core.App, cfg core.Config, windowController plugin.WindowController) error {
	notif := notification.New(notification.WithIdentifier(cfg.Identifier))
	if err := notif.RegisterOnRouter(router); err != nil {
		return fmt.Errorf("register notification plugin: %w", err)
	}
	var updCfg updater.Config
	if cfg.Plugins != nil && cfg.Plugins.Updater != nil {
		updCfg.Endpoints = append([]string(nil), cfg.Plugins.Updater.Endpoints...)
		updCfg.PublicKey = cfg.Plugins.Updater.PubKey
	}
	if updCfg.CurrentVersion == "" {
		updCfg.CurrentVersion = cfg.Version
	}
	upd := updater.New(updater.WithConfig(updCfg), updater.WithApp(app))
	if err := upd.RegisterOnRouter(router); err != nil {
		return fmt.Errorf("register updater plugin: %w", err)
	}
	if publicPlugins && os.Getenv("PARITY_WINDOW_STATE") == "1" {
		ws := window_state.New(
			window_state.WithAppIdentifier(cfg.Identifier),
			window_state.WithWindowController(windowController),
		)
		if err := ws.RegisterOnRouter(router); err != nil {
			return fmt.Errorf("register window-state plugin: %w", err)
		}
	}
	return nil
}
