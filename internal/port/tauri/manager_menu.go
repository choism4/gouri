// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/menu.rs.

package tauri

import (
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"maps"
	"runtime"
	"slices"
	"sync"
)

type MenuManager struct {
	mu        sync.Mutex
	menu      *Menu
	stash     map[string]*Menu
	listeners []func(*AppHandle, MenuEvent)
	windows   map[string]func(*Window, MenuEvent)
}

func (m *MenuManager) PrepareWindowMenuCreationHandler(menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
	if menu == nil {
		return nil, nil
	}
	m.insert(menu.Menu)
	if runtime.GOOS == "darwin" {
		return nil, nil
	}
	native := menu.Menu
	return func(raw rt.RawWindow) { _ = native.initForWindow(raw, theme) }, nil
}
func cloneMenu(v *Menu) *Menu {
	if v == nil {
		return nil
	}
	if c, ok := any(v).(interface{ Clone() *Menu }); ok {
		return c.Clone()
	}
	panic(MissingSliceError{"menu/mod.rs clone"})
}
func closeMenu(v *Menu) {
	if v != nil {
		if c, ok := any(v).(interface{ Close() }); ok {
			c.Close()
		} else {
			panic(MissingSliceError{"menu/mod.rs close"})
		}
	}
}
func (m *MenuManager) insert(menu *Menu) {
	v := cloneMenu(menu)
	id := v.ID()
	m.mu.Lock()
	if m.stash == nil {
		m.stash = map[string]*Menu{}
	}
	old := m.stash[id]
	m.stash[id] = v
	m.mu.Unlock()
	closeMenu(old)
}
func (m *MenuManager) IsMenuInUse(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.menu != nil && m.menu.ID() == id
}
func (m *MenuManager) OnMenuEvent(f func(*AppHandle, MenuEvent)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners = append(m.listeners, f)
}
func (m *MenuManager) dispatch(h *AppHandle, e MenuEvent) {
	m.mu.Lock()
	all := slices.Clone(m.listeners)
	m.mu.Unlock()
	for _, f := range all {
		f(h, e)
	}
	m.mu.Lock()
	windows := maps.Clone(m.windows)
	m.mu.Unlock()
	for k, f := range windows {
		if w := h.GetWindow(k); w != nil {
			f(w, e)
		}
	}
}
func (m *MenuManager) clear() {
	m.mu.Lock()
	v, stash := m.menu, m.stash
	m.menu = nil
	m.stash = nil
	m.mu.Unlock()
	closeMenu(v)
	for _, item := range stash {
		closeMenu(item)
	}
}
func (r managerRef) Menu() *Menu {
	m := &r.manager().Menu
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneMenu(m.menu)
}
func (h *AppHandle) SetMenu(v *Menu) (*Menu, error) {
	m := &h.core.Menu
	old, e := h.RemoveMenu()
	if e != nil {
		return old, e
	}
	m.insert(v)
	owned := cloneMenu(v)
	m.mu.Lock()
	m.menu = owned
	m.mu.Unlock()
	if runtime.GOOS == "darwin" {
		if x, ok := any(v).(interface{ initForApp() error }); ok {
			return old, x.initForApp()
		}
		return old, MissingSliceError{"menu/mod.rs initForApp"}
	}
	for _, w := range h.Windows() {
		if w.menu == nil || w.menu.IsAppWide {
			if x, ok := any(w).(interface{ SetMenu(*Menu) (*Menu, error) }); ok {
				prior, e := x.SetMenu(v)
				closeMenu(prior)
				if e != nil {
					return old, e
				}
			} else {
				return old, MissingSliceError{"window/mod.rs set_menu"}
			}
		}
	}
	return old, nil
}
func (h *AppHandle) RemoveMenu() (*Menu, error) {
	m := &h.core.Menu
	m.mu.Lock()
	old := m.menu
	m.menu = nil
	m.mu.Unlock()
	if old == nil {
		return nil, nil
	}
	if runtime.GOOS == "darwin" {
		if x, ok := any(old).(interface{ removeForApp() error }); ok {
			return old, x.removeForApp()
		}
		return old, MissingSliceError{"menu/mod.rs removeForApp"}
	}
	for _, w := range h.Windows() {
		if w.menu != nil && w.menu.IsAppWide {
			if x, ok := any(w).(interface{ RemoveMenu() (*Menu, error) }); ok {
				prior, e := x.RemoveMenu()
				closeMenu(prior)
				if e != nil {
					return old, e
				}
			} else {
				return old, MissingSliceError{"window/mod.rs remove_menu"}
			}
		}
	}
	return old, nil
}
