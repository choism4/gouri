// SPDX-License-Identifier: Apache-2.0 OR MIT

package main

import (
	"fmt"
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

// focusFrame is not needed: the bar sees each key before the page.
func (native) focusFrame(string) bool { return false }

// popupOpen cannot be asked without a tap on the tracking of AppKit; the menu gets time instead.
func (native) popupOpen() bool { time.Sleep(700 * time.Millisecond); return true }
