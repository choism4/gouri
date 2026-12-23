// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/tray.rs.

package tauri

import (
	"slices"
	"sync"

	"github.com/choism4/gouri/internal/port/tauri/resources"
)

type trayEntry struct {
	id  string
	rid resources.ResourceId
}

type TrayManager struct {
	mu        sync.Mutex
	icons     []trayEntry
	listeners []func(*AppHandle, TrayIconEvent)
	handlers  map[string]func(*TrayIcon, TrayIconEvent)
}

func (m *TrayManager) Register(id string, rid resources.ResourceId, handler func(*TrayIcon, TrayIconEvent)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.icons = append(m.icons, trayEntry{id, rid})
	if handler != nil {
		if m.handlers == nil {
			m.handlers = map[string]func(*TrayIcon, TrayIconEvent){}
		}
		m.handlers[id] = handler
	}
	return nil
}

func (m *TrayManager) OnTrayIconEvent(f func(*AppHandle, TrayIconEvent)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listeners = append(m.listeners, f)
}

func (m *TrayManager) TrayResourceByID(id string) (resources.ResourceId, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.icons {
		if v.id == id {
			return v.rid, true
		}
	}
	return 0, false
}

func (r managerRef) TrayByID(id string) *TrayIcon {
	m := &r.manager().Tray
	m.mu.Lock()
	entries := slices.Clone(m.icons)
	m.mu.Unlock()
	for _, v := range entries {
		if v.id == id {
			if t, e := resources.Get[*TrayIcon](r.app.table, v.rid); e == nil {
				if c, ok := any(t).(interface{ Clone() *TrayIcon }); ok {
					return c.Clone()
				}
				return t
			}
		}
	}
	return nil
}

func (r managerRef) RemoveTrayByID(id string) *TrayIcon {
	rid, ok := r.manager().Tray.TrayResourceByID(id)
	if !ok {
		return nil
	}
	t, e := resources.Take[*TrayIcon](r.app.table, rid)
	if e != nil {
		return nil
	}
	if c, ok := any(t).(interface{ Clone() *TrayIcon }); ok {
		v := c.Clone()
		t.Close()
		return v
	}
	panic(MissingSliceError{"tray/mod.rs clone"})
}

func (m *TrayManager) dispatch(h *AppHandle, e TrayIconEvent) {
	m.mu.Lock()
	all := slices.Clone(m.listeners)
	m.mu.Unlock()
	for _, f := range all {
		f(h, e)
	}
	m.mu.Lock()
	f := m.handlers[e.ID]
	m.mu.Unlock()
	if f != nil {
		if v := h.TrayByID(e.ID); v != nil {
			defer v.Close()
			f(v, e)
		}
	}
}
