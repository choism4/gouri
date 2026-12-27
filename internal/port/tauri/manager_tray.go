// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/tray.rs.

package tauri

import (
	"slices"
	"sync"
	"sync/atomic"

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
	handlers  map[string]*trayListener // through 2.12 listeners belong to the ID, even after removal
}

// trayListener is the owned closure of upstream: drop releases what f holds. It runs once, when another
// listener takes its place or the owner is released and no call of f is left.
type trayListener struct {
	f    func(*TrayIcon, TrayIconEvent)
	drop func()
	refs atomic.Int64 // the owner and each in-flight call
}

func newTrayListener(f func(*TrayIcon, TrayIconEvent), drop func()) *trayListener {
	l := &trayListener{f: f, drop: drop}
	l.refs.Store(1)
	return l
}

// Tauri 2.13 stores the listener in the shared tray icon, so reusing an
// ID cannot redirect an older icon's calls or keep its channel alive.
type iconListener struct {
	mu      sync.Mutex
	current *trayListener
}

func (s *iconListener) replace(l *trayListener) {
	s.mu.Lock()
	old := s.current
	s.current = l
	s.mu.Unlock()
	old.release()
}

func (s *iconListener) acquire() *trayListener {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil {
		s.current.refs.Add(1)
	}
	return s.current
}

func (l *trayListener) release() {
	if l != nil && l.refs.Add(-1) == 0 && l.drop != nil {
		l.drop()
	}
}

// setListener puts f and drop in the place of the listener before, in one step.
func (m *TrayManager) setListener(id string, f func(*TrayIcon, TrayIconEvent), drop func()) {
	l := newTrayListener(f, drop)
	m.mu.Lock()
	if m.handlers == nil {
		m.handlers = map[string]*trayListener{}
	}
	old := m.handlers[id]
	m.handlers[id] = l
	m.mu.Unlock()
	old.release()
}

// Register adds a tray icon. drop belongs to handler; without a handler the one before stays.
func (m *TrayManager) Register(id string, rid resources.ResourceId, handler func(*TrayIcon, TrayIconEvent), drop func()) {
	if handler != nil {
		m.setListener(id, handler, drop)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.icons = append(m.icons, trayEntry{id, rid})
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
	v := h.TrayByID(e.ID)
	if v == nil {
		return
	}
	defer v.Close()
	var l *trayListener
	if owner := v.inner.listener; owner != nil {
		l = owner.acquire()
	} else {
		m.mu.Lock()
		l = m.handlers[e.ID]
		if l != nil {
			l.refs.Add(1)
		}
		m.mu.Unlock()
	}
	defer l.release()
	if l != nil && l.f != nil {
		l.f(v, e)
	}
}
