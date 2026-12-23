// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package trayicon

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/muda"
)

type fakeBackend struct {
	log        []string
	nextIconID int
	nextTrayID int
	iconErr    BadIcon
	newErr     error
	rect       Rect
	rectOK     bool
	setErr     error
}

func (b *fakeBackend) record(entry string) {
	b.log = append(b.log, entry)
}

func (b *fakeBackend) IconFromRGBA(rgba []byte, width, height uint32) (PlatformIcon, BadIcon) {
	b.nextIconID++
	name := fmt.Sprintf("icon#%d", b.nextIconID)
	b.record(fmt.Sprintf("IconFromRGBA(%dx%d,len=%d)->%s", width, height, len(rgba), name))
	if b.iconErr != nil {
		return nil, b.iconErr
	}
	return &fakeIcon{backend: b, name: name, rgba: rgba, width: width, height: height}, nil
}

func (b *fakeBackend) NewTrayIcon(id TrayIconId, attrs TrayIconAttributes) (PlatformTrayIcon, error) {
	b.nextTrayID++
	name := fmt.Sprintf("tray#%d", b.nextTrayID)
	b.record(fmt.Sprintf("NewTrayIcon(id=%s,left=%t,right=%t,tmpl=%t)->%s", id.Value, attrs.MenuOnLeftClick, attrs.MenuOnRightClick, attrs.IconIsTemplate, name))
	if b.newErr != nil {
		return nil, b.newErr
	}
	return &fakeTrayIcon{backend: b, name: name}, nil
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
		return
	}
	i.closed = true
	i.backend.record("Icon.Close(" + i.name + ")")
}

type fakeTrayIcon struct {
	backend *fakeBackend
	name    string
	closed  bool
}

func (t *fakeTrayIcon) SetIcon(icon *Icon) error {
	desc := "nil"
	if icon != nil {
		desc = icon.String()
	}
	t.backend.record("SetIcon(" + t.name + "," + desc + ")")
	return t.backend.setErr
}

func (t *fakeTrayIcon) SetMenu(menu muda.ContextMenu) {
	desc := "nil"
	if menu != nil {
		desc = "menu"
	}
	t.backend.record("SetMenu(" + t.name + "," + desc + ")")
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
	return t.backend.setErr
}

func (t *fakeTrayIcon) SetShowMenuOnLeftClick(enable bool) {
	t.backend.record(fmt.Sprintf("SetShowMenuOnLeftClick(%s,%t)", t.name, enable))
}

func (t *fakeTrayIcon) SetShowMenuOnRightClick(enable bool) {
	t.backend.record(fmt.Sprintf("SetShowMenuOnRightClick(%s,%t)", t.name, enable))
}

func (t *fakeTrayIcon) ShowMenu() {
	t.backend.record("ShowMenu(" + t.name + ")")
}

func (t *fakeTrayIcon) Rect() (Rect, bool) {
	t.backend.record("Rect(" + t.name + ")")
	return t.backend.rect, t.backend.rectOK
}

func (t *fakeTrayIcon) Close() {
	if t.closed {
		return
	}
	t.closed = true
	t.backend.record("TrayIcon.Close(" + t.name + ")")
}
