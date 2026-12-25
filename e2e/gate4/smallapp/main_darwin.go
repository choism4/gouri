// Command smallapp does what traycontrol does with the public packages of Gouri: one window, one small page, one icon.
package main

import (
	"fmt"
	"os"
	"strconv"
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

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	app, err := gourirt.NewApp(gourirt.WithIPCPolicy(ipc.AllowAll()), gourirt.WithAssetProvider("gouri", page{}))
	check(err)
	_, err = app.CreateWindow(core.WindowOptions{Label: "main", Width: 900, Height: 640})
	check(err)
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
