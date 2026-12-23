// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/macos/mod.rs: impl TrayIcon. The view is in
// mod_target.go.

package macos

import (
	"errors"
	"log/slog"

	"github.com/choism4/gouri/internal/port/muda"
	mudamacos "github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/trayicon"
)

var (
	errNoButton  = errors.New("the status bar gave no item with a button")
	errBadImage  = errors.New("AppKit does not accept the image of the icon")
	errOtherIcon = errors.New("the icon does not belong to the macOS backend")
)

// Backend is a trayicon.PlatformBackend. It is used on the main thread only.
type Backend struct {
	kit appKit
	// targets is the instance variable of each live TaoTrayTarget.
	targets map[id]*trayTarget
	// nsMenu is ContextMenu::ns_menu.
	nsMenu func(muda.ContextMenu) uintptr
}

var (
	_ trayicon.PlatformBackend  = (*Backend)(nil)
	_ trayicon.PlatformTrayIcon = (*TrayIcon)(nil)
)

func newBackend(kit appKit) *Backend {
	return &Backend{kit: kit, targets: map[id]*trayTarget{}, nsMenu: mudamacos.NSMenu}
}

// TrayIcon is platform_impl::TrayIcon.
type TrayIcon struct {
	b *Backend
	// nsStatusItem and trayTarget are 0 while the tray icon is hidden.
	nsStatusItem, trayTarget id
	id                       trayicon.TrayIconId
	attrs                    trayicon.TrayIconAttributes
}

// NewTrayIcon is TrayIcon::new.
func (b *Backend) NewTrayIcon(trayID trayicon.TrayIconId, attrs trayicon.TrayIconAttributes) (trayicon.PlatformTrayIcon, error) {
	if !b.kit.isMainThread() {
		return nil, trayicon.ErrNotMainThread
	}
	icon, err := own(attrs.Icon)
	if err != nil {
		return nil, err
	}
	menu := ownMenu(attrs.Menu)
	if menu == nil && attrs.Menu != nil {
		closeIcon(icon)
		return nil, muda.ErrClosed
	}
	t := &TrayIcon{b: b, id: trayID, attrs: attrs}
	t.attrs.Icon, t.attrs.Menu = icon, menu
	b.kit.pool(func() { err = t.create() })
	if err != nil {
		t.closeAttrs()
		return nil, err
	}
	return t, nil
}

// own returns another owner of icon.
func own(icon *trayicon.Icon) (*trayicon.Icon, error) {
	if icon == nil {
		return nil, nil
	}
	clone := icon.Clone()
	if clone.Inner() == nil {
		return nil, trayicon.ErrClosed
	}
	return &clone, nil
}

// ownMenu returns another owner of menu, or nil if it is closed.
func ownMenu(menu muda.ContextMenu) muda.ContextMenu {
	if menu == nil {
		return nil
	}
	return menu.CloneContextMenu()
}

func closeIcon(icon *trayicon.Icon) {
	if icon != nil {
		icon.Close()
	}
}

func (t *TrayIcon) closeAttrs() {
	if t.attrs.Menu != nil {
		t.attrs.Menu.Close()
	}
	closeIcon(t.attrs.Icon)
	t.attrs.Menu, t.attrs.Icon = nil, nil
}

func (b *Backend) systemStatusBar() id {
	return b.kit.send(b.kit.class("NSStatusBar"), "systemStatusBar")
}

const (
	variableStatusItemLength = -1.0 // NSVariableStatusItemLength
	imageLeft                = 2    // NSCellImagePosition::ImageLeft
)

func (t *TrayIcon) create() error {
	kit := t.b.kit
	nsStatusItem := kit.send(t.b.systemStatusBar(), "statusItemWithLength:", variableStatusItemLength)
	kit.retain(nsStatusItem)

	// Upstream panics without a button here, and further down in the functions that change the icon.
	if err := t.b.setIconForNSStatusItemButton(nsStatusItem, t.attrs.Icon, t.attrs.IconIsTemplate); err != nil {
		kit.release(nsStatusItem)
		return err
	}
	t.b.setTooltipInner(nsStatusItem, t.attrs.Tooltip)
	t.b.setTitleInner(nsStatusItem, t.attrs.Title)

	button := kit.send(nsStatusItem, "button")
	frame := kit.sendRect(button, "frame")
	trayTarget := t.b.newTrayTarget(t.id.Value, t.menuOf(t.attrs.Menu), nsStatusItem,
		t.attrs.MenuOnLeftClick, t.attrs.MenuOnRightClick, frame)
	kit.send(trayTarget, "setWantsLayer:", true)
	kit.send(button, "addSubview:", trayTarget)

	t.nsStatusItem, t.trayTarget = nsStatusItem, trayTarget
	return nil
}

// menuOf returns the NSMenu of menu, 0 for nil. In a menu that is just being changed upstream panics.
func (t *TrayIcon) menuOf(menu muda.ContextMenu) id {
	if menu == nil {
		return 0
	}
	nsMenu := id(t.b.nsMenu(menu))
	if nsMenu == 0 {
		slog.Error("trayicon: the menu of a tray icon has no NSMenu, or is being changed")
	}
	return nsMenu
}

func (t *TrayIcon) visible() bool { return t.nsStatusItem != 0 }

func (t *TrayIcon) remove() {
	if !t.visible() {
		return
	}
	nsStatusItem, trayTarget := t.nsStatusItem, t.trayTarget
	t.nsStatusItem, t.trayTarget = 0, 0
	t.b.kit.pool(func() {
		t.b.kit.send(t.b.systemStatusBar(), "removeStatusItem:", nsStatusItem)
		t.b.kit.send(trayTarget, "removeFromSuperview")
		t.b.kit.release(nsStatusItem)
		t.b.kit.release(trayTarget)
	})
}

// SetIcon sets or removes the icon. As upstream, the new one is no template until the tray icon is shown
// again, whatever SetIconAsTemplate said.
func (t *TrayIcon) SetIcon(icon *trayicon.Icon) error { return t.setIcon(icon, false) }

// SetIconWithAsTemplate sets or removes the icon, and says whether it is a template.
func (t *TrayIcon) SetIconWithAsTemplate(icon *trayicon.Icon, isTemplate bool) error {
	err := t.setIcon(icon, isTemplate)
	if err == nil {
		t.attrs.IconIsTemplate = isTemplate
	}
	return err
}

// setIcon is the common part of the two. If it fails, the tray icon keeps the icon it has.
func (t *TrayIcon) setIcon(icon *trayicon.Icon, isTemplate bool) error {
	icon, err := own(icon)
	if err != nil {
		return err
	}
	if t.visible() {
		t.b.kit.pool(func() {
			if err = t.b.setIconForNSStatusItemButton(t.nsStatusItem, icon, isTemplate); err == nil {
				t.b.updateDimensions(t.trayTarget)
			}
		})
		if err != nil {
			closeIcon(icon)
			return err
		}
	}
	closeIcon(t.attrs.Icon)
	t.attrs.Icon = icon
	return nil
}

// SetMenu sets or removes the menu. One that is open stays open. A menu that is closed is as nil.
func (t *TrayIcon) SetMenu(menu muda.ContextMenu) {
	menu = ownMenu(menu)
	if t.visible() {
		t.b.kit.pool(func() { t.b.targets[t.trayTarget].setMenu(t.b.kit, t.menuOf(menu)) })
	}
	if t.attrs.Menu != nil {
		t.attrs.Menu.Close()
	}
	t.attrs.Menu = menu
}

// SetTooltip sets or removes the tooltip. It always succeeds.
func (t *TrayIcon) SetTooltip(tooltip *string) error {
	if t.visible() {
		t.b.kit.pool(func() {
			t.b.setTooltipInner(t.nsStatusItem, tooltip)
			t.b.updateDimensions(t.trayTarget)
		})
	}
	t.attrs.Tooltip = tooltip
	return nil
}

func (b *Backend) setTooltipInner(nsStatusItem id, tooltip *string) {
	if button := b.kit.send(nsStatusItem, "button"); button != 0 {
		var text any = id(0)
		if tooltip != nil {
			text = *tooltip
		}
		b.kit.send(button, "setToolTip:", text)
	}
}

// SetTitle sets or removes the text next to the icon.
func (t *TrayIcon) SetTitle(title *string) {
	if t.visible() {
		t.b.kit.pool(func() {
			t.b.setTitleInner(t.nsStatusItem, title)
			t.b.updateDimensions(t.trayTarget)
		})
	}
	t.attrs.Title = title
}

func (b *Backend) setTitleInner(nsStatusItem id, title *string) {
	if button := b.kit.send(nsStatusItem, "button"); button != 0 {
		text := ""
		if title != nil {
			text = *title
		}
		b.kit.send(button, "setTitle:", text)
	}
}

// SetVisible shows the tray icon, as a new status item, or removes the status item.
func (t *TrayIcon) SetVisible(visible bool) (err error) {
	if !visible {
		t.remove()
	} else if !t.visible() {
		t.b.kit.pool(func() { err = t.create() })
	}
	return err
}

// SetTempDirPath does nothing.
func (t *TrayIcon) SetTempDirPath(*string) {}

// SetIconAsTemplate says whether the icon is a template, which macOS colors like the menu bar.
func (t *TrayIcon) SetIconAsTemplate(isTemplate bool) {
	if t.visible() {
		t.b.kit.pool(func() {
			button := t.b.kit.send(t.nsStatusItem, "button")
			if button == 0 {
				return // upstream panics
			}
			if nsImage := t.b.kit.send(button, "image"); nsImage != 0 {
				t.b.kit.send(nsImage, "setTemplate:", isTemplate)
				t.b.kit.send(button, "setImage:", nsImage)
			}
		})
	}
	t.attrs.IconIsTemplate = isTemplate
}

// SetShowMenuOnLeftClick says whether the left button opens the menu.
func (t *TrayIcon) SetShowMenuOnLeftClick(enable bool) {
	if t.visible() {
		t.b.targets[t.trayTarget].menuOnLeftClick = enable
	}
	t.attrs.MenuOnLeftClick = enable
}

// SetShowMenuOnRightClick says whether the right button opens the menu.
func (t *TrayIcon) SetShowMenuOnRightClick(enable bool) {
	if t.visible() {
		t.b.targets[t.trayTarget].menuOnRightClick = enable
	}
	t.attrs.MenuOnRightClick = enable
}

// ShowMenu opens the menu, also one without items, and returns when it is closed. package trayicon keeps
// the tray icon as it is until then.
func (t *TrayIcon) ShowMenu() {
	if !t.visible() {
		return
	}
	t.b.kit.pool(func() {
		menu := t.b.targets[t.trayTarget].menu
		if menu == 0 {
			return
		}
		if button := t.b.kit.send(t.nsStatusItem, "button"); button != 0 { // upstream panics
			t.b.popUp(t.nsStatusItem, button, menu)
		}
	})
}

// popUp opens menu with a click on button. It holds all three, because the menu runs a nested event loop.
func (b *Backend) popUp(nsStatusItem, button, menu id) {
	held := []id{nsStatusItem, button, menu}
	for _, o := range held {
		b.kit.retain(o)
	}
	b.kit.send(nsStatusItem, "setMenu:", menu)
	b.kit.send(button, "performClick:", id(0))
	b.kit.send(nsStatusItem, "setMenu:", id(0))
	for _, o := range held {
		b.kit.release(o)
	}
}

// Rect is the place of the tray icon on the screen, unless it is hidden or in no window.
func (t *TrayIcon) Rect() (rect trayicon.Rect, ok bool) {
	if !t.visible() {
		return rect, false
	}
	t.b.kit.pool(func() {
		button := t.b.kit.send(t.nsStatusItem, "button")
		if button == 0 {
			return // upstream panics
		}
		if window := t.b.kit.send(button, "window"); window != 0 {
			var err error
			rect, err = t.b.getTrayRect(window)
			ok = err == nil
		}
	})
	return rect, ok
}

// NSStatusItem is TrayIcon::ns_status_item, or 0 if the tray icon is hidden or closed. The pointer is
// valid until it is hidden or closed; retain it to keep it longer.
func NSStatusItem(tray *trayicon.TrayIcon) (nsStatusItem uintptr) {
	_ = tray.WithPlatform(func(p trayicon.PlatformTrayIcon) {
		if t, ok := p.(*TrayIcon); ok {
			nsStatusItem = uintptr(t.nsStatusItem)
		}
	})
	return nsStatusItem
}

// Close is Drop.
func (t *TrayIcon) Close() {
	t.remove()
	t.closeAttrs()
}

// setIconForNSStatusItemButton is set_icon_for_ns_status_item_button. If it fails, the button keeps its
// image. Upstream panics if there is no button, or if AppKit does not accept the image.
func (b *Backend) setIconForNSStatusItemButton(nsStatusItem id, icon *trayicon.Icon, iconIsTemplate bool) error {
	button := b.kit.send(nsStatusItem, "button")
	if button == 0 {
		return errNoButton
	}
	if icon == nil {
		b.kit.send(button, "setImage:", id(0))
		return nil
	}

	inner, ok := icon.Inner().(*PlatformIcon)
	if !ok {
		return errOtherIcon
	}
	pngIcon, err := inner.toPNG()
	if err != nil {
		return err
	}
	width, height := inner.getSize()

	const iconHeight = 18.0
	iconWidth := float64(width) / (float64(height) / iconHeight)

	nsImage := b.kit.send(b.kit.send(b.kit.class("NSImage"), "alloc"), "initWithData:", pngIcon)
	if nsImage == 0 {
		return errBadImage
	}
	b.kit.send(button, "setImage:", nsImage)
	b.kit.send(nsImage, "setSize:", nsSize{iconWidth, iconHeight})
	// The image is to the left of the title.
	b.kit.send(button, "setImagePosition:", uint64(imageLeft))
	b.kit.send(nsImage, "setTemplate:", iconIsTemplate)
	b.kit.release(nsImage)
	return nil
}
