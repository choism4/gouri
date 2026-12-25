// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build windows || (darwin && !ios)

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"time"

	"github.com/choism4/gouri/e2e/gate4/osinput"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
)

func square() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{G: 200, A: 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// trayScript clicks a tray icon with the mouse, chooses from its menu with keys, gives it another menu and
// removes it inside of its own event.
func trayScript(l *log, n native, in osinput.Injector, item func(string, string) *menu.MenuItem) {
	make := func(name string) *menu.Menu {
		m := menu.New(menu.MenuOptions{ID: name, Items: []menu.Item{item("one", ""), item("two", "")}})
		m.OnEvent(func(e menu.Event) { l.add(name + " " + e.ID) })
		return m
	}
	onLeft := false
	icon, err := tray.New(tray.Options{ID: "tray", Tooltip: "menu-adapter", Icon: square(), Menu: make("tray menu"), MenuOnLeftClick: &onLeft})
	if err != nil {
		l.check("tray", err)
		return
	}
	icon.OnClick(func(e tray.Event) { l.add("tray " + string(e.Type) + " " + e.Button + " " + e.ButtonState) })
	there := func() bool { _, _, ok := n.trayPlace(); return ok }
	if err := until("the place of the tray icon", there); err != nil {
		l.check("tray", err)
		return
	}
	time.Sleep(time.Second)
	press := func(b osinput.Button) {
		x, y, _ := n.trayPlace()
		l.check("move", in.Move(x-2, y))
		time.Sleep(200 * time.Millisecond)
		l.check("mouse", in.Click(b, x, y, 1))
		time.Sleep(700 * time.Millisecond)
	}
	choose := func(steps int) {
		for range steps {
			l.check("down", in.Press(osinput.KeyDown, 0))
			time.Sleep(100 * time.Millisecond)
		}
		l.check("return", in.Press(osinput.KeyReturn, 0))
	}
	press(osinput.Left)
	l.expect("left click on the tray icon", "tray Click Left Down", "tray Click Left Up")
	press(osinput.Right)
	choose(2)
	l.expect("right click and a choice", rightClick("tray menu two")...)
	l.check("another menu", icon.SetMenu(make("new menu")))
	press(osinput.Right)
	choose(1)
	l.expect("another menu", rightClick("new menu one")...)

	icon.OnClick(func(e tray.Event) {
		if e.ButtonState == "Up" {
			l.check("remove", icon.Remove())
		}
	})
	press(osinput.Left)
	l.expect("removed by its own click", "tray Click Left Down", "tray Click Left Up")
	l.check("remove", until("the tray icon to leave the screen", func() bool { return !n.trayShown() }))
	// AppKit keeps the last event and with it the window that got it. That was the click, until another comes.
	l.check("focus", n.focusPage("gouri menu main", in))
	l.check("down", in.Press(osinput.KeyDown, 0))
	if err := until("the end of the tray icon", func() bool { return !there() }); err != nil {
		l.check("remove", fmt.Errorf("%w: %s", err, n.trayState()))
	}
}

// rightClick: on macOS the menu takes the release of the button.
func rightClick(then string) []string {
	if perWindow {
		return []string{"tray Click Right Down", "tray Click Right Up", then}
	}
	return []string{"tray Click Right Down", then}
}
