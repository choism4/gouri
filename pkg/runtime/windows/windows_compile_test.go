//go:build windows

package windows

import (
	"bytes"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

func TestWindowsAppConfigureBindAndSmokeOptions(t *testing.T) {
	guitest.Require(t)
	var logBuf bytes.Buffer
	app, err := NewApp(WithLogger(slog.New(slog.NewJSONHandler(&logBuf, nil))))
	if err != nil {
		t.Fatalf("NewApp() error: %v", err)
	}

	cfg := core.Config{
		ProductName: "WinTest",
		Identifier:  "io.github.choism4.gouri.wintest",
		Version:     "0.2.0",
	}
	if err := app.Configure(cfg); err != nil {
		t.Fatalf("Configure() error: %v", err)
	}
	if app.WindowExists("main") {
		t.Fatal("expected no windows before CreateWindow")
	}
	if len(app.ListWindows()) != 0 {
		t.Fatalf("expected empty ListWindows, got %v", app.ListWindows())
	}
	if app.PrimaryHWND() != 0 {
		t.Fatalf("expected PrimaryHWND == 0 before window creation")
	}

	t.Setenv("GOURI_SMOKE_TEST", "1")
	t.Setenv("GOURI_SMOKE_TIMEOUT", "4s")
	opts := SmokeTestOptionsFromEnv()
	if len(opts) == 0 {
		t.Fatal("expected SmokeTestOptionsFromEnv to detect GOURI_SMOKE_TEST=1")
	}
	app2, err := NewApp(opts...)
	if err != nil {
		t.Fatalf("NewApp(opts...) error: %v", err)
	}
	if !app2.smokeTest || app2.smokeTimeout != 4*time.Second {
		t.Fatalf("smokeTest=%v timeout=%v, want true / 4s", app2.smokeTest, app2.smokeTimeout)
	}

	t.Setenv("GOURI_SMOKE_TEST", "")
	origArgs := os.Args
	defer func() { os.Args = origArgs }()
	os.Args = []string{"gouri.exe", "--smoke-test"}
	if got := SmokeTestOptionsFromEnv(); len(got) == 0 {
		t.Fatal("expected SmokeTestOptionsFromEnv to detect --smoke-test")
	}
}
