// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The public tray package on internal/desktopadapter and the tray icons of the port, down to tray icons in
// memory.

package tauri_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/event"
	wryrt "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
)

// forTest is what pkg/plugin/tray does. Its queue is private, so here each event is
// handled on the way.
type forTest struct {
	*desktopadapter.Trays
	d *menuDesk
}

func (b forTest) Create(icon *tray.TrayIcon) (uintptr, error) {
	return b.Trays.Create(icon, func(e tray.Event) {
		text := fmt.Sprint(e.ID, " ", e.Type)
		if e.Button != "" {
			text += " " + e.Button
		}
		if e.ButtonState != "" {
			text += " " + e.ButtonState
		}
		if e.Position == nil || *e.Position != (tray.Position{X: 10, Y: 20}) || e.Rect == nil ||
			*e.Rect != (tray.Rect{Position: tray.Position{X: 1, Y: 2}, Size: tray.Size{Width: 3, Height: 4}}) {
			b.d.t.Error("the place of", text, e.Position, e.Rect)
		}
		b.d.note("%s", text)
	}, nil)
}

func (d *menuDesk) tray(o tray.Options) (*tray.TrayIcon, *tauri.MemoryTray) {
	d.t.Helper()
	o.Backend = forTest{d.trays, d}
	icon, err := tray.New(o)
	if err != nil {
		d.t.Fatal(err)
	}
	return icon, d.native.Trays[len(d.native.Trays)-1]
}

func pixels(width, height int, c color.Color) image.Image {
	img := image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{c, color.Black})
	return img
}

func pngOf(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

var red = color.NRGBA{R: 255, A: 255}

func TestAdapterTray(t *testing.T) {
	guitest.Headless(t, "tray icons, menus and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		no := false
		m := d.menu("m", item("a"))
		icon, native := d.tray(tray.Options{ID: "same", Title: "title", Tooltip: "tip", Icon: pngOf(pixels(3, 2, red)),
			IconAsTemplate: true, Menu: m, MenuOnLeftClick: &no, Visible: &no})
		if got := fmt.Sprint(native.Icon, native.Title, native.Tooltip, native.Template, native.Left, native.Visible, native.Menu()); got !=
			"3x2 [255 0 0 255]titletiptrue false false [a]" {
			t.Error(got)
		}
		if known := d.handle.TrayByID("same"); known == nil {
			t.Error("a page does not find the icon by its id")
		} else {
			known.Close()
		}
		var b bytes.Buffer
		_ = gif.Encode(&b, pixels(1, 1, red), nil)
		d.ok(icon.SetTitle("T"), icon.SetTooltip(""), icon.SetIcon(b.Bytes()), icon.SetVisible(true), icon.SetShowMenuOnLeftClick(true))
		template := fmt.Sprint(native.Template)
		if got := fmt.Sprint(native.Icon, native.Title, native.Tooltip, native.Left, native.Visible); got != "1x1 [255 0 0 255]T"+fmt.Sprint(d.native.Os != muda.TargetOSLinux, true) || template != "true" {
			t.Error(got, template)
		}
		d.ok(icon.SetIconAsTemplate(false))
		if native.Template && d.macOS {
			t.Error("still a template")
		}
		if err := icon.SetIcon([]byte("no image")); err == nil || native.Icon != "1x1 [255 0 0 255]" {
			t.Error("a bad image:", err, native.Icon)
		}
		// Two icons with the same public id are two icons.
		_, other := d.tray(tray.Options{ID: "same"})
		d.in(func() {
			d.Call(func() {
				native.Send(tauri.TrayIconEventEnter, tauri.MouseButtonLeft, tauri.MouseButtonStateUp)
				native.Send(tauri.TrayIconEventMove, tauri.MouseButtonLeft, tauri.MouseButtonStateUp)
				native.Send(tauri.TrayIconEventClick, tauri.MouseButtonLeft, tauri.MouseButtonStateDown)
				native.Send(tauri.TrayIconEventClick, tauri.MouseButtonLeft, tauri.MouseButtonStateUp)
				native.Send(tauri.TrayIconEventDoubleClick, tauri.MouseButtonRight, tauri.MouseButtonStateUp)
				native.Send(tauri.TrayIconEventLeave, tauri.MouseButtonLeft, tauri.MouseButtonStateUp)
			})
			d.events(6)
			d.want("same Enter", "same Move", "same Click Left Down", "same Click Left Up", "same DoubleClick Right", "same Leave")
			d.Call(func() { native.Menu().Click("a") })
			d.events(1)
			d.want("m a")
			d.ok(icon.Remove(), icon.Remove())
			if !native.Closed || other.Closed {
				t.Error("closed:", native.Closed, other.Closed)
			}
			d.Call(func() { native.Send(tauri.TrayIconEventMove, tauri.MouseButtonLeft, tauri.MouseButtonStateUp) })
			d.events(0)
			d.want()
		})
		if !tauri.TrayManagerIsEmpty(d.handle) {
			t.Error("the port still knows a tray icon")
		}
	})
}

func TestAdapterTrayMenu(t *testing.T) {
	guitest.Headless(t, "tray icons, menus and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		m := d.menu("m", item("a"))
		icon, err := tray.New(tray.Options{Menu: m})
		if err != nil {
			d.t.Fatal(err)
		}
		native := d.native.Trays[len(d.native.Trays)-1]
		shows := func(want string) {
			t.Helper()
			if got := fmt.Sprint(native.Menu()); got != want {
				t.Errorf("the tray icon has %s, want %s", got, want)
			}
		}
		b := item("b")
		d.ok(m.Append(b), b.SetText("B"), m.SetAsAppMenu())
		shows("[a, B]")
		d.shows("main", "[a, B]")
		d.ok(m.Destroy()) // the icon has a native menu of its own
		shows("[a, B]")
		other := d.menu("other", item("c"))
		d.ok(icon.SetMenu(other))
		shows("[c]")
		if icon.Menu() != other {
			d.t.Error("the tray did not publish the installed menu")
		}
		if d.ok(icon.SetMenu(nil)); native.Menu() != nil && fmt.Sprint(native.Menu()) != "[]" {
			t.Error("still a menu:", native.Menu())
		}
		d.ok(icon.SetMenu(m))
		shows("[a, B]")
		d.native.Fail = errors.New("no room")
		if err := icon.SetMenu(d.menu("bad", item("x"))); err == nil {
			t.Error("no error")
		}
		shows("[a, B]")
		d.native.FailTray = errors.New("no room")
		if err := icon.SetMenu(d.menu("bad", item("x"))); err == nil {
			t.Error("no error")
		}
		shows("[a, B]")
		if icon.Menu() != m {
			d.t.Error("a failed replacement changed the tray menu")
		}
		// The next handler sees the icon gone, and nothing is released twice.
		m.OnEvent(func(menu.Event) { d.ok(icon.Remove(), m.Destroy()); d.note("removed") })
		d.in(func() {
			d.Call(func() { native.Menu().Click("a") })
			d.events(2)
			d.want("m a", "removed")
			if !native.Closed {
				t.Error("the icon is still there")
			}
		})
	})
}

func TestAdapterTrayErrors(t *testing.T) {
	guitest.Headless(t, "tray icons, menus and an event loop in memory")
	alone := forTest{Trays: &desktopadapter.Trays{}}
	if _, err := tray.New(tray.Options{Backend: alone}); !errors.Is(err, desktopadapter.ErrNoApplication) {
		t.Error(err)
	}
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		backend := forTest{d.trays, d}
		if _, err := tray.New(tray.Options{Backend: backend, Icon: []byte("no image")}); err == nil || !strings.Contains(err.Error(), "decode") {
			t.Error(err)
		}
		m := d.menu("m", item("a"))
		d.native.FailTray = errors.New("no room")
		if _, err := tray.New(tray.Options{Backend: backend, Menu: m}); err == nil || !strings.Contains(err.Error(), "no room") {
			t.Error(err)
		}
		icon, _ := d.tray(tray.Options{Menu: m})
		if err := d.trays.SetTitle(12345, "x"); err == nil {
			t.Error("a handle that does not exist")
		}
		d.in(func() {})
		d.ok(icon.Remove()) // the end has done it
	})
}

// Without menus there is nothing that tray icons could open.
func TestAdapterTrayNeedsMenus(t *testing.T) {
	guitest.Headless(t, "nothing is made")
	_, err := desktopadapter.New(func() (desktopadapter.Options, error) {
		o := desktopadapter.Options{Trays: &desktopadapter.Trays{}, Thread: func() (uint64, bool) { return 1, true }}
		o.Windows = desktopadapter.Factory{}.Build
		o.Runtime = wryrt.Type{System: newMemorySystem(wryrt.OSLinux)}
		return o, nil
	})
	if !errors.Is(err, desktopowner.ErrUnavailable) || !strings.Contains(err.Error(), "menus") {
		t.Error(err)
	}
}

// What a page makes with @tauri-apps/api belongs to the port, whose plugins answer it. The events that
// pkg/plugin/menu and pkg/plugin/tray promise come for it too, and never for a public menu.
func TestAdapterMenuAndTrayOfAPage(t *testing.T) {
	guitest.Headless(t, "tray icons, menus and an event loop in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		for _, name := range []string{"menu", "tray"} {
			if !tauri.HasPlugin(d.handle, name) {
				t.Errorf("a page has no %s", name)
			}
		}
		for _, name := range []string{menu.EventMenuEvent, tray.EventTrayEvent} {
			if _, err := d.handle.ListenAny(name, func(e event.Event) {
				var told struct{ ID, Type string }
				d.ok(json.Unmarshal([]byte(e.Payload()), &told))
				d.note("told %s %s", told.ID, told.Type)
			}); err != nil {
				t.Fatal(err)
			}
		}
		first, err := tauri.NewMenuItemWithID(d.handle, "first", "first", true, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer first.Close()
		m, err := tauri.NewMenuWithItems(d.handle, first)
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		b := tauri.NewTrayIconBuilderWithID("of-a-page")
		b.Menu(m)
		icon, err := b.Build(d.handle)
		if err != nil {
			t.Fatal(err)
		}
		defer icon.Close()
		native := d.native.Trays[len(d.native.Trays)-1]
		_, own := d.tray(tray.Options{ID: "own", Menu: d.menu("m", item("a"))})
		d.in(func() {
			d.Call(func() { native.Send(tauri.TrayIconEventClick, tauri.MouseButtonLeft, tauri.MouseButtonStateUp) })
			d.events(1)
			d.want("told of-a-page Click")
			d.Call(func() { native.Menu().Click("first") })
			d.events(1)
			d.want("told first ")
			d.Call(func() { own.Menu().Click("a") })
			d.events(1)
			d.want("m a")
		})
	})
}

func TestPageMenuIDCannotActivateGoItem(t *testing.T) {
	guitest.Headless(t, "menu events in memory")
	withMenus(t, func(d *menuDesk) {
		d.create("main")
		own := d.menu("go", item("save"))
		_, err := own.NativeHandle()
		d.ok(err)
		_, err = d.handle.ListenAny(menu.EventMenuEvent, func(e event.Event) {
			var v menu.Event
			d.ok(json.Unmarshal([]byte(e.Payload()), &v))
			d.note("page %s", v.ID)
		})
		d.ok(err)
		row, err := tauri.NewMenuItemWithID(d.handle, "gouri-menu-2", "Page", true, nil)
		if err != nil {
			d.t.Fatal(err)
		}
		defer row.Close()
		page, err := tauri.NewMenuWithItems(d.handle, row)
		if err != nil {
			d.t.Fatal(err)
		}
		defer page.Close()
		d.native.Shown = func(m *tauri.MemoryMenu, _, _ string) { m.Click("Page") }
		d.in(func() {
			d.ok(page.Popup(d.handle.GetWindow("main")))
			d.events(1)
			d.want("page gouri-menu-2")
		})
	})
}
