// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// MemoryMenus is a menu system whose menus are lists. A click does what the systems do.
type MemoryMenus struct {
	T      testing.TB
	Os     muda.TargetOS
	Thread func() bool // on the main thread

	Main *MemoryMenu            // the bar of the application
	Bars map[string]*MemoryMenu // of the windows
	// Roles has the Window and the Help menu.
	Roles map[string]*MemoryMenu
	// Shown runs while a context menu is open.
	Shown func(menu *MemoryMenu, window, place string)
	// Inits counts what was put on a bar.
	Inits int
	Fail  error // of the next Attach
	// Trays are all tray icons that were made, also the closed ones.
	Trays    []*MemoryTray
	FailTray error // of the next tray icon or SetMenu of one

	send rt.EventLoopProxy
	now  string // the window that is being used
	mu   sync.Mutex
	open map[*MemoryMenu]bool
}

// MemoryMenu is a menu, a submenu or an item.
type MemoryMenu struct {
	s                *MemoryMenus
	click            muda.MenuItemAction
	Rows             []*MemoryMenu
	Label            string
	Enabled, Checked bool
	Key              string
	Role             string
}

// ManageMenus makes b use s, and tells the port which system it is on.
func ManageMenus(t testing.TB, b *Builder, s *MemoryMenus) (*Builder, error) {
	windowGOOS = map[muda.TargetOS]string{muda.TargetOSMacOS: "darwin", muda.TargetOSWindows: "windows", muda.TargetOSLinux: "linux"}[s.Os]
	s.Bars, s.Roles, s.open = map[string]*MemoryMenu{}, map[string]*MemoryMenu{}, map[*MemoryMenu]bool{}
	b, err := b.EnableMacOSDefaultMenu(false)
	if err != nil {
		return nil, err
	}
	var system menuSystem = memoryBars{s}
	if s.Os == muda.TargetOSMacOS {
		system = memoryMain{s}
	}
	if b, err = BuilderManage(b, menuSystemState{system}); err != nil {
		return nil, err
	}
	if b, err = BuilderManage(b, traySystemState{memoryTrays{s}}); err != nil {
		return nil, err
	}
	return b.Plugin(&Plugin{Name: "memory-menus", Initialize: func(h *AppHandle, _ json.RawMessage) error {
		// As App does with the events of muda, which has one receiver for the life of the process.
		s.send = h.RuntimeHandle().CreateProxy()
		return nil
	}})
}

// HasPlugin says whether a plugin is registered.
func HasPlugin(h *AppHandle, name string) bool {
	return slices.ContainsFunc(h.core.plugins.snapshot(), func(p *Plugin) bool { return p.Name == name })
}

// Left is the number of native objects that are not released.
func (s *MemoryMenus) Left() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

func (s *MemoryMenus) check(what string) {
	if !s.Thread() {
		s.T.Errorf("%s is not on the main thread", what)
	}
}

func (s *MemoryMenus) add(a muda.MenuItemAction) *MemoryMenu {
	s.check("new")
	m := &MemoryMenu{s: s, click: a}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open[m] = true
	return m
}

func (s *MemoryMenus) targetOS() muda.TargetOS                                 { return s.Os }
func (s *MemoryMenus) AppName() (string, bool)                                 { return "", false }
func (s *MemoryMenus) DispatchOnMainThread(fn func())                          { fn() }
func (s *MemoryMenus) NewMenu() (muda.PlatformMenu, error)                     { return s.add(muda.MenuItemAction{}), nil }
func (s *MemoryMenus) NewMenuItem(a muda.MenuItemAction) muda.PlatformMenuItem { return s.add(a) }
func (s *MemoryMenus) NewSubmenu(a muda.MenuItemAction) (muda.PlatformMenuItem, error) {
	return s.add(a), nil
}
func (s *MemoryMenus) IconFromRGBA(rgba []byte, width, height uint32) (muda.PlatformIcon, muda.BadIcon) {
	if _, bad := muda.NewRgbaIconFromRGBA(rgba, width, height); bad != nil {
		return nil, bad
	}
	return memoryTrayImage(fmt.Sprintf("%dx%d %v", width, height, rgba[:min(len(rgba), 4)])), nil
}

func memoryMenuOf(menu muda.ContextMenu) (m *MemoryMenu) {
	_ = menu.WithPlatform(func(c muda.PlatformContainer) { m = c.(*MemoryMenu) })
	return m
}

func (s *MemoryMenus) popup(menu muda.ContextMenu, w *Window, at dpi.Position) error {
	s.check("popup")
	m := memoryMenuOf(menu)
	return menu.(*muda.Menu).WithPlatformMut(func(muda.PlatformContainer) {
		if s.Shown != nil {
			s.Shown(m, w.Label(), positionText(at))
		}
	})
}

type memoryMain struct{ *MemoryMenus }

func (s memoryMain) initForApp(menu *muda.Menu) error {
	s.check("init")
	return menu.WithPlatformMut(func(c muda.PlatformContainer) {
		s.Inits++
		s.Main = c.(*MemoryMenu)
	})
}
func (s memoryMain) removeForApp(menu *muda.Menu) error {
	s.check("remove")
	return menu.WithPlatformMut(func(muda.PlatformContainer) { s.Main = nil })
}
func (s memoryMain) role(name string, menu *muda.Submenu) error {
	s.check(name)
	return menu.WithPlatformMut(func(c muda.PlatformContainer) { s.Roles[name] = c.(*MemoryMenu) })
}
func (s memoryMain) setAsWindowsMenu(menu *muda.Submenu) error { return s.role("windows", menu) }
func (s memoryMain) setAsHelpMenu(menu *muda.Submenu) error    { return s.role("help", menu) }

type memoryBars struct{ *MemoryMenus }

func (s memoryBars) withWindow(w *Window, f func(rt.RawWindow) error) error {
	s.now = w.Label()
	return f(rt.RawWindow{})
}
func (s memoryBars) initForWindow(menu *muda.Menu, _ rt.RawWindow, _ muda.MenuTheme) error {
	s.check("init")
	return menu.WithPlatformMut(func(c muda.PlatformContainer) {
		s.Inits++
		s.Bars[s.now] = c.(*MemoryMenu)
	})
}
func (s memoryBars) removeForWindow(menu *muda.Menu, w *Window) error {
	s.check("remove")
	return menu.WithPlatformMut(func(muda.PlatformContainer) { delete(s.Bars, w.Label()) })
}
func (s memoryBars) hideForWindow(*muda.Menu, *Window) error                     { return nil }
func (s memoryBars) showForWindow(*muda.Menu, *Window) error                     { return nil }
func (s memoryBars) isVisibleOnWindow(*muda.Menu, *Window) bool                  { return true }
func (s memoryBars) setThemeForWindow(*muda.Menu, *Window, muda.MenuTheme) error { return nil }
func (s memoryBars) haccel(*muda.Menu) uintptr                                   { return 0 }
func (s memoryBars) hpopupmenu(muda.ContextMenu) uintptr                         { return 0 }

func (m *MemoryMenu) Attach(item muda.MenuItemKind, op muda.AddOp) error {
	m.s.check("attach")
	if err := m.s.Fail; err != nil {
		m.s.Fail = nil
		return err
	}
	a := item.PlatformAttachArgs()
	defer a.Close()
	ref := item.Platform()
	defer ref.Close()
	row := ref.Item().(*MemoryMenu)
	row.Label, row.Enabled, row.Checked, row.Key = a.Text, a.Enabled, a.Checked, ""
	if a.Accelerator != nil {
		row.Key = acceleratorText(a.Accelerator)
	}
	row.Role = strings.TrimSpace(aboutText(item))
	at := len(m.Rows)
	if op.Kind == muda.AddOpInsert {
		at = op.Position
	}
	m.Rows = slices.Insert(m.Rows, at, row)
	return nil
}
func (m *MemoryMenu) RemoveAt(position int, _ muda.MenuItemKind) {
	m.s.check("remove")
	m.Rows = slices.Delete(m.Rows, position, position+1)
}
func (m *MemoryMenu) Destroy([]muda.MenuItemKind) { m.Rows = nil }
func (m *MemoryMenu) Close() {
	m.s.check("close")
	m.s.mu.Lock()
	defer m.s.mu.Unlock()
	if !m.s.open[m] {
		m.s.T.Errorf("%q is released twice", m.Label)
	}
	delete(m.s.open, m)
	for label, bar := range m.s.Bars {
		if bar == m {
			delete(m.s.Bars, label)
		}
	}
}
func (m *MemoryMenu) Text() (string, bool)                                               { return "", false }
func (m *MemoryMenu) SetText(text string, _ *muda.MenuAccelerator)                       { m.s.check("text"); m.Label = text }
func (m *MemoryMenu) SetStyledText(string, []muda.StyledTextPart, *muda.MenuAccelerator) {}
func (m *MemoryMenu) IsEnabled() (bool, bool)                                            { return m.Enabled, true }
func (m *MemoryMenu) SetEnabled(enabled bool)                                            { m.s.check("enable"); m.Enabled = enabled }
func (m *MemoryMenu) SetAccelerator(string, *muda.MenuAccelerator) error                 { return nil }
func (m *MemoryMenu) IsChecked() (bool, bool)                                            { return m.Checked, true }
func (m *MemoryMenu) SetChecked(checked bool)                                            { m.s.check("check"); m.Checked = checked }
func (m *MemoryMenu) SetIcon(*muda.IconType) error                                       { return nil }

// String is what a user sees.
func (m *MemoryMenu) String() string {
	if m == nil {
		return "none"
	}
	var rows []string
	for _, r := range m.Rows {
		text := r.Label
		if r.Role != "" {
			text = "<" + r.Role + ">" + text
		}
		if r.Key != "" {
			text += " " + r.Key
		}
		if r.Checked {
			text = "*" + text
		}
		if !r.Enabled && r.Role != "Separator" {
			text = "(" + text + ")"
		}
		if r.Rows != nil {
			text += r.String()
		}
		rows = append(rows, text)
	}
	return "[" + strings.Join(rows, ", ") + "]"
}

// Click selects the item with this text in m or below, on the main thread.
func (m *MemoryMenu) Click(label string) {
	m.s.check("click")
	for _, r := range m.Rows {
		if r.Label == label && r.Rows == nil {
			if !r.Enabled {
				return
			}
			if r.click.Kind == muda.MenuItemActionToggle {
				if state, ok := r.click.CheckState.Upgrade(); ok {
					state.Mut(func(s *muda.CheckMenuItemState) { s.Checked = !s.Checked; r.Checked = s.Checked })
					state.Close()
				}
			}
			_ = m.s.send.SendEvent(MenuEvent{ID: r.click.ID.Value})
			return
		}
		if strings.Contains(fmt.Sprint(r), label) {
			r.Click(label)
			return
		}
	}
}
