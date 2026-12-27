package desktopadapter

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
)

func TestIsolationStartup(t *testing.T) {
	stop := errors.New("observed pattern before window creation")
	for _, embedded := range []bool{false, true} {
		app := &App{opts: Options{
			Settings: Settings{GOOS: "linux"},
			Logger:   slog.Default(),
			Thread:   func() (uint64, bool) { return 1, true },
			Builder:  func(rt.RuntimeType) *tauri.Builder { return nil },
			Connect: []func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error){
				func(_ *tauri.Builder, c *tauri.Context, _ Application) (*tauri.Builder, error) {
					if c.Pattern.Kind != tauri.PatternIsolation || !strings.HasPrefix(c.Pattern.Schema, "isolation-") {
						t.Error("isolation not active")
					}
					return nil, stop
				},
			},
		}}
		cfg := core.Config{Identifier: "app.example.notes"}
		cfg.App.Security.Pattern = json.RawMessage(`{"use":"isolation","options":{"dir":"guard"}}`)
		if embedded {
			cfg.App.Security.Isolation = &core.IsolationPage{HTML: []byte("guard")}
		}
		if err := app.Configure(cfg); err != nil {
			t.Fatal(err)
		}
		err := app.build()
		if embedded && !errors.Is(err, stop) {
			t.Fatal(err)
		}
		if !embedded && (err == nil || !strings.Contains(err.Error(), "missing isolation page")) {
			t.Fatalf("missing iframe: %v", err)
		}
	}
}
