// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/muda"
)

type fakeBackend struct {
	t           testing.TB
	log         []string
	nextIconID  int
	nextTrayID  int
	iconErr     BadIcon
	newErr      error
	returnNil   bool
	rect        Rect
	rectOK      bool
	setErr      error
	onShowMenu  func(*fakeTrayIcon)
	onRect      func(*fakeTrayIcon)
	liveIcons   int
	liveTrays   int
	doubleClose []string
}

func (b *fakeBackend) record(entry string) {
	b.log = append(b.log, entry)
}

func (b *fakeBackend) failDoubleClose(what string) {
	b.doubleClose = append(b.doubleClose, what)
	if b.t != nil {
		b.t.Errorf("double close on %s", what)
	}
}

func (b *fakeBackend) IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon) {
	b.nextIconID++
	name := fmt.Sprintf("icon#%d", b.nextIconID)
	b.record(fmt.Sprintf("IconFromRGBA(%dx%d,len=%d)->%s", width, height, len(rgba), name))
	if b.iconErr != nil {
		return nil, b.iconErr
	}
	b.liveIcons++
	return &fakeIcon{backend: b, name: name, rgba: rgba, width: width, height: height}, nil
}

func (b *fakeBackend) NewTrayIcon(id TrayIconId, attrs TrayIconAttributes) (PlatformTrayIcon, error) {
	b.nextTrayID++
	name := fmt.Sprintf("tray#%d", b.nextTrayID)
	b.record(fmt.Sprintf("NewTrayIcon(id=%s,left=%t,right=%t,tmpl=%t)->%s", id.Value, attrs.MenuOnLeftClick, attrs.MenuOnRightClick, attrs.IconIsTemplate, name))
	if b.newErr != nil {
		return nil, b.newErr
	}
	if b.returnNil {
		return nil, nil
	}
	b.liveTrays++
	t := &fakeTrayIcon{backend: b, name: name, lastAttrs: attrs}
	if attrs.Icon != nil {
		cl := attrs.Icon.Clone()
		t.icon = &cl
	}
	if attrs.Menu != nil {
		t.menu = attrs.Menu.CloneContextMenu()
	}
	return t, nil
}

type fakeIcon struct {
	backend *fakeBackend
	name    string
	rgba    []byte
	width   uint32
	height  uint32
	closed  bool
}

func (i *fakeIcon) String() string { return i.name }

func (i *fakeIcon) Close() {
	if i.closed {
		i.backend.failDoubleClose("fakeIcon " + i.name)
		return
	}
	i.closed = true
	i.backend.liveIcons--
	i.backend.record("Icon.Close(" + i.name + ")")
}

type fakeTrayIcon struct {
	backend   *fakeBackend
	name      string
	lastAttrs TrayIconAttributes
	icon      *Icon
	menu      muda.ContextMenu
	closed    bool
}

func (t *fakeTrayIcon) SetNativeIcon(icon *muda.NativeIconValue) error {
	name := "nil"
	if icon != nil {
		name = icon.FreedesktopName(false)
	}
	t.backend.record("SetNativeIcon(" + t.name + "," + name + ")")
	if t.backend.setErr != nil {
		return t.backend.setErr
	}
	if t.icon != nil {
		t.icon.Close()
		t.icon = nil
	}
	return nil
}

func (t *fakeTrayIcon) SetIcon(icon *Icon) error {
	desc := "nil"
	if icon != nil {
		desc = icon.String()
	}
	t.backend.record("SetIcon(" + t.name + "," + desc + ")")
	if t.backend.setErr != nil {
		return t.backend.setErr
	}
	if t.icon != nil {
		t.icon.Close()
		t.icon = nil
	}
	if icon != nil {
		cl := icon.Clone()
		t.icon = &cl
	}
	return nil
}

func (t *fakeTrayIcon) SetMenu(menu muda.ContextMenu) error {
	desc := "nil"
	if menu != nil {
		desc = "menu"
	}
	t.backend.record("SetMenu(" + t.name + "," + desc + ")")
	if t.backend.setErr != nil {
		return t.backend.setErr
	}
	if t.menu != nil {
		t.menu.Close()
		t.menu = nil
	}
	if menu != nil {
		t.menu = menu.CloneContextMenu()
	}
	return nil
}

func (t *fakeTrayIcon) SetTooltip(tooltip *string) error {
	desc := "nil"
	if tooltip != nil {
		desc = *tooltip
	}
	t.backend.record("SetTooltip(" + t.name + "," + desc + ")")
	return t.backend.setErr
}

func (t *fakeTrayIcon) SetTitle(title *string) {
	desc := "nil"
	if title != nil {
		desc = *title
	}
	t.backend.record("SetTitle(" + t.name + "," + desc + ")")
}

func (t *fakeTrayIcon) SetVisible(visible bool) error {
	t.backend.record(fmt.Sprintf("SetVisible(%s,%t)", t.name, visible))
	return t.backend.setErr
}

func (t *fakeTrayIcon) SetTempDirPath(path *string) {
	desc := "nil"
	if path != nil {
		desc = *path
	}
	t.backend.record("SetTempDirPath(" + t.name + "," + desc + ")")
}

func (t *fakeTrayIcon) SetIconAsTemplate(isTemplate bool) {
	t.backend.record(fmt.Sprintf("SetIconAsTemplate(%s,%t)", t.name, isTemplate))
}

func (t *fakeTrayIcon) SetIconWithAsTemplate(icon *Icon, isTemplate bool) error {
	desc := "nil"
	if icon != nil {
		desc = icon.String()
	}
	t.backend.record(fmt.Sprintf("SetIconWithAsTemplate(%s,%s,%t)", t.name, desc, isTemplate))
	if t.backend.setErr != nil {
		return t.backend.setErr
	}
	if t.icon != nil {
		t.icon.Close()
		t.icon = nil
	}
	if icon != nil {
		cl := icon.Clone()
		t.icon = &cl
	}
	return nil
}

func (t *fakeTrayIcon) SetShowMenuOnLeftClick(enable bool) {
	t.backend.record(fmt.Sprintf("SetShowMenuOnLeftClick(%s,%t)", t.name, enable))
}

func (t *fakeTrayIcon) SetShowMenuOnRightClick(enable bool) {
	t.backend.record(fmt.Sprintf("SetShowMenuOnRightClick(%s,%t)", t.name, enable))
}

func (t *fakeTrayIcon) ShowMenu() {
	t.backend.record("ShowMenu(" + t.name + ")")
	if t.backend.onShowMenu != nil {
		t.backend.onShowMenu(t)
	}
}

func (t *fakeTrayIcon) Rect() (Rect, bool) {
	t.backend.record("Rect(" + t.name + ")")
	if t.backend.onRect != nil {
		t.backend.onRect(t)
	}
	return t.backend.rect, t.backend.rectOK
}

func (t *fakeTrayIcon) Close() {
	if t.closed {
		t.backend.failDoubleClose("fakeTrayIcon " + t.name)
		return
	}
	t.closed = true
	if t.icon != nil {
		t.icon.Close()
		t.icon = nil
	}
	if t.menu != nil {
		t.menu.Close()
		t.menu = nil
	}
	t.backend.liveTrays--
	t.backend.record("TrayIcon.Close(" + t.name + ")")
}

// fakeMenuShared tracks owner count down to zero and reports double closes.
type fakeMenuShared struct {
	t           testing.TB
	name        string
	owners      atomic.Int64
	drops       atomic.Int64
	doubleClose atomic.Int64
}

type fakeContextMenu struct {
	shared   *fakeMenuShared
	released atomic.Bool
}

func newFakeContextMenu(t testing.TB, name string) *fakeContextMenu {
	s := &fakeMenuShared{t: t, name: name}
	s.owners.Store(1)
	return &fakeContextMenu{shared: s}
}

func (m *fakeContextMenu) ID() muda.MenuId            { return muda.NewMenuId(m.shared.name) }
func (m *fakeContextMenu) Items() []muda.MenuItemKind { return nil }
func (m *fakeContextMenu) WithPlatform(fn func(muda.PlatformContainer)) error {
	if m.released.Load() {
		return muda.ErrClosed
	}
	fn(nil)
	return nil
}
func (m *fakeContextMenu) AsMenu() (*muda.Menu, bool)       { return nil, false }
func (m *fakeContextMenu) AsSubmenu() (*muda.Submenu, bool) { return nil, false }
func (m *fakeContextMenu) SnapshotHandle() muda.MenuSnapshotHandle {
	return muda.MenuSnapshotHandle{}
}
func (m *fakeContextMenu) CloneContextMenu() muda.ContextMenu {
	if m == nil || m.released.Load() {
		return nil
	}
	for {
		n := m.shared.owners.Load()
		if n <= 0 {
			return nil
		}
		if m.shared.owners.CompareAndSwap(n, n+1) {
			return &fakeContextMenu{shared: m.shared}
		}
	}
}
func (m *fakeContextMenu) Close() {
	if m == nil {
		return
	}
	if m.released.Swap(true) {
		m.shared.doubleClose.Add(1)
		if m.shared.t != nil {
			m.shared.t.Errorf("double close on fakeContextMenu %s", m.shared.name)
		}
		return
	}
	if m.shared.owners.Add(-1) == 0 {
		m.shared.drops.Add(1)
	}
}
