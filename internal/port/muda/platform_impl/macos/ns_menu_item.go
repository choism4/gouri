// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from muda 0.20.0, src/platform_impl/macos/ns_menu_item.rs.
//
// The class itself is in appkit_darwin.go. Its instance variable is Backend.owners.

package macos

import "github.com/choism4/gouri/internal/port/muda"

// nativeCustomAction is customAction:. It runs on the main thread, inside a pool.
func (b *Backend) nativeCustomAction(self id) { b.guard("customAction:", func() { b.action(self) }) }

// nativeCustomShowAboutPanel is customShowAboutPanel:.
func (b *Backend) nativeCustomShowAboutPanel(self id) {
	b.guard("customShowAboutPanel:", func() { b.showAboutPanel(self) })
}

// nativeMenuItemDealloc drops the instance variable, before dealloc of the superclass.
func (b *Backend) nativeMenuItemDealloc(self id) {
	b.guard("dealloc", func() {
		if owner, ok := b.owners[self]; ok {
			delete(b.owners, self)
			owner.Close()
		}
	})
}

// newNSMenuItem is NsMenuItem::new. The result is to be released.
func (b *Backend) newNSMenuItem(title string, action sel, keyEquivalent string) id {
	return b.kit.send(b.kit.send(b.kit.class(classMenuItem), "alloc"),
		"initWithTitle:action:keyEquivalent:", title, action, keyEquivalent)
}

// createNSMenuItem is NsMenuItem::create. The result is to be released.
func (b *Backend) createNSMenuItem(title string, selector sel, accelerator *muda.MenuAccelerator) (id, error) {
	title = stripMnemonic(title)

	var key string
	var mask nsEventModifierFlags
	if accelerator != nil {
		var err error
		if key, err = keyEquivalent(accelerator); err != nil {
			return 0, err
		}
		mask = modifierMask(accelerator)
	}

	item := b.newNSMenuItem(title, selector, key)
	b.kit.send(item, "setKeyEquivalentModifierMask:", uint64(mask))
	return item, nil
}
