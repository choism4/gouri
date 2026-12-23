// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/mod.rs: impl NsMenuItem, what a click does.

package macos

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/muda"
)

// clicked returns the owner of the PlatformMenuItem behind an NSMenuItem, to be closed. The event handler
// may remove the NSMenuItem, and with it the entry in owners. Upstream panics if there is none.
func (b *Backend) clicked(self id) (owner muda.PlatformItemRef, item *PlatformMenuItem, ok bool) {
	owner = b.owners[self].Clone()
	if item, ok = owner.Item().(*PlatformMenuItem); !ok {
		slog.Error("muda: a menu item was clicked before it was ready")
	}
	return owner, item, ok
}

func (b *Backend) action(self id) {
	owner, item, ok := b.clicked(self)
	if !ok {
		return
	}
	defer owner.Close()

	switch click := item.click; click.Kind {
	case muda.MenuItemActionEmit:
		muda.SendMenuEvent(muda.MenuEvent{Id: click.ID})
	case muda.MenuItemActionToggle:
		if state, ok := click.CheckState.Upgrade(); ok {
			err := owner.WithMut(func(muda.PlatformMenuItem) {
				var checked bool
				state.Mut(func(s *muda.CheckMenuItemState) {
					s.Checked = !s.Checked
					checked = s.Checked
				})
				item.SetChecked(checked)
			})
			state.Close()
			if err != nil { // upstream panics before it changes anything
				slog.Error("muda: a check item was clicked while it was being changed", "error", err)
				return
			}
		}
		muda.SendMenuEvent(muda.MenuEvent{Id: click.ID})
	default:
		slog.Error("muda: predefined menu item used the generic click action")
	}
}

// aboutPanelOptionCopyright has no constant in AppKit. See
// https://developer.apple.com/documentation/appkit/nsapplication/1428479-orderfrontstandardaboutpanelwith#discussion
const aboutPanelOptionCopyright = "Copyright"

func (b *Backend) showAboutPanel(self id) {
	owner, item, ok := b.clicked(self)
	if !ok {
		return
	}
	defer owner.Close()

	state, ok := item.click.Predef.Upgrade()
	if !ok {
		return
	}
	var itemType muda.PredefinedMenuItemType
	state.Read(func(s *muda.PredefinedMenuItemState) { itemType = s.PredefinedItemType.Clone() })
	state.Close()
	defer itemType.Close()
	if itemType.Kind != muda.PredefinedAbout {
		return
	}
	about := itemType.About
	if about == nil {
		b.kit.send(b.sharedApplication(), "orderFrontStandardAboutPanel:", self)
		return
	}

	options := b.kit.send(b.kit.class("NSMutableDictionary"), "dictionary")
	set := func(key, value any) { b.kit.send(options, "setObject:forKey:", value, key) }
	for _, option := range []struct {
		key   string
		value *string
	}{
		{"NSAboutPanelOptionApplicationName", about.Name},
		{"NSAboutPanelOptionApplicationVersion", about.Version},
		{"NSAboutPanelOptionVersion", about.ShortVersion},
	} {
		if option.value != nil {
			set(b.kit.constant(option.key), *option.value)
		}
	}
	if about.Copyright != nil {
		set(aboutPanelOptionCopyright, *about.Copyright)
	}
	if about.Icon != nil {
		if inner, ok := about.Icon.Inner().(*PlatformIcon); ok {
			// Upstream panics if there is no image. The panel then has no icon.
			if nsImage, err := inner.toNSImage(b.kit, 0); err != nil {
				slog.Error("muda: cannot show the icon in the About panel", "error", err)
			} else {
				set(b.kit.constant("NSAboutPanelOptionApplicationIcon"), nsImage)
				b.kit.release(nsImage)
			}
		}
	}
	if about.Credits != nil {
		credits := b.kit.send(b.kit.send(b.kit.class("NSAttributedString"), "alloc"), "initWithString:", *about.Credits)
		set(b.kit.constant("NSAboutPanelOptionCredits"), credits)
		b.kit.release(credits)
	}
	b.kit.send(b.sharedApplication(), "orderFrontStandardAboutPanelWithOptions:", options)
}
