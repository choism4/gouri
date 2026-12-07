package runtime

import (
	"context"
	"errors"
	"log/slog"
	goruntime "runtime"
	"testing"
	"time"
)

func TestNewAppPlatformFactory(t *testing.T) {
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
