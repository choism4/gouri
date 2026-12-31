package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"runtime"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

//go:embed all:dist
var embeddedDist embed.FS

//go:embed gouri.conf.json
var configBytes []byte

//go:embed all:capabilities
var embeddedCapabilities embed.FS

type PingArgs struct {
	Msg string `json:"msg"`
}

type StarterBackend struct{}

func (b *StarterBackend) Ping(_ context.Context, args PingArgs) string {
	if _, ok := os.LookupEnv("BENCH_PRINT_READY"); ok {
		fmt.Fprintln(os.Stderr, "bench.ready")
	}
	return "pong: " + args.Msg
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	cfg, err := core.ParseConfig(configBytes)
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

	protoRouter, err := protocol.NewFromConfig(cfg, false, nil)
	if err != nil {
		logger.Error("protocol_router_failed", "error", err.Error())
		os.Exit(1)
	}

	ipcPolicy, err := ipc.LoadCapabilities(embeddedCapabilities, "capabilities", cfg.App.Security)
	if err != nil {
		logger.Error("capabilities_invalid", "error", err.Error())
		os.Exit(1)
	}

	router := ipc.NewRouter()
	router.SetPolicy(ipcPolicy)
	if err := plugin.RegisterOnRouter(router, plugin.NewFSPlugin()); err != nil {
		logger.Error("register_fs_plugin_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := router.BindStruct(&StarterBackend{}); err != nil {
		logger.Error("bind_struct_failed", "error", err.Error())
		os.Exit(1)
	}

	opts := []gourirt.AppOption{
		gourirt.WithLogger(logger),
		gourirt.WithIPCPolicy(ipcPolicy),
		gourirt.WithInitScript(ipc.BridgeScript()),
		gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		gourirt.WithProtocolHandler("gouri", func(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (int, map[string]string, []byte) {
			resp := protoRouter.Handle(ctx, method, rawURL, headers, body)
			return resp.StatusCode, resp.Headers, resp.Data
		}),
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
	if err := app.Run(); err != nil {
		logger.Error("app_run_failed", "error", err.Error())
		os.Exit(1)
	}
}
