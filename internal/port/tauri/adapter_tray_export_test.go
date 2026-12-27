// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon"
)

// MemoryTray is a tray icon of MemoryMenus.
type MemoryTray struct {
	s              *MemoryMenus
	id             string
	menu           muda.ContextMenu
	Icon           string // width, height and the first pixel
	Title, Tooltip string
	Template, Left bool
	Visible        bool
	Closed         bool
}

type memoryTrays struct{ *MemoryMenus }

type memoryTrayImage string

func (memoryTrayImage) Close()           {}
func (i memoryTrayImage) String() string { return string(i) }

func (s memoryTrays) IconFromRGBA(rgba []byte, width, height uint32) (trayicon.PlatformIcon, trayicon.BadIcon) {
	return memoryTrayImage(fmt.Sprintf("%dx%d %v", width, height, rgba[:4])), nil
}

func (s memoryTrays) NewTrayIcon(id trayicon.TrayIconId, a trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	s.check("new tray icon")
	if err := s.FailTray; err != nil {
		s.FailTray = nil
		return nil, err
	}
	t := &MemoryTray{s: s.MemoryMenus, id: id.Value, Template: a.IconIsTemplate, Left: a.MenuOnLeftClick, Visible: true}
	_ = t.SetIcon(a.Icon)
	_ = t.SetMenu(a.Menu)
	_ = t.SetTooltip(a.Tooltip)
	t.SetTitle(a.Title)
	s.Trays = append(s.Trays, t)
	return t, nil
}

func (t *MemoryTray) check(what string) {
	t.s.check(what)
	if t.Closed {
		t.s.T.Errorf("%s on a tray icon that is released", what)
	}
}

func (t *MemoryTray) SetNativeIcon(icon *muda.NativeIconValue) error {
	t.check("native icon")
	t.Icon = ""
	if icon != nil {
		t.Icon = icon.FreedesktopName(false)
	}
	return nil
}

func (t *MemoryTray) SetIcon(icon *trayicon.Icon) error {
	t.check("icon")
	if t.Icon = ""; icon != nil {
		t.Icon = string(icon.Inner().(memoryTrayImage))
	}
	return nil
}
func (t *MemoryTray) SetMenu(menu muda.ContextMenu) error {
	t.check("menu")
	if t.s.Os == muda.TargetOSLinux && menu == nil {
		return nil // the indicator keeps its menu
	}
	if err := t.s.FailTray; err != nil {
		t.s.FailTray = nil
		return err
	}
	old := t.menu
	if t.menu = nil; menu != nil {
		t.menu = menu.CloneContextMenu()
	}
	if old != nil {
		old.Close()
	}
	return nil
}
func (t *MemoryTray) SetTooltip(text *string) error {
	t.check("tooltip")
	if t.Tooltip = ""; text != nil {
		t.Tooltip = *text
	}
	return nil
}
func (t *MemoryTray) SetTitle(text *string) {
	t.check("title")
	if t.Title = ""; text != nil {
		t.Title = *text
	}
}
func (t *MemoryTray) SetVisible(visible bool) error {
	t.check("visible")
	t.Visible = visible
	return nil
}
func (t *MemoryTray) SetTempDirPath(*string)          {}
func (t *MemoryTray) SetIconAsTemplate(template bool) { t.check("template"); t.Template = template }
func (t *MemoryTray) SetIconWithAsTemplate(icon *trayicon.Icon, template bool) error {
	t.Template = template
	return t.SetIcon(icon)
}
func (t *MemoryTray) SetShowMenuOnLeftClick(enable bool) { t.check("left"); t.Left = enable }
func (t *MemoryTray) SetShowMenuOnRightClick(bool)       {}
func (t *MemoryTray) ShowMenu()                          {}
func (t *MemoryTray) Rect() (trayicon.Rect, bool)        { return trayicon.Rect{}, false }
func (t *MemoryTray) Close() {
	t.check("close")
	t.Closed = true
	if t.menu != nil {
		t.menu.Close()
	}
}

// Menu is what the tray icon opens, nil for nothing.
func (t *MemoryTray) Menu() *MemoryMenu {
	if t.menu == nil {
		return nil
	}
	return memoryMenuOf(t.menu)
}

// Send is what the systems do with the mouse. The event goes through the event loop, as in App.
func (t *MemoryTray) Send(kind TrayIconEventType, button MouseButton, state MouseButtonState) {
	t.s.check("event")
	_ = t.s.send.SendEvent(trayIconEventFrom(trayicon.TrayIconEvent{
		Kind: kind, Id: trayicon.NewTrayIconId(t.id), Button: button, ButtonState: state,
		Position: dpi.PhysicalPositionF64{X: 10, Y: 20},
		Rect:     trayicon.Rect{Position: dpi.PhysicalPositionF64{X: 1, Y: 2}, Size: dpi.PhysicalSize{Width: 3, Height: 4}},
	}))
}

// TrayManagerIsEmpty says that the port knows no tray icon.
func TrayManagerIsEmpty(h *AppHandle) bool {
	m := &h.manager().Tray
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.icons) == 0
}
