package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

const frameByteLen = 1024 * 1024 // 1 MiB deterministic binary payload

//go:embed all:dist
var embeddedDist embed.FS

//go:embed gouri.conf.json
var configBytes []byte

type PingArgs struct {
	Msg string `json:"msg"`
}

type SmokeResult struct {
	OK             bool    `json:"ok"`
	Pong           string  `json:"pong"`
	BinaryBytes    int     `json:"binaryBytes"`
	BinaryChecksum uint32  `json:"binaryChecksum"`
	BinaryMs       float64 `json:"binaryMs"`
	PluginExists   bool    `json:"pluginExists"`
	DOMTitle       string  `json:"domTitle"`
	Error          string  `json:"error,omitempty"`
}

type SmokeBackend struct {
	app              *darwin.App
	logger           *slog.Logger
	probePath        string
	expectedBytes    int
	expectedChecksum uint32
	smokeMode        bool
	holdDuration     time.Duration
	startedAt        time.Time

	verified atomic.Bool
	doneOnce sync.Once
	doneCh   chan struct{}
}

func (b *SmokeBackend) Ping(_ context.Context, args PingArgs) string {
	return "pong: " + args.Msg
}

func (b *SmokeBackend) SmokeProbeConfig(_ context.Context) map[string]any {
	return map[string]any{
		"probePath":        b.probePath,
		"expectedBytes":    b.expectedBytes,
		"expectedChecksum": b.expectedChecksum,
	}
}

func (b *SmokeBackend) ReportSmokeResult(_ context.Context, args SmokeResult) map[string]any {
	valid := args.OK &&
		args.Pong == "pong: hello" &&
		args.BinaryBytes == b.expectedBytes &&
		args.BinaryChecksum == b.expectedChecksum &&
		args.PluginExists &&
		args.DOMTitle != ""

	if valid {
		b.verified.Store(true)
		line, _ := json.Marshal(map[string]any{
			"event":          "smoke.pass",
			"pong":           args.Pong,
			"binaryBytes":    args.BinaryBytes,
			"binaryChecksum": args.BinaryChecksum,
			"binaryMs":       args.BinaryMs,
			"pluginExists":   args.PluginExists,
			"domTitle":       args.DOMTitle,
		})
		fmt.Fprintln(os.Stderr, string(line))
	} else {
		b.logger.Error("smoke_failed",
			"ok", args.OK,
			"pong", args.Pong,
			"binaryBytes", args.BinaryBytes,
			"binaryChecksum", args.BinaryChecksum,
			"expectedChecksum", b.expectedChecksum,
			"pluginExists", args.PluginExists,
			"domTitle", args.DOMTitle,
			"error", args.Error,
		)
	}

	b.doneOnce.Do(func() {
		close(b.doneCh)
		if b.smokeMode || !valid {
			b.app.Quit()
			return
		}
		if b.holdDuration > 0 {
			remaining := b.holdDuration - time.Since(b.startedAt)
			if remaining < 0 {
				remaining = 0
			}
			time.AfterFunc(remaining, func() {
				b.app.Quit()
			})
		}
	})

	return map[string]any{"recorded": true, "valid": valid}
}

func main() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	smokeFlag := flag.Bool("smoke-test", false, "Run headless IPC + binary + plugin verification and exit")
	holdFlag := flag.Duration("hold", 0, "Keep visible window open for duration after launch, then exit")
	flag.Parse()

	smokeMode := *smokeFlag || isEnvTruthy(os.Getenv("GOURI_SMOKE_TEST"))
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	cfg, err := core.ParseConfig(configBytes)
	if err != nil {
		logger.Error("parse_config_failed", "error", err.Error())
		os.Exit(1)
	}
	devMode := false
	if devURL := os.Getenv("GOURI_DEV_URL"); devURL != "" {
		cfg.Build.DevURL = devURL
		devMode = true
	}

	distFS, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		logger.Error("sub_dist_failed", "error", err.Error())
		os.Exit(1)
	}
	cfg.Assets = distFS

	probeDir, err := os.MkdirTemp("", "gouri-smoke-probe-*")
	if err != nil {
		logger.Error("create_probe_dir_failed", "error", err.Error())
		os.Exit(1)
	}
	defer os.RemoveAll(probeDir)

	probeFile := filepath.Join(probeDir, "probe.txt")
	if err := os.WriteFile(probeFile, []byte("gouri-smoke"), 0o644); err != nil {
		logger.Error("write_probe_file_failed", "error", err.Error())
		os.Exit(1)
	}

	payload, checksum := buildDeterministicFrame(frameByteLen)
	binaries := ipc.NewBinaryRegistry()
	binaries.RegisterStatic("frame", payload, "application/octet-stream")

	protoRouter, err := protocol.NewFromConfig(cfg, devMode, binaries)
	if err != nil {
		logger.Error("protocol_router_failed", "error", err.Error())
		os.Exit(1)
	}

	router := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAllowedDirs(probeDir)); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
		os.Exit(1)
	}

	opts := []darwin.Option{
		darwin.WithLogger(logger),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
	}
	if smokeMode {
		timeout := 5 * time.Second
		if raw := os.Getenv("GOURI_SMOKE_TIMEOUT"); raw != "" {
			if d, pErr := time.ParseDuration(raw); pErr == nil && d > 0 {
				timeout = d
			}
		}
		opts = append(opts, darwin.WithSmokeTest(timeout))
	}

	app, err := darwin.NewApp(opts...)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		logger.Error("attach_darwin_failed", "error", err.Error())
		os.Exit(1)
	}
	if err := app.Configure(cfg); err != nil {
		logger.Error("configure_failed", "error", err.Error())
		os.Exit(1)
	}

	backend := &SmokeBackend{
		app:              app,
		logger:           logger,
		probePath:        probeFile,
		expectedBytes:    frameByteLen,
		expectedChecksum: checksum,
		smokeMode:        smokeMode,
		holdDuration:     *holdFlag,
		startedAt:        time.Now(),
		doneCh:           make(chan struct{}),
	}
	if err := router.BindStruct(backend); err != nil {
		logger.Error("bind_struct_failed", "error", err.Error())
		os.Exit(1)
	}

	var holdWatchdog *time.Timer
	if !smokeMode && *holdFlag > 0 {
		holdWatchdog = time.AfterFunc(*holdFlag+5*time.Second, func() {
			select {
			case <-backend.doneCh:
				app.Quit()
			default:
				logger.Error("hold_smoke_timeout", "hold", holdFlag.String())
				app.Quit()
			}
		})
	}

	runErr := app.Run()
	if holdWatchdog != nil {
		holdWatchdog.Stop()
	}
	if runErr != nil {
		logger.Error("app_run_failed", "error", runErr.Error())
		os.Exit(1)
	}
	if (smokeMode || *holdFlag > 0) && !backend.verified.Load() {
		logger.Error("smoke_not_verified")
		os.Exit(1)
	}
}

func buildDeterministicFrame(n int) ([]byte, uint32) {
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte((i*131 + 17) & 0xff)
	}
	h := fnv.New32a()
	_, _ = h.Write(buf)
	return buf, h.Sum32()
}

func isEnvTruthy(v string) bool {
	switch v {
	case "1", "true", "TRUE", "yes", "YES", "on", "ON":
		return true
	default:
		return false
	}
}
