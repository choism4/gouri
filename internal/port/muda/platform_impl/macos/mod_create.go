// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/mod.rs: creation of NSMenuItems, titles and icons.

package macos

import (
	"strings"
	"unicode/utf16"

	"github.com/choism4/gouri/internal/port/muda"
)

// createNS is MenuItemKind::create_ns: a new instance of kind for the NSMenu with the number menuID. The
// result is to be released.
func (b *Backend) createNS(kind muda.MenuItemKind, menuID uint32) (nsItem id, err error) {
	args := kind.PlatformAttachArgs()
	defer args.Close()
	owner := kind.Platform()
	defer owner.Close()
	item, ok := owner.Item().(*PlatformMenuItem)
	if !ok {
		return 0, muda.ErrClosed
	}
	if item.busy {
		return 0, muda.ErrBusy
	}
	defer item.borrow()()
	defer func() {
		// Those of an instance that was not made, or that came when it was in nsMenus already.
		for missed, ok := item.nextMissed(); ok; missed, ok = item.nextMissed() {
			missed.item.Close()
		}
	}()
	if !b.kit.isMainThread() {
		return 0, errNotOnMainThread
	}

	switch kind := kind.(type) {
	case muda.MenuItemKindSubmenu:
		children := kind.Items()
		nsItem, err = item.createNSSubmenu(args, children, menuID)
		for _, child := range children {
			child.Close()
		}
	case muda.MenuItemKindPredefined:
		itemType := kind.Item.ItemType()
		nsItem, err = item.createNSPredefinedItem(args, itemType.Kind, owner, menuID)
		itemType.Close()
	case muda.MenuItemKindCheck:
		nsItem, err = item.createNSCheckItem(args, owner, menuID)
	case muda.MenuItemKindIcon:
		nsItem, err = item.createNSIconItem(args, owner, menuID)
	default:
		nsItem, err = item.createNSItem(args, owner, menuID)
	}
	if err != nil {
		return 0, err
	}

	if args.StyledText != nil {
		attributed := b.buildAttributedTitle(args.StyledText)
		b.kit.send(nsItem, "setAttributedTitle:", attributed)
		b.kit.release(attributed)
	}
	return nsItem, nil
}

// file adds an instance under its parent, which becomes another owner of it.
func (p *PlatformMenuItem) file(menuID uint32, nsItem id) {
	p.b.kit.retain(nsItem)
	p.nsMenuItems[menuID] = append(p.nsMenuItems[menuID], nsItem)
}

// createNSSubmenu returns an error if one of the children cannot be created. As upstream, the instances
// of the children before it then stay in nsMenuItems for a menu that does not exist, and are never freed.
func (p *PlatformMenuItem) createNSSubmenu(args muda.PlatformAttachArgs, children []muda.MenuItemKind, menuID uint32) (id, error) {
	kit := p.b.kit
	title := stripMnemonic(args.Text)

	nsMenuItem := kit.send(kit.send(kit.class("NSMenuItem"), "alloc"),
		"initWithTitle:action:keyEquivalent:", title, sel(""), "")
	nsSubmenu := p.b.newNSMenu()
	fail := func(err error) (id, error) {
		kit.release(nsSubmenu)
		kit.release(nsMenuItem)
		return 0, err
	}
	kit.send(nsSubmenu, "setTitle:", title)

	kit.send(nsMenuItem, "setSubmenu:", nsSubmenu)
	kit.send(nsSubmenu, "setAutoenablesItems:", false)

	kit.send(nsMenuItem, "setEnabled:", args.Enabled)
	if err := p.b.menuItemSetIconType(nsMenuItem, args.Icon); err != nil {
		return fail(err)
	}

	number := counter.Next()
	for _, child := range children {
		nsItem, err := p.b.createNS(child, number)
		if err != nil {
			return fail(err)
		}
		kit.send(nsSubmenu, "addItem:", nsItem)
		kit.release(nsItem)
	}

	menu := p.b.newNSMenuRef(number, nsSubmenu)
	// Children that were removed since the caller listed them, and those that are removed while this goes
	// on. Upstream would have panicked. RemoveAt must not find the new menu before, because its positions
	// are those of the menus that are up to date.
	for missed, ok := p.nextMissed(); ok; missed, ok = p.nextMissed() {
		withItem(missed.item, func(child *PlatformMenuItem, descendants []muda.MenuItemKind) {
			child.removeInstanceForParentAtPosition(menu, missed.position, descendants)
		})
		missed.item.Close()
	}
	p.nsMenus[menuID] = append(p.nsMenus[menuID], menu)
	p.file(menuID, nsMenuItem)
	return nsMenuItem, nil
}

// createActionItem is the common part of the three functions after it: an NSMenuItem that is its own
// target, and to which owner belongs once prepare is done.
func (p *PlatformMenuItem) createActionItem(args muda.PlatformAttachArgs, owner muda.PlatformItemRef, menuID uint32, prepare func(nsMenuItem id) error) (id, error) {
	kit := p.b.kit
	nsMenuItem, err := p.b.createNSMenuItem(args.Text, selCustomAction, args.Accelerator)
	if err != nil {
		return 0, err
	}
	kit.send(nsMenuItem, "setTarget:", nsMenuItem)
	kit.send(nsMenuItem, "setEnabled:", args.Enabled)
	if err := prepare(nsMenuItem); err != nil {
		kit.release(nsMenuItem)
		return 0, err
	}
	p.b.owners[nsMenuItem] = owner.Clone()
	p.file(menuID, nsMenuItem)
	return nsMenuItem, nil
}

func (p *PlatformMenuItem) createNSItem(args muda.PlatformAttachArgs, owner muda.PlatformItemRef, menuID uint32) (id, error) {
	return p.createActionItem(args, owner, menuID, func(id) error { return nil })
}

func (p *PlatformMenuItem) createNSCheckItem(args muda.PlatformAttachArgs, owner muda.PlatformItemRef, menuID uint32) (id, error) {
	return p.createActionItem(args, owner, menuID, func(nsMenuItem id) error {
		if args.Checked {
			p.b.kit.send(nsMenuItem, "setState:", stateOn)
		}
		return nil
	})
}

func (p *PlatformMenuItem) createNSIconItem(args muda.PlatformAttachArgs, owner muda.PlatformItemRef, menuID uint32) (id, error) {
	return p.createActionItem(args, owner, menuID, func(nsMenuItem id) error {
		return p.b.menuItemSetIconType(nsMenuItem, args.Icon)
	})
}

func (p *PlatformMenuItem) createNSPredefinedItem(args muda.PlatformAttachArgs, kind muda.PredefinedKind, owner muda.PlatformItemRef, menuID uint32) (id, error) {
	kit := p.b.kit
	nsMenuItemClass := kit.class("NSMenuItem")

	var nsMenuItem id
	switch {
	case kind == muda.PredefinedSeparator:
		nsMenuItem = kit.send(nsMenuItemClass, "separatorItem")
		kit.retain(nsMenuItem)
	// The method is there from macOS 14, which is what upstream asks for.
	case kind == muda.PredefinedSectionHeader &&
		kit.sendBool(nsMenuItemClass, "respondsToSelector:", sel("sectionHeaderWithTitle:")):
		nsMenuItem = kit.send(nsMenuItemClass, "sectionHeaderWithTitle:", stripMnemonic(args.Text))
		kit.retain(nsMenuItem)
	default:
		var err error
		if nsMenuItem, err = p.b.createNSMenuItem(args.Text, selector(kind), args.Accelerator); err != nil {
			return 0, err
		}
		if kind == muda.PredefinedAbout {
			kit.send(nsMenuItem, "setTarget:", nsMenuItem)
			p.b.owners[nsMenuItem] = owner.Clone()
		}
	}

	kit.send(nsMenuItem, "setEnabled:", args.Enabled)

	if kind == muda.PredefinedServices {
		p.isServicesMenu = true
		// macOS fills an empty menu that is the services menu of the application.
		servicesMenu := p.b.newNSMenu()
		kit.send(p.b.sharedApplication(), "setServicesMenu:", servicesMenu)
		kit.send(nsMenuItem, "setSubmenu:", servicesMenu)
		kit.release(servicesMenu)
	}

	p.file(menuID, nsMenuItem)
	return nsMenuItem, nil
}

// buildAttributedTitle strips the mnemonics of the parts too, which upstream does at both callers. The
// result is to be released.
func (b *Backend) buildAttributedTitle(parts []muda.StyledTextPart) id {
	texts := make([]string, len(parts))
	for i, part := range parts {
		texts[i] = stripMnemonic(part.Text)
	}
	combined := strings.Join(texts, "")
	attributed := b.kit.send(b.kit.send(b.kit.class("NSMutableAttributedString"), "alloc"), "initWithString:", combined)
	font := b.kit.send(b.kit.class("NSFont"), "menuFontOfSize:", 0.0)
	b.kit.send(attributed, "addAttribute:value:range:",
		b.kit.constant("NSFontAttributeName"), font, nsRange{0, utf16Len(combined)})
	offset := 0
	for i, part := range parts {
		length := utf16Len(texts[i])
		if length > 0 && part.Style == muda.TextStyleSecondary {
			color := b.kit.send(b.kit.class("NSColor"), "secondaryLabelColor")
			b.kit.send(attributed, "addAttribute:value:range:",
				b.kit.constant("NSForegroundColorAttributeName"), color, nsRange{offset, length})
		}
		offset += length
	}
	return attributed
}

func utf16Len(s string) (n int) {
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// menuItemIconSize is the height of an icon, and the width of a native one.
const menuItemIconSize = 18

// menuItemSetIconType is menuitem_set_icon_type with the two functions it calls. The error is where
// upstream panics; the item then keeps its image.
func (b *Backend) menuItemSetIconType(menuItem id, icon *muda.IconType) error {
	nsImage, err := b.iconImage(icon)
	if err != nil {
		return err
	}
	b.kit.send(menuItem, "setImage:", nsImage)
	b.kit.release(nsImage)
	return nil
}

// iconImage returns the image of icon, to be released. It is 0 for no icon and for an unknown name.
func (b *Backend) iconImage(icon *muda.IconType) (id, error) {
	switch {
	case icon != nil && icon.Custom != nil:
		if inner, ok := icon.Custom.Inner().(*PlatformIcon); ok {
			return inner.toNSImage(b.kit, menuItemIconSize)
		}
	case icon != nil && icon.Native != nil:
		return b.nativeIconImage(*icon.Native), nil
	}
	return 0, nil
}

// nativeIconImage changes the size of the image that all users of that name share. As upstream.
func (b *Backend) nativeIconImage(icon muda.NativeIconValue) id {
	var name any = icon.Raw
	if icon.Kind != muda.NativeIconRaw {
		name = b.kit.constant(namedImg(icon.Kind))
	}
	nsImage := b.kit.send(b.kit.class("NSImage"), "imageNamed:", name)
	if nsImage != 0 {
		b.kit.retain(nsImage)
		b.kit.send(nsImage, "setSize:", nsSize{menuItemIconSize, menuItemIconSize})
	}
	return nsImage
}
