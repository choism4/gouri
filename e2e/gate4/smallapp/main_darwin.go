// Command smallapp does what traycontrol does with the public packages of Gouri: one window, one small page, one icon.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

type page struct{}

func (page) ServeAsset(string) ([]byte, string, error) {
	return []byte("<input autofocus>"), "text/html", nil
}

type dist struct{}

func (dist) ServeAsset(name string) ([]byte, string, error) {
	name = strings.Trim(name, "/")
	if name == "" {
		name = "index.html"
	}
	b, err := os.ReadFile(os.Getenv("APPDIR") + "/dist/" + name)
	kind := "text/html"
	if strings.HasSuffix(name, ".js") {
		kind = "text/javascript"
	}
	return b, kind, err
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	with := func(what string) bool { return strings.Contains(os.Getenv("WITH"), what) }
	opts := []gourirt.AppOption{gourirt.WithIPCPolicy(ipc.AllowAll())}
	router := ipc.NewRouter()
	for _, name := range []string{"gate4_obs", "gate4_reply", "gate4_sample_info"} {
		router.Bind(name, func(context.Context, json.RawMessage) (any, error) { return true, nil })
	}
	if with("page") {
		opts = append(opts, gourirt.WithAssetProvider("gouri", dist{}), gourirt.WithInitScript(ipc.BridgeScript()),
			gourirt.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
				return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
			}))
	} else {
		opts = append(opts, gourirt.WithAssetProvider("gouri", page{}))
	}
	if with("menu") {
		items := append(core.DefaultMenu("Gate4 Harness"), core.MenuItem{Label: "Harness", Submenu: []core.MenuItem{{ID: "gate4-accel", Label: "Harness Action", Accelerator: "CmdOrCtrl+Shift+K"}}})
		opts = append(opts, gourirt.WithMenu(items), gourirt.WithMenuHandler(func(string) {}))
	}
	app, err := gourirt.NewApp(opts...)
	check(err)
	if with("config") {
		raw, err := os.ReadFile(os.Getenv("APPDIR") + "/gouri.conf.json")
		check(err)
		cfg, err := core.ParseConfig(raw)
		check(err)
		check(app.Configure(cfg))
	} else {
		_, err = app.CreateWindow(core.WindowOptions{Label: "main", Width: 900, Height: 640})
		check(err)
	}
	var keep *tray.TrayIcon
	go func() {
		ms, err := strconv.Atoi(os.Getenv("AFTER"))
		if err != nil {
			ms = 1500
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		check(app.(interface{ FocusWindow(string) error }).FocusWindow("main"))
		time.Sleep(200 * time.Millisecond)
		m := menu.New(menu.MenuOptions{ID: "m", Items: []menu.Item{
			menu.NewMenuItem(menu.MenuItemOptions{ID: "a", Text: "Open"}), menu.NewMenuItem(menu.MenuItemOptions{ID: "b", Text: "Check"}), menu.NewMenuItem(menu.MenuItemOptions{ID: "c", Text: "Quit"}),
		}})
		left := true
		keep, err = tray.New(tray.Options{ID: "t", Title: "G4", Tooltip: "Gate 4", Menu: m, MenuOnLeftClick: &left})
		check(err)
		keep.OnEvent(func(e tray.Event) {
			if string(e.Type) == "Click" {
				fmt.Println("Click {", e.Button, e.ButtonState)
			} else {
				fmt.Println(e.Type, "{")
			}
		})
	}()
	check(app.Run())
}
