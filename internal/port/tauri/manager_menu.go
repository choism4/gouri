// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/menu.rs.

package tauri

import (
	"maps"
	"runtime"
	"slices"
	"sync"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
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

// The window owns its lock and the clone with which it records app-wide use.
type windowMenuOwner interface {
	Menu() *Menu
	SetMenu(*Menu) (*Menu, error)
	RemoveMenu() (*Menu, error)
	HideMenu() error
	ShowMenu() error
	hasAppWideMenu() bool
	markAppWideMenu()
}

func (m *AppManager) RemoveMenuFromStashByID(id string) {
	for _, w := range m.Windows() {
		x, ok := any(w).(interface{ Menu() *Menu })
		if !ok {
			return
		}
		v := x.Menu()
		if v != nil {
			used := v.ID() == id
			closeMenu(v)
			if used {
				return
			}
		}
	}
	mm := &m.Menu
	mm.mu.Lock()
	if mm.menu != nil && mm.menu.ID() == id {
		mm.mu.Unlock()
		return
	}
	v := mm.stash[id]
	delete(mm.stash, id)
	mm.mu.Unlock()
	closeMenu(v)
}

func (h *AppHandle) nativeAppMenu(menu *Menu, install bool) error {
	owned := cloneMenu(menu)
	x, ok := any(owned).(interface {
		initForApp() error
		removeForApp() error
	})
	if !ok {
		closeMenu(owned)
		return MissingSliceError{"menu/mod.rs app menu"}
	}
	err := h.RunOnMainThread(func() {
		defer closeMenu(owned)
		if install {
			_ = x.initForApp()
		} else {
			_ = x.removeForApp()
		}
	})
	if err != nil {
		closeMenu(owned)
	}
	return err
}

func (h *AppHandle) SetMenu(v *Menu) (*Menu, error) {
	old, e := h.RemoveMenu()
	if e != nil {
		return old, e
	}
	m := &h.core.Menu
	m.insert(v)
	owned := cloneMenu(v)
	m.mu.Lock()
	replaced := m.menu
	m.menu = owned
	m.mu.Unlock()
	closeMenu(replaced)
	if runtime.GOOS == "darwin" {
		return old, h.nativeAppMenu(v, true)
	}
	for _, w := range h.Windows() {
		x, ok := any(w).(windowMenuOwner)
		if !ok {
			return old, MissingSliceError{"window/mod.rs app menu"}
		}
		prior := x.Menu()
		present := prior != nil
		closeMenu(prior)
		if !present || x.hasAppWideMenu() {
			removed, e := x.SetMenu(v)
			closeMenu(removed)
			if e != nil {
				return old, e
			}
			x.markAppWideMenu()
		}
	}
	return old, nil
}

func (h *AppHandle) RemoveMenu() (*Menu, error) {
	menu := h.Menu()
	if menu == nil {
		return nil, nil
	}
	defer closeMenu(menu)
	if runtime.GOOS == "darwin" {
		if e := h.nativeAppMenu(menu, false); e != nil {
			return nil, e
		}
	} else {
		for _, w := range h.Windows() {
			x, ok := any(w).(windowMenuOwner)
			if !ok {
				return nil, MissingSliceError{"window/mod.rs app menu"}
			}
			if x.hasAppWideMenu() {
				removed, e := x.RemoveMenu()
				closeMenu(removed)
				if e != nil {
					return nil, e
				}
			}
		}
	}
	m := &h.core.Menu
	m.mu.Lock()
	old := m.menu
	m.menu = nil
	m.mu.Unlock()
	if old != nil {
		h.core.RemoveMenuFromStashByID(old.ID())
	}
	return old, nil
}

func (r managerRef) setMenuVisibility(show bool) error {
	if runtime.GOOS == "darwin" {
		return nil
	}
	menu := r.Menu()
	if menu == nil {
		return nil
	}
	defer closeMenu(menu)
	for _, w := range r.Windows() {
		x, ok := any(w).(windowMenuOwner)
		if !ok {
			return MissingSliceError{"window/mod.rs app menu"}
		}
		if x.hasAppWideMenu() {
			f := x.HideMenu
			if show {
				f = x.ShowMenu
			}
			if e := f(); e != nil {
				return e
			}
		}
	}
	return nil
}

func (r managerRef) ShowMenu() error { return r.setMenuVisibility(true) }
func (r managerRef) HideMenu() error { return r.setMenuVisibility(false) }
