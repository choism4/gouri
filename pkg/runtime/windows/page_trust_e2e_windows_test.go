//go:build windows

package windows

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/core"
)

// Checks in a real WebView2 which pages may call the application.
func TestE2EOwnPagesInAWebView(t *testing.T) {
	guitest.Require(t)
	pages := &guitest.PageTrust{}
	h := startE2EApp(t, WithLogger(slog.New(slog.NewJSONHandler(pages, nil))), WithAssetProvider("gouri", pages.Assets()))
	pages.Bind(func(cmd string, fn func(context.Context, json.RawMessage) (any, error)) { h.app.Bind(cmd, fn) })
	w := h.openWindow(t, "main", "<!doctype html>", core.WindowOptions{})
	if err := pages.Check(w); err != nil {
		t.Fatalf("%v\n%s", err, pages.Log())
	}
}
