// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/e2e/gate4/osinput"
)

// macOS has one bar for the application.
const perWindow = false

type native struct{ app application }

func sel(name string) objc.SEL { return objc.RegisterName(name) }

func sharedApplication() objc.ID {
	return objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
}

func submenu() objc.ID {
	return sharedApplication().Send(sel("mainMenu")).Send(sel("itemAtIndex:"), 0).Send(sel("submenu"))
}

func (n native) click(_ string, position int) (err error) {
	n.app.main(func() {
		sub := submenu()
		if sub == 0 {
			err = fmt.Errorf("the bar has no submenu")
			return
		}
		sub.Send(sel("performActionForItemAtIndex:"), position)
	})
	return err
}

func (n native) checked(_ string, position int) (on bool) {
	n.app.main(func() {
		on = objc.Send[int](submenu().Send(sel("itemAtIndex:"), position), sel("state")) == 1
	})
	return on
}

func (n native) focusPage(string, osinput.Injector) error {
	active := false
	n.app.main(func() {
		app := sharedApplication()
		app.Send(sel("activateIgnoringOtherApps:"), true)
		windows := app.Send(sel("windows"))
		for i := range objc.Send[int](windows, sel("count")) {
			w := windows.Send(sel("objectAtIndex:"), i)
			if title := w.Send(sel("title")); objc.Send[string](title, sel("UTF8String")) == "gouri menu main" {
				w.Send(sel("makeKeyAndOrderFront:"), 0)
			}
		}
	})
	time.Sleep(400 * time.Millisecond)
	n.app.main(func() { active = objc.Send[bool](sharedApplication(), sel("isActive")) })
	if !active {
		return fmt.Errorf("the application is not active")
	}
	return nil
}

// toFront is not needed: focusPage activates the application, which macOS allows.
func (native) toFront(string, osinput.Injector) error { return nil }

func front() string { return "macOS was not asked" }

// focusFrame is not needed: the bar gets each key that the page leaves alone.
func (native) focusFrame(string) bool { return false }

// popupOpen cannot be asked without a tap on the tracking of AppKit; the menu gets time instead.
func (native) popupOpen() bool { time.Sleep(700 * time.Millisecond); return true }

type rect struct{ x, y, width, height float64 }

// trayState describes what trayPlace has found.
func (n native) trayState() (state string) {
	n.app.main(func() {
		windows := sharedApplication().Send(sel("windows"))
		for i := range objc.Send[int](windows, sel("count")) {
			w := windows.Send(sel("objectAtIndex:"), i)
			if class := objc.Send[string](w.Send(sel("className")), sel("UTF8String")); strings.Contains(class, "StatusBarWindow") {
				last := sharedApplication().Send(sel("currentEvent")).Send(sel("window")) == w
				state += fmt.Sprintf("%s visible %t, of the last event %t, alpha %g, frame %v, %d references; ", class, objc.Send[bool](w, sel("isVisible")), last,
					objc.Send[float64](w, sel("alphaValue")), objc.Send[rect](w, sel("frame")), objc.Send[uint](w, sel("retainCount")))
			}
		}
	})
	return state
}

// trayShown says whether a status item is on the screen.
func (n native) trayShown() bool { return strings.Contains(n.trayState(), "visible true") }

// trayPlace is the middle of the status item, from the top left of the screen.
func (n native) trayPlace() (x, y float64, ok bool) {
	n.app.main(func() {
		screen := objc.ID(objc.GetClass("NSScreen")).Send(sel("screens")).Send(sel("objectAtIndex:"), 0)
		height := objc.Send[rect](screen, sel("frame")).height
		windows := sharedApplication().Send(sel("windows"))
		for i := range objc.Send[int](windows, sel("count")) {
			w := windows.Send(sel("objectAtIndex:"), i)
			if strings.Contains(objc.Send[string](w.Send(sel("className")), sel("UTF8String")), "StatusBarWindow") {
				r := objc.Send[rect](w, sel("frame"))
				x, y, ok = r.x+r.width/2, height-r.y-r.height/2, r.width > 0
			}
		}
	})
	return x, y, ok
}
