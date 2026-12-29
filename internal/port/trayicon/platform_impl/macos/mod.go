// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/macos/mod.rs: impl TrayIcon. The view is in
// mod_target.go.

package macos

import (
	"errors"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/muda"
	mudamacos "github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
	"github.com/choism4/gouri/internal/port/trayicon"
)

var (
	errNoButton  = errors.New("the status bar gave no item with a button")
	errBadImage  = errors.New("AppKit does not accept the image of the icon")
	errOtherIcon = errors.New("the icon does not belong to the macOS backend")
	errOtherTray = errors.New("the tray icon does not belong to the macOS backend")
)

// Backend is a trayicon.PlatformBackend. It is used on the main thread only.
type Backend struct {
	kit appKit
	// targets is the instance variable of each live TaoTrayTarget.
	targets map[id]*trayTarget
	// nsMenu is ContextMenu::ns_menu.
	nsMenu func(muda.ContextMenu) (uintptr, error)
}

var (
	_ trayicon.PlatformBackend  = (*Backend)(nil)
	_ trayicon.PlatformTrayIcon = (*TrayIcon)(nil)
	_ trayicon.ThreadChecker    = (*TrayIcon)(nil)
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
	t.attrs.AutosaveName = ownString(attrs.AutosaveName)
	if icon != nil {
		t.attrs.NativeIcon = nil
	} else if attrs.NativeIcon != nil {
		owned := *attrs.NativeIcon
		t.attrs.NativeIcon = &owned
	}
	t.attrs.Tooltip, t.attrs.Title = ownString(attrs.Tooltip), ownString(attrs.Title)
	b.kit.pool(func() { err = t.create() })
	if err != nil {
		t.closeAttrs()
		return nil, err
	}
	return t, nil
}

// CheckThread is trayicon.ThreadChecker.
func (t *TrayIcon) CheckThread() error {
	if !t.b.kit.isMainThread() {
		return trayicon.ErrNotMainThread
	}
	return nil
}

// ownString returns a copy of what the caller may change later. Nil is no string, which is not the same as
// an empty one.
func ownString(s *string) *string {
	if s == nil {
		return nil
	}
	copied := *s
	return &copied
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
	menu, err := t.b.menuOf(t.attrs.Menu) // first, so that there is nothing to undo
	if err != nil {
		return err
	}
	nsStatusItem := kit.send(t.b.systemStatusBar(), "statusItemWithLength:", variableStatusItemLength)
	kit.retain(nsStatusItem)
	if name := t.attrs.AutosaveName; name != nil {
		kit.send(nsStatusItem, "setAutosaveName:", *name)
	}

	// Upstream panics without a button here, and further down in the functions that change the icon.
	if err := t.b.setIconForNSStatusItemButton(nsStatusItem, t.attrs.Icon, t.attrs.NativeIcon, t.attrs.IconIsTemplate, t.attrs.Version); err != nil {
		kit.release(nsStatusItem)
		return err
	}
	t.b.setTooltipInner(nsStatusItem, t.attrs.Tooltip)
	t.b.setTitleInner(nsStatusItem, t.attrs.Title)

	button := kit.send(nsStatusItem, "button")
	frame := kit.sendRect(button, "frame")
	trayTarget := t.b.newTrayTarget(t.id.Value, menu, nsStatusItem,
		t.attrs.MenuOnLeftClick, t.attrs.MenuOnRightClick, frame)
	kit.send(trayTarget, "setWantsLayer:", true)
	kit.send(button, "addSubview:", trayTarget)

	t.nsStatusItem, t.trayTarget = nsStatusItem, trayTarget
	return nil
}

// menuOf returns the NSMenu of menu, 0 for nil. It is muda.ErrBusy where upstream panics: menu is open as a
// context menu, or is being changed.
func (b *Backend) menuOf(menu muda.ContextMenu) (id, error) {
	if menu == nil {
		return 0, nil
	}
	nsMenu, err := b.nsMenu(menu)
	return id(nsMenu), err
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

// IconIsTemplate also reports changes made while the status item is hidden.
func (t *TrayIcon) IconIsTemplate() bool { return t.attrs.IconIsTemplate }

// SetIcon replaces the image without template rendering.
func (t *TrayIcon) SetIcon(icon *trayicon.Icon) error { return t.setIcon(icon, nil, false) }

// SetIconWithAsTemplate sets or removes the icon, and says whether it is a template.
func (t *TrayIcon) SetIconWithAsTemplate(icon *trayicon.Icon, isTemplate bool) error {
	err := t.setIcon(icon, nil, isTemplate)
	if err == nil {
		t.attrs.IconIsTemplate = isTemplate
	}
	return err
}

func (t *TrayIcon) SetNativeIcon(native *muda.NativeIconValue) error {
	if native != nil {
		owned := *native
		native = &owned
	}
	return t.setIcon(nil, native, false)
}

// If loading the new image fails, the item keeps its previous icon.
func (t *TrayIcon) setIcon(icon *trayicon.Icon, native *muda.NativeIconValue, isTemplate bool) error {
	icon, err := own(icon)
	if err != nil {
		return err
	}
	// 0.27 changes the flag before looking up a named image. A failed
	// lookup keeps the old image but the new template setting.
	if t.attrs.Version >= trayicon.Version027 {
		t.attrs.IconIsTemplate = isTemplate
	}
	if t.visible() {
		t.b.kit.pool(func() {
			if err = t.b.setIconForNSStatusItemButton(t.nsStatusItem, icon, native, isTemplate, t.attrs.Version); err == nil {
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
	t.attrs.NativeIcon = native
	return nil
}

// SetMenu sets or removes the menu. One that is open stays open. If it fails, the tray icon keeps the menu
// it has: with muda.ErrClosed for a closed menu, and with muda.ErrBusy for one that is open somewhere else or
// being changed. While the tray icon is hidden, a busy menu is no error, as upstream; SetVisible needs it then.
func (t *TrayIcon) SetMenu(menu muda.ContextMenu) error {
	owned := ownMenu(menu)
	if owned == nil && menu != nil {
		return muda.ErrClosed
	}
	if t.visible() {
		nsMenu, err := t.b.menuOf(owned)
		if err != nil {
			owned.Close()
			return err
		}
		t.b.kit.pool(func() { t.b.targets[t.trayTarget].setMenu(t.b.kit, nsMenu) })
	}
	if t.attrs.Menu != nil {
		t.attrs.Menu.Close()
	}
	t.attrs.Menu = owned
	return nil
}

// SetTooltip sets or removes the tooltip. It always succeeds.
func (t *TrayIcon) SetTooltip(tooltip *string) error {
	if t.visible() {
		t.b.kit.pool(func() {
			t.b.setTooltipInner(t.nsStatusItem, tooltip)
			t.b.updateDimensions(t.trayTarget)
		})
	}
	t.attrs.Tooltip = ownString(tooltip)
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
	t.attrs.Title = ownString(title)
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

// SetVisible shows the tray icon, as a new status item, or removes the status item. If showing fails, the
// tray icon stays hidden and keeps its icon and menu, so it can be tried again: a menu that was busy may be
// free then. An icon that was set while it was hidden is made into an image only now, as upstream.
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
	// Never change the system template flag of a shared named image.
	if t.attrs.NativeIcon == nil && t.visible() {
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
		defer b.kit.release(o)
	}
	b.kit.send(nsStatusItem, "setMenu:", menu)
	b.kit.send(button, "performClick:", id(0))
	b.kit.send(nsStatusItem, "setMenu:", id(0))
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

// StatusItem is the Retained<NSStatusItem> that TrayIcon::ns_status_item returns: an owner of the native
// status item. The item stays valid until Close, also when the tray icon is hidden or closed before.
type StatusItem struct {
	b        *Backend
	ptr      id
	released atomic.Bool
}

// NSStatusItem is TrayIcon::ns_status_item. It returns nil if the tray icon is hidden, and otherwise an owner
// that the caller has to close. It is ErrNotMainThread off the main thread.
func NSStatusItem(tray *trayicon.TrayIcon) (item *StatusItem, err error) {
	refused := tray.WithPlatform(func(p trayicon.PlatformTrayIcon) {
		t, ok := p.(*TrayIcon)
		if !ok {
			err = errOtherTray
			return
		}
		if t.visible() {
			t.b.kit.retain(t.nsStatusItem)
			item = &StatusItem{b: t.b, ptr: t.nsStatusItem}
		}
	})
	return item, errors.Join(refused, err)
}

// Pointer returns the NSStatusItem, or 0 after Close.
func (s *StatusItem) Pointer() uintptr {
	if s == nil || s.released.Load() {
		return 0
	}
	return uintptr(s.ptr)
}

// Close releases the status item, once. Off the main thread it leaves that to the main thread.
func (s *StatusItem) Close() {
	if s != nil && !s.released.Swap(true) {
		s.b.onMainThread(func() { s.b.kit.pool(func() { s.b.kit.release(s.ptr) }) })
	}
}

// onMainThread calls fn at once on the main thread, and otherwise leaves it to the main thread, which runs it
// when its event loop comes to it.
func (b *Backend) onMainThread(fn func()) {
	if b.kit.isMainThread() {
		fn()
		return
	}
	b.kit.dispatchMain(fn)
}

// Close is Drop. The last owner can be closed on any thread, because nobody could release the status item
// after an error here. Off the main thread it goes a little later.
func (t *TrayIcon) Close() {
	t.b.onMainThread(func() {
		t.remove()
		t.closeAttrs()
	})
}

const maxIconHeight = 22.0

// setIconForNSStatusItemButton implements set_icon_for_ns_status_item_button. An error
// leaves the button's current image in place.
func (b *Backend) setIconForNSStatusItemButton(nsStatusItem id, icon *trayicon.Icon, native *muda.NativeIconValue, iconIsTemplate bool, version trayicon.Version) error {
	button := b.kit.send(nsStatusItem, "button")
	if button == 0 {
		return errNoButton
	}
	if native != nil {
		return b.setNativeImage(button, *native)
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

	iconHeight := 18.0
	if version >= trayicon.Version027 {
		iconHeight = min(float64(height), maxIconHeight)
	}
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

// tray-icon 0.27.0 native_nsimage. AppKit shares named images across
// the process. Only resize an owned copy, preserving the aspect ratio.
func (b *Backend) setNativeImage(button id, icon muda.NativeIconValue) error {
	var name any = icon.Raw
	description := icon.Raw
	if icon.Kind != muda.NativeIconRaw {
		description = mudamacos.NativeImageSymbol(icon.Kind)
		value := b.kit.constant(description)
		if value == 0 {
			return errors.New("no AppKit image named " + description)
		}
		name = value
	}
	image := b.kit.send(b.kit.class("NSImage"), "imageNamed:", name)
	if image == 0 {
		return errors.New("no AppKit image named " + description)
	}
	size := b.kit.sendSize(image, "size")
	if size.height > maxIconHeight {
		image = b.kit.send(image, "copy")
		if image == 0 {
			return errBadImage
		}
		defer b.kit.release(image)
		b.kit.send(image, "setSize:", nsSize{size.width / (size.height / maxIconHeight), maxIconHeight})
	}
	b.kit.send(button, "setImage:", image)
	b.kit.send(button, "setImagePosition:", uint64(imageLeft))
	return nil
}
