package portcommand_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/plugin/autostart"
	"github.com/choism4/gouri/pkg/plugin/cli"
	"github.com/choism4/gouri/pkg/plugin/deep_link"
	"github.com/choism4/gouri/pkg/plugin/global_shortcut"
	"github.com/choism4/gouri/pkg/plugin/http"
	"github.com/choism4/gouri/pkg/plugin/log"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/notification"
	"github.com/choism4/gouri/pkg/plugin/sql"
	"github.com/choism4/gouri/pkg/plugin/store"
	"github.com/choism4/gouri/pkg/plugin/tray"
	"github.com/choism4/gouri/pkg/plugin/updater"
	"github.com/choism4/gouri/pkg/plugin/upload"
	"github.com/choism4/gouri/pkg/plugin/websocket"
	"github.com/choism4/gouri/pkg/plugin/window_state"
)

// TestEveryPluginGivesWay to the port where that has a plugin of the same name, with the arguments and answers of Tauri.
func TestEveryPluginGivesWay(t *testing.T) {
	router := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(router); err != nil {
		t.Fatal(err)
	}
	arguments, err := cli.New(&cli.Config{})
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]plugin.RouterPlugin{
		"autostart": autostart.New(), "deep_link": deep_link.New(), "global_shortcut": global_shortcut.New(), "http": http.New(), "log": log.New(),
		"menu": menu.NewPlugin(), "notification": notification.New(), "sql": sql.New(), "store": store.New(), "tray": tray.NewPlugin(),
		"updater": updater.New(), "upload": upload.New(), "window_state": window_state.New(),
		"cli": arguments, "websocket": websocket.New(),
	}
	for name, p := range own {
		if err := p.RegisterOnRouter(router); err != nil {
			t.Fatal(name, err)
		}
	}
	// A new package with such a plugin has to be in the list above.
	files, err := filepath.Glob("../../pkg/plugin/*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if name := filepath.Base(filepath.Dir(f)); strings.Contains(string(text), ") RegisterOnRouter(") && own[name] == nil {
			t.Errorf("%s is not tested here", name)
		}
	}
	seen := map[string]bool{}
	for _, cmd := range router.Commands() {
		name, _, _ := strings.Cut(strings.TrimPrefix(cmd, "plugin:"), "|")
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
	for _, name := range []string{"app", "clipboard-manager", "dialog", "event", "fs", "menu", "notification", "opener", "os", "path", "process", "shell", "tray", "updater", "webview", "window", "window-state"} {
		if !seen[name] {
			t.Errorf("no command of %s was found", name)
		}
	}
	t.Log(len(router.Commands()), "commands of", len(seen), "plugins")
}
