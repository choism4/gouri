//go:build !gouri_port

package runtime

import (
	"context"
	"errors"
	"log/slog"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestNewAppPlatformFactory(t *testing.T) {
	guitest.Require(t)
	app, err := NewApp(
		WithLogger(slog.Default()),
		WithInitScript("window.__FACTORY_TEST__ = true;"),
		WithRouter(func(_ context.Context, _ []byte) (string, error) { return "", nil }),
		WithSmokeTest(3*time.Second),
	)

	switch goruntime.GOOS {
	case "darwin", "windows":
		if err != nil {
			t.Fatalf("NewApp() on %s failed: %v", goruntime.GOOS, err)
		}
		if app == nil {
			t.Fatalf("NewApp() on %s returned nil app", goruntime.GOOS)
		}
	case "linux":
		if errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("NewApp() on linux returned ErrUnsupportedPlatform")
		}
		if err == nil && app == nil {
			t.Fatalf("NewApp() on linux returned nil app without error")
		}
	default:
		if !errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("NewApp() on %s error = %v, want ErrUnsupportedPlatform", goruntime.GOOS, err)
		}
	}
}

func TestNewAppPlatformFactoryWebViewSecurityOptions(t *testing.T) {
	guitest.Require(t)
	policy := &ipc.IPCPolicy{
		Rules: []ipc.CapabilityRule{
			{
				ID:              "main-only",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"gouri://*"},
				AllowedCommands: []string{"ping"},
			},
		},
	}

	app, err := NewApp(
		WithUserAgent("GouriFactoryTest/0.4"),
		WithOnNavigation(func(req core.NavigationRequest) bool { return true }),
		WithOnPageLoad(func(ev core.PageLoadEvent) {}),
		WithOnDownload(func(ev core.DownloadEvent) core.DownloadDecision { return core.DownloadDecision{} }),
		WithIPCPolicy(policy),
	)

	switch goruntime.GOOS {
	case "darwin", "windows":
		if err != nil {
			t.Fatalf("NewApp() with v0.4 options on %s failed: %v", goruntime.GOOS, err)
		}
		if app == nil {
			t.Fatalf("NewApp() returned nil app")
		}
	case "linux":
		if errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("NewApp() on linux returned ErrUnsupportedPlatform")
		}
	default:
		if !errors.Is(err, ErrUnsupportedPlatform) {
			t.Fatalf("NewApp() on %s error = %v, want ErrUnsupportedPlatform", goruntime.GOOS, err)
		}
	}
}
