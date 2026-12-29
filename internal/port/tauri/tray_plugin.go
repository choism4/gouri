// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/plugin.rs.

package tauri

import (
	"errors"
	"strings"

	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

// renamedString reads a string. expected is what the message calls it.
func renamedString(data []byte, dst *string, expected string) error {
	err := decodeJSON(data, dst)
	if err != nil {
		return errors.New(strings.TrimSuffix(err.Error(), "a string") + expected)
	}
	return nil
}

// pathBuf is PathBuf.
type pathBuf string

func (p *pathBuf) UnmarshalJSON(data []byte) error {
	return renamedString(data, (*string)(p), "path string")
}

// borrowedStr is &str.
type borrowedStr string

func (s *borrowedStr) UnmarshalJSON(data []byte) error {
	return renamedString(data, (*string)(s), "a borrowed string")
}

// TrayIconOptions are the options of the command new.
type TrayIconOptions struct {
	ID                   *string     `json:"id"`
	Menu                 *itemRef    `json:"menu"`
	Icon                 *jsImage    `json:"icon"`
	NativeIcon           *NativeIcon `json:"nativeIcon"`
	Tooltip              *string     `json:"tooltip"`
	Title                *string     `json:"title"`
	TempDirPath          *pathBuf    `json:"tempDirPath"`
	AutosaveName         *string     `json:"autosaveName"`
	IconAsTemplate       *bool       `json:"iconAsTemplate"`
	IconIsTemplate       *bool       `json:"iconIsTemplate"`
	MenuOnLeftClick      *bool       `json:"menuOnLeftClick"`
	ShowMenuOnLeftClick  *bool       `json:"showMenuOnLeftClick"`
	ShowMenuOnRightClick *bool       `json:"showMenuOnRightClick"`
}

func readTrayIconOptions(c *commandCall, w *Webview) (out TrayIconOptions) {
	if w.usesCore13() {
		c.arg("options", &out)
		return out
	}

	// The type name, field count and order are part of serde's wire
	// format. The older struct ignores the newer keys in a JSON object.
	type TrayIconOptions struct {
		ID                  *string  `json:"id"`
		Menu                *itemRef `json:"menu"`
		Icon                *jsImage `json:"icon"`
		Tooltip             *string  `json:"tooltip"`
		Title               *string  `json:"title"`
		TempDirPath         *pathBuf `json:"tempDirPath"`
		IconAsTemplate      *bool    `json:"iconAsTemplate"`
		MenuOnLeftClick     *bool    `json:"menuOnLeftClick"`
		ShowMenuOnLeftClick *bool    `json:"showMenuOnLeftClick"`
	}
	var old TrayIconOptions
	c.arg("options", &old)
	out.ID, out.Menu, out.Icon = old.ID, old.Menu, old.Icon
	out.Tooltip, out.Title, out.TempDirPath = old.Tooltip, old.Title, old.TempDirPath
	out.IconAsTemplate = old.IconAsTemplate
	out.MenuOnLeftClick, out.ShowMenuOnLeftClick = old.MenuOnLeftClick, old.ShowMenuOnLeftClick
	return out
}

// newTrayCommand is the command new. It takes handler, also when it fails.
func newTrayCommand(w *Webview, o TrayIconOptions, handler ipc.Channel) (any, error) {
	b := NewTrayIconBuilder()
	defer b.Close()
	if o.ID != nil {
		b.id = *o.ID
	}
	b.setListener(func(_ *TrayIcon, e TrayIconEvent) { _ = handler.SendValue(e) }, handler.Close)
	t := w.ResourcesTable()
	if o.Menu != nil {
		m, err := menuOf(t, *o.Menu)
		if err != nil {
			return nil, err
		}
		b.Menu(m)
	}
	if o.Icon != nil {
		icon, err := o.Icon.into(w)
		if err != nil {
			return nil, err
		}
		if o.IconIsTemplate != nil && *o.IconIsTemplate || o.IconAsTemplate != nil && *o.IconAsTemplate {
			b.IconTemplated(*icon)
		} else {
			b.Icon(*icon)
		}
	} else if o.NativeIcon != nil {
		b.NativeIcon(*o.NativeIcon)
	}
	b.attrs.Tooltip, b.attrs.Title, b.attrs.TempDirPath = o.Tooltip, o.Title, (*string)(o.TempDirPath)
	if o.AutosaveName != nil {
		b.AutosaveName(*o.AutosaveName)
	}
	if o.ShowMenuOnRightClick != nil {
		b.ShowMenuOnRightClick(*o.ShowMenuOnRightClick)
	}
	if o.Icon == nil && o.IconAsTemplate != nil && !w.usesCore13() {
		b.IconAsTemplate(*o.IconAsTemplate)
	}
	if o.MenuOnLeftClick != nil {
		b.ShowMenuOnLeftClick(*o.MenuOnLeftClick)
	}
	if o.ShowMenuOnLeftClick != nil {
		b.ShowMenuOnLeftClick(*o.ShowMenuOnLeftClick)
	}
	tray, rid, err := b.buildInner(w.AppHandle())
	if err != nil {
		return nil, err
	}
	defer tray.Close()
	return []any{rid, tray.ID()}, nil
}

// oneTray is a command for one tray icon, which is in the table of the application.
func oneTray(run func(c *commandCall) func(*TrayIcon) error) command {
	return command{run: func(c *commandCall) func() (any, error) {
		w, rid := c.webview(), c.rid()
		work := run(c)
		return func() (any, error) {
			t, err := resources.Get[*TrayIcon](w.AppHandle().ResourcesTable(), rid)
			if err != nil {
				return nil, err
			}
			return nil, work(t)
		}
	}}
}

// trayValue is a command that sets one value.
func trayValue[T any](key string, set func(*TrayIcon, T) error) command {
	return oneTray(func(c *commandCall) func(*TrayIcon) error {
		var value T
		c.arg(key, &value)
		return func(t *TrayIcon) error { return set(t, value) }
	})
}

func trayImageSetter(c *commandCall, set func(*TrayIcon, *image.Image) error) func(*TrayIcon) error {
	w := c.webview()
	var icon *jsImage
	c.arg("icon", &icon)
	return func(t *TrayIcon) error {
		img, err := icon.into(w)
		if err != nil {
			return err
		}
		return set(t, img)
	}
}

var trayCommands = map[string]command{
	"new": {run: func(c *commandCall) func() (any, error) {
		w := c.webview()
		options := readTrayIconOptions(c, w)
		var handler ipc.Channel
		if c.err == nil {
			c.item.Key = "handler"
			handler, c.err = ipc.ChannelFromCommand(c.item)
		}
		return func() (any, error) { return newTrayCommand(w, options, handler) }
	}},
	"get_by_id": {run: func(c *commandCall) func() (any, error) {
		w := c.webview()
		var id borrowedStr
		c.arg("id", &id)
		return func() (any, error) {
			if rid, ok := w.manager().Tray.TrayResourceByID(string(id)); ok {
				return rid, nil
			}
			return nil, nil
		}
	}},
	"remove_by_id": {run: func(c *commandCall) func() (any, error) {
		w := c.webview()
		var id borrowedStr
		c.arg("id", &id)
		return func() (any, error) {
			t := w.RemoveTrayByID(string(id))
			if t == nil {
				return nil, &Error{Kind: ErrKindAnyhow, Cause: errors.New("Can't find a tray associated with this id: " + string(id))}
			}
			t.Close()
			return nil, nil
		}
	}},
	"set_icon":                     oneTray(func(c *commandCall) func(*TrayIcon) error { return trayImageSetter(c, (*TrayIcon).SetIcon) }),
	"set_icon_templated":           oneTray(func(c *commandCall) func(*TrayIcon) error { return trayImageSetter(c, (*TrayIcon).SetIconTemplated) }),
	"set_native_icon":              trayValue("icon", (*TrayIcon).SetNativeIcon),
	"show_menu":                    oneTray(func(*commandCall) func(*TrayIcon) error { return (*TrayIcon).ShowMenu }),
	"set_show_menu_on_right_click": trayValue("onRight", (*TrayIcon).SetShowMenuOnRightClick),
	"set_menu": oneTray(func(c *commandCall) func(*TrayIcon) error {
		w := c.webview()
		var menu *itemRef
		c.arg("menu", &menu)
		return func(t *TrayIcon) error {
			if menu == nil {
				return t.SetMenu(nil)
			}
			m, err := menuOf(w.ResourcesTable(), *menu)
			if err != nil {
				return err
			}
			return t.SetMenu(m)
		}
	}),
	"set_tooltip":          trayValue("tooltip", (*TrayIcon).SetTooltip),
	"set_title":            trayValue("title", (*TrayIcon).SetTitle),
	"set_visible":          trayValue("visible", (*TrayIcon).SetVisible),
	"set_temp_dir_path":    trayValue("path", func(t *TrayIcon, path *pathBuf) error { return t.SetTempDirPath((*string)(path)) }),
	"set_icon_as_template": trayValue("asTemplate", (*TrayIcon).SetIconAsTemplate),
	"set_icon_with_as_template": oneTray(func(c *commandCall) func(*TrayIcon) error {
		w := c.webview()
		var icon *jsImage
		c.arg("icon", &icon)
		var asTemplate bool
		c.arg("asTemplate", &asTemplate)
		return func(t *TrayIcon) error {
			img, err := icon.into(w)
			if err != nil {
				return err
			}
			return t.SetIconWithAsTemplate(img, asTemplate)
		}
	}),
	"set_show_menu_on_left_click": trayValue("onLeft", (*TrayIcon).SetShowMenuOnLeftClick),
}

func trayPlugin() (*Plugin, error) {
	return &Plugin{Name: "tray", ExtendAPI: commandHandler(trayCommands)}, nil
}
