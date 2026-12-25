package portcommand_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
)

// TestEveryPluginOfTheCoreGivesWay: the port has these plugins too, with the arguments and answers of Tauri.
func TestEveryPluginOfTheCoreGivesWay(t *testing.T) {
	router := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(router); err != nil {
		t.Fatal(err)
	}
	for _, p := range []plugin.RouterPlugin{menu.NewPlugin(), tray.NewPlugin()} {
		if err := p.RegisterOnRouter(router); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"app", "event", "image", "menu", "path", "resources", "tray", "webview", "window"}
	seen := map[string]bool{}
	for _, cmd := range router.Commands() {
		name, _, _ := strings.Cut(strings.TrimPrefix(cmd, "plugin:"), "|")
		if !slices.Contains(names, name) {
			continue
		}
		seen[name] = true
		ran := false
		ctx, _ := portcommand.With(context.Background(), cmd, true, func(context.Context, json.RawMessage) (any, bool, error) {
			ran = true
			return "from the port", true, nil
		})
		if resp := router.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage("{}")}); !ran || resp.Data != "from the port" {
			t.Errorf("%s: the port ran it: %v, %+v", cmd, ran, resp)
		}
	}
	for _, name := range []string{"app", "event", "menu", "path", "tray", "webview", "window"} {
		if !seen[name] {
			t.Errorf("no command of %s was found", name)
		}
	}
}
