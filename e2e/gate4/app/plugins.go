package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/choism4/gouri/pkg/plugin/global_shortcut"
	"github.com/choism4/gouri/pkg/plugin/menu"
	"github.com/choism4/gouri/pkg/plugin/tray"
)

// Tray and global-shortcut fixtures for the macOS plugin scenarios. They are created
// on demand by driver ops (after the run loop is up), so scenarios that do not use
// them see the same app as before.
//
// Native observations:
//
//	{"event":"tray","data":<tray.Event>}             every tray icon event
//	{"event":"tray-menu","data":{"id":...}}          a tray menu item was chosen
//	{"event":"shortcut","data":<ShortcutEvent>}      a global shortcut fired
type pluginFixtures struct {
	mu        sync.Mutex
	tray      *tray.TrayIcon
	trayMenu  *menu.Menu
	trayCheck *menu.CheckMenuItem
	shortcuts *global_shortcut.Plugin
}

// TrayMenuItemIDs are the tray menu's items, top to bottom.
var trayMenuItemIDs = []string{"tray-open", "tray-check"}

func (h *harness) pluginOp(op string, args json.RawMessage) (any, bool, error) {
	f := &h.plugins
	switch op {
	case "tray-create":
		var a struct {
			ShowMenuOnLeftClick bool `json:"showMenuOnLeftClick"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, true, err
		}
		return nil, true, h.createTray(a.ShowMenuOnLeftClick)
	case "tray-rect":
		x, y, w, hgt, err := h.trayRect()
		if err != nil {
			return nil, true, err
		}
		return map[string]any{"x": x, "y": y, "w": w, "h": hgt}, true, nil
	case "tray-set-left-menu":
		var a struct {
			On bool `json:"on"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, true, err
		}
		t, err := f.trayIcon()
		if err != nil {
			return nil, true, err
		}
		// Asserted at run time, not compile time: the crash check builds this app against
		// older runtimes that predate the setter.
		setter, ok := any(t).(interface{ SetShowMenuOnLeftClick(bool) error })
		if !ok {
			return nil, true, errors.New("tray: SetShowMenuOnLeftClick is not available in this runtime")
		}
		return nil, true, setter.SetShowMenuOnLeftClick(a.On)
	case "tray-pointer":
		entered, exited, err := h.trayPointer()
		if err != nil {
			return nil, true, err
		}
		return map[string]int{"entered": entered, "exited": exited}, true, nil
	case "tray-title":
		var a struct {
			Title string `json:"title"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, true, err
		}
		t, err := f.trayIcon()
		if err != nil {
			return nil, true, err
		}
		return nil, true, t.SetTitle(a.Title)
	case "tray-prepend":
		// Rebuilds the installed tray menu, the operation that used to free the menu's
		// click target while the status item still showed the old items.
		var a struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, true, err
		}
		f.mu.Lock()
		m := f.trayMenu
		f.mu.Unlock()
		if m == nil {
			return nil, true, errors.New("tray not created")
		}
		return nil, true, m.Prepend(menu.NewMenuItem(menu.MenuItemOptions{ID: a.ID, Text: a.Text}))
	case "tray-check-state":
		f.mu.Lock()
		c := f.trayCheck
		f.mu.Unlock()
		if c == nil {
			return nil, true, errors.New("tray not created")
		}
		return map[string]any{"checked": c.IsChecked()}, true, nil
	case "shortcut-register", "shortcut-unregister":
		var a struct {
			Shortcut string `json:"shortcut"`
		}
		if err := decodeArgs(args, &a); err != nil {
			return nil, true, err
		}
		f.mu.Lock()
		if f.shortcuts == nil {
			f.shortcuts = global_shortcut.New()
		}
		p := f.shortcuts
		f.mu.Unlock()
		if op == "shortcut-unregister" {
			return nil, true, p.Unregister(a.Shortcut)
		}
		return nil, true, p.RegisterShortcut(a.Shortcut, func(ev global_shortcut.ShortcutEvent) {
			h.native("shortcut", ev)
		})
	}
	return nil, false, nil
}

func decodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}

func (f *pluginFixtures) trayIcon() (*tray.TrayIcon, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tray == nil {
		return nil, errors.New("tray not created")
	}
	return f.tray, nil
}

func (h *harness) createTray(showMenuOnLeftClick bool) error {
	f := &h.plugins
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tray != nil {
		return errors.New("tray already created")
	}
	check := menu.NewCheckMenuItem(menu.CheckMenuItemOptions{ID: trayMenuItemIDs[1], Text: "Gate4 Check"})
	m := menu.New(menu.MenuOptions{ID: "gate4-tray-menu", Items: []menu.Item{
		menu.NewMenuItem(menu.MenuItemOptions{ID: trayMenuItemIDs[0], Text: "Gate4 Open"}),
		check,
	}})
	onLeft := showMenuOnLeftClick
	t, err := tray.New(tray.Options{ID: "gate4-tray", Title: "G4", Tooltip: "Gate 4", Menu: m, MenuOnLeftClick: &onLeft})
	if err != nil {
		return fmt.Errorf("tray.New: %w", err)
	}
	// Runtimes with hover events deliver every tray event through OnEvent and only
	// clicks through OnClick; older ones (as built by the crash check) only have OnClick.
	if sub, ok := any(t).(interface{ OnEvent(func(tray.Event)) }); ok {
		sub.OnEvent(func(ev tray.Event) { h.native("tray", ev) })
	} else {
		t.OnClick(func(ev tray.Event) { h.native("tray", ev) })
	}
	t.OnMenuItemClick(func(ev menu.Event) { h.native("tray-menu", ev) })
	f.tray, f.trayMenu, f.trayCheck = t, m, check
	return nil
}
