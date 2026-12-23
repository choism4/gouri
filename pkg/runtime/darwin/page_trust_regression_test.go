//go:build darwin

package darwin

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

func init() { registerNativeScenario("page_trust", scenarioPageTrust) }

func scenarioPageTrust(app *App, _ *slog.Logger) error {
	pages := &guitest.PageTrust{FramesReport: true}
	WithLogger(slog.New(slog.NewJSONHandler(pages, nil)))(app)
	WithAssetProvider("gouri", pages.Assets())(app)
	pages.Bind(func(cmd string, h func(context.Context, json.RawMessage) (any, error)) { app.Bind(cmd, h) })
	w, err := app.CreateWindow(core.WindowOptions{Label: "pages", Width: 320, Height: 200})
	if err != nil {
		return err
	}
	if err := pages.Check(w.(*Window)); err != nil {
		return fmt.Errorf("%w; log: %s", err, pages.Log())
	}
	return nil
}

// Checks in a real WKWebView which pages may call the application.
func TestDarwinOwnPagesInAWebView(t *testing.T) {
	runNativeScenario(t, "page_trust")
}
