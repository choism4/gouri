//go:build (darwin && !ios) || windows || (linux && !android)

package tauri_test

import (
	"fmt"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/pkg/core"
	gourirt "github.com/choism4/gouri/pkg/runtime"
)

type traySetupApp struct {
	core.App
	handle *tauri.AppHandle
}

func (a traySetupApp) TauriHandle() any { return a.handle }

func TestSetupTrayIcon(t *testing.T) {
	guitest.Headless(t, "in-memory application, tray icon, menu and event loop")
	for _, a := range []core.App{nil, traySetupApp{}} {
		if gourirt.AddTrayIcon(a, gourirt.TrayIconOptions{}) == nil {
			t.Fatal("icon before startup")
		}
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		app := traySetupApp{handle: d.handle}
		for _, o := range []gourirt.TrayIconOptions{
			{IconData: []byte("bad")}, {DefaultWindowIcon: true, IconData: pngOf(pixels(1, 1, red))},
		} {
			if err := gourirt.AddTrayIcon(app, o); err == nil || len(d.native.Trays) != 0 {
				d.t.Error("bad image created a tray icon")
			}
		}
		id, title, tip, no := "status", "title", "tip", false
		opt := gourirt.TrayIconOptions{
			ID: &id, Title: &title, Tooltip: &tip, IconData: pngOf(pixels(3, 2, red)),
			IconAsTemplate: true, ShowMenuOnLeftClick: &no,
			Menu:        &gourirt.AppMenu{ID: "tray-actions", Items: []core.MenuItem{{ID: "inspect", Label: "Details"}}},
			OnMenuEvent: func(_ gourirt.MenuApp, id string) { d.note("menu %s", id) },
			OnTrayIconEvent: func(_ gourirt.TrayApp, e gourirt.TrayIconEvent) {
				d.note("%s %s %s %s", e.ID, e.Type, e.Button, e.ButtonState)
			},
		}
		if err := gourirt.AddTrayIcon(app, opt); err != nil {
			d.t.Fatal(err)
		}
		for _, stage := range []string{"first", "second"} {
			d.ok(gourirt.OnTrayIconEvent(app, func(_ gourirt.TrayApp, e gourirt.TrayIconEvent) {
				d.note("%s %s", stage, e.ID)
			}))
		}
		icon := d.handle.TrayByID("status")
		if icon == nil {
			d.t.Fatal("app resource table lost the setup tray icon")
		}
		icon.Close()
		native := d.native.Trays[0]
		if got := fmt.Sprint(native.Icon, native.Title, native.Tooltip, native.Template, native.Left, native.Visible, native.Menu()); got != "3x2 [255 0 0 255]titletiptrue false true [Details]" {
			d.t.Error(got)
		}
		d.in(func() {
			d.Call(func() {
				native.Send(tauri.TrayIconEventClick, tauri.MouseButtonLeft, tauri.MouseButtonStateUp)
				native.Menu().Click("Details")
			})
			d.events(4)
			d.want("first status", "second status", "status Click Left Up", "menu inspect")
			if removed := d.handle.RemoveTrayByID(id); removed == nil {
				d.t.Error("setup icon is missing")
			} else {
				removed.Close()
			}
			if other := d.handle.TrayByID(id); other != nil {
				other.Close()
				d.t.Error("removed icon still registered")
			}
		})
	})
}
