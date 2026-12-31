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
	"net/http"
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
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

const frameByteLen = 1024 * 1024 // 1 MiB deterministic binary payload

const (
	smokeRangeStart = 123
	smokeRangeEnd   = 186
)

//go:embed all:dist
var embeddedDist embed.FS

//go:embed gouri.conf.json
var configBytes []byte

// Without a capability file, core and plugin commands are refused.
//
//go:embed all:capabilities
var embeddedCapabilities embed.FS

type PingArgs struct {
	Msg string `json:"msg"`
}

type SmokeResult struct {
	OK             bool              `json:"ok"`
	Pong           string            `json:"pong"`
	BinaryBytes    int               `json:"binaryBytes"`
	BinaryChecksum uint32            `json:"binaryChecksum"`
	BinaryMs       float64           `json:"binaryMs"`
	PluginExists   bool              `json:"pluginExists"`
	DOMTitle       string            `json:"domTitle"`
	Error          string            `json:"error,omitempty"`
	Range          *SmokeRangeResult `json:"range,omitempty"`
}

type SmokeRangeResult struct {
	Status       int    `json:"status"`
	ContentRange string `json:"contentRange"`
	Bytes        int    `json:"bytes"`
	Matches      bool   `json:"matches"`
}

type SmokeBackend struct {
	app              gourirt.SlimApp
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
	cfg := map[string]any{
		"probePath":        b.probePath,
		"expectedBytes":    b.expectedBytes,
		"expectedChecksum": b.expectedChecksum,
	}
	if b.smokeMode && runtime.GOOS == "linux" {
		cfg["rangeStart"] = smokeRangeStart
		cfg["rangeEnd"] = smokeRangeEnd
	}
	return cfg
}

func (b *SmokeBackend) ReportSmokeResult(_ context.Context, args SmokeResult) map[string]any {
	valid := args.OK &&
		args.Pong == "pong: hello" &&
		args.BinaryBytes == b.expectedBytes &&
		args.BinaryChecksum == b.expectedChecksum &&
		args.PluginExists &&
		args.DOMTitle != ""
	if b.smokeMode && runtime.GOOS == "linux" {
		valid = valid && args.Range != nil && args.Range.Status == http.StatusPartialContent &&
			args.Range.ContentRange == fmt.Sprintf("bytes %d-%d/%d", smokeRangeStart, smokeRangeEnd, b.expectedBytes) &&
			args.Range.Bytes == smokeRangeEnd-smokeRangeStart+1 && args.Range.Matches
	}

	if valid {
		b.verified.Store(true)
		result := map[string]any{
			"event":          "smoke.pass",
			"pong":           args.Pong,
			"binaryBytes":    args.BinaryBytes,
			"binaryChecksum": args.BinaryChecksum,
			"binaryMs":       args.BinaryMs,
			"pluginExists":   args.PluginExists,
			"domTitle":       args.DOMTitle,
		}
		if args.Range != nil {
			result["range"] = args.Range
		}
		line, _ := json.Marshal(result)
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
			"range", args.Range,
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
	if devURL := os.Getenv("GOURI_DEV_URL"); devURL != "" && gourirt.IsDevelopment() {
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

	ipcPolicy, err := ipc.LoadCapabilities(embeddedCapabilities, "capabilities", cfg.App.Security)
	if err != nil {
		logger.Error("capabilities_invalid", "error", err.Error())
		os.Exit(1)
	}

	router := ipc.NewRouter()
	router.SetPolicy(ipcPolicy)
	if err := plugin.RegisterAllOnRouter(router, plugin.WithAllowedDirs(probeDir)); err != nil {
		logger.Error("register_plugins_failed", "error", err.Error())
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
	if smokeMode {
		timeout := 5 * time.Second
		if raw := os.Getenv("GOURI_SMOKE_TIMEOUT"); raw != "" {
			if d, pErr := time.ParseDuration(raw); pErr == nil && d > 0 {
				timeout = d
			}
		}
		opts = append(opts, gourirt.WithSmokeTest(timeout))
	} else if devMode {
		opts = append(opts, gourirt.WithDevMode(true))
	}

	app, err := gourirt.NewSlimApp(opts...)
	if err != nil {
		logger.Error("new_app_failed", "error", err.Error())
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
	ipc.HandleValue(router, "ping", backend.Ping)
	ipc.HandleNoArgsValue(router, "smokeProbeConfig", backend.SmokeProbeConfig)
	ipc.HandleValue(router, "reportSmokeResult", backend.ReportSmokeResult)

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
