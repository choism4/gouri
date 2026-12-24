// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/builders/menu.rs.

package tauri

import "github.com/choism4/gouri/internal/port/tauri/image"

type builderItem struct {
	item IsMenuItem
	err  error
}

// sharedMenuBuilder has the methods that shared_menu_builder! makes. An item is created at once, and its
// error is that of Build. The setters return the builder itself. Build uses it up: after that a setter
// does nothing, and Build again is an error. A builder that is not built has to be closed.
type sharedMenuBuilder[B any] struct {
	self    B
	manager Manager
	id      *string
	items   []builderItem
	used    bool
}

// Close releases the items of a builder that is not built.
func (b *sharedMenuBuilder[B]) Close() {
	b.used = true
	for _, i := range b.items {
		if i.item != nil {
			i.item.Close()
		}
	}
	b.items = nil
}

// build appends the items to a new menu.
func (b *sharedMenuBuilder[B]) build(menu interface {
	Append(IsMenuItem) error
	Close()
}) error {
	for _, i := range b.items {
		err := i.err
		if err == nil {
			err = menu.Append(i.item)
		}
		if err != nil {
			menu.Close()
			return err
		}
	}
	return nil
}

func addNew[B any, I IsMenuItem](b *sharedMenuBuilder[B], create func(Manager) (I, error)) B {
	if !b.used {
		item, err := create(b.manager)
		if err != nil {
			b.items = append(b.items, builderItem{err: err})
		} else {
			b.items = append(b.items, builderItem{item: item})
		}
	}
	return b.self
}

func (b *sharedMenuBuilder[B]) predefined(create func(Manager, *string) (*PredefinedMenuItem, error), text *string) B {
	return addNew(b, func(m Manager) (*PredefinedMenuItem, error) { return create(m, text) })
}

// ID sets the id for this menu.
func (b *sharedMenuBuilder[B]) ID(id string) B {
	if !b.used {
		b.id = &id
	}
	return b.self
}

// Item adds this item to the menu.
func (b *sharedMenuBuilder[B]) Item(item IsMenuItem) B {
	return addNew(b, func(Manager) (MenuItemKind, error) { return kindOf(item) })
}

// Items adds these items to the menu.
func (b *sharedMenuBuilder[B]) Items(items ...IsMenuItem) B {
	for _, item := range items {
		b.Item(item)
	}
	return b.self
}

// Text adds a MenuItem to the menu.
func (b *sharedMenuBuilder[B]) Text(id, text string) B {
	return addNew(b, func(m Manager) (*MenuItem, error) { return NewMenuItemWithID(m, id, text, true, nil) })
}

// Check adds a CheckMenuItem to the menu.
func (b *sharedMenuBuilder[B]) Check(id, text string) B {
	return addNew(b, func(m Manager) (*CheckMenuItem, error) { return NewCheckMenuItemWithID(m, id, text, true, true, nil) })
}

// Icon adds an IconMenuItem to the menu.
func (b *sharedMenuBuilder[B]) Icon(id, text string, icon image.Image) B {
	return addNew(b, func(m Manager) (*IconMenuItem, error) { return NewIconMenuItemWithID(m, id, text, true, &icon, nil) })
}

// NativeIcon adds an IconMenuItem with a native icon to the menu.
func (b *sharedMenuBuilder[B]) NativeIcon(id, text string, icon NativeIcon) B {
	return addNew(b, func(m Manager) (*IconMenuItem, error) {
		return NewIconMenuItemWithIDAndNativeIcon(m, id, text, true, &icon, nil)
	})
}

// Separator adds a separator menu item to the menu.
func (b *sharedMenuBuilder[B]) Separator() B { return addNew(b, NewSeparator) }

// About adds an about menu item to the menu.
func (b *sharedMenuBuilder[B]) About(metadata *AboutMetadata) B {
	return addNew(b, func(m Manager) (*PredefinedMenuItem, error) { return NewAbout(m, nil, metadata) })
}

// AboutWithText adds an about menu item with the specified text to the menu.
func (b *sharedMenuBuilder[B]) AboutWithText(text string, metadata *AboutMetadata) B {
	return addNew(b, func(m Manager) (*PredefinedMenuItem, error) { return NewAbout(m, &text, metadata) })
}

// Copy adds a copy menu item to the menu.
func (b *sharedMenuBuilder[B]) Copy() B { return b.predefined(NewCopy, nil) }

// CopyWithText is Copy with the specified text.
func (b *sharedMenuBuilder[B]) CopyWithText(text string) B { return b.predefined(NewCopy, &text) }

// Cut adds a cut menu item to the menu.
func (b *sharedMenuBuilder[B]) Cut() B { return b.predefined(NewCut, nil) }

// CutWithText is Cut with the specified text.
func (b *sharedMenuBuilder[B]) CutWithText(text string) B { return b.predefined(NewCut, &text) }

// Paste adds a paste menu item to the menu.
func (b *sharedMenuBuilder[B]) Paste() B { return b.predefined(NewPaste, nil) }

// PasteWithText is Paste with the specified text.
func (b *sharedMenuBuilder[B]) PasteWithText(text string) B { return b.predefined(NewPaste, &text) }

// SelectAll adds a select all menu item to the menu.
func (b *sharedMenuBuilder[B]) SelectAll() B { return b.predefined(NewSelectAll, nil) }

// SelectAllWithText is SelectAll with the specified text.
func (b *sharedMenuBuilder[B]) SelectAllWithText(text string) B {
	return b.predefined(NewSelectAll, &text)
}

// Undo adds an undo menu item to the menu.
func (b *sharedMenuBuilder[B]) Undo() B { return b.predefined(NewUndo, nil) }

// UndoWithText is Undo with the specified text.
func (b *sharedMenuBuilder[B]) UndoWithText(text string) B { return b.predefined(NewUndo, &text) }

// Redo adds a redo menu item to the menu.
func (b *sharedMenuBuilder[B]) Redo() B { return b.predefined(NewRedo, nil) }

// RedoWithText is Redo with the specified text.
func (b *sharedMenuBuilder[B]) RedoWithText(text string) B { return b.predefined(NewRedo, &text) }

// Minimize adds a minimize window menu item to the menu.
func (b *sharedMenuBuilder[B]) Minimize() B { return b.predefined(NewMinimize, nil) }

// MinimizeWithText is Minimize with the specified text.
func (b *sharedMenuBuilder[B]) MinimizeWithText(text string) B {
	return b.predefined(NewMinimize, &text)
}

// Maximize adds a maximize window menu item to the menu.
func (b *sharedMenuBuilder[B]) Maximize() B { return b.predefined(NewMaximize, nil) }

// MaximizeWithText is Maximize with the specified text.
func (b *sharedMenuBuilder[B]) MaximizeWithText(text string) B {
	return b.predefined(NewMaximize, &text)
}

// Fullscreen adds a fullscreen menu item to the menu.
func (b *sharedMenuBuilder[B]) Fullscreen() B { return b.predefined(NewFullscreen, nil) }

// FullscreenWithText is Fullscreen with the specified text.
func (b *sharedMenuBuilder[B]) FullscreenWithText(text string) B {
	return b.predefined(NewFullscreen, &text)
}

// Hide adds a hide window menu item to the menu.
func (b *sharedMenuBuilder[B]) Hide() B { return b.predefined(NewHide, nil) }

// HideWithText is Hide with the specified text.
func (b *sharedMenuBuilder[B]) HideWithText(text string) B { return b.predefined(NewHide, &text) }

// HideOthers adds a hide other windows menu item to the menu.
func (b *sharedMenuBuilder[B]) HideOthers() B { return b.predefined(NewHideOthers, nil) }

// HideOthersWithText is HideOthers with the specified text.
func (b *sharedMenuBuilder[B]) HideOthersWithText(text string) B {
	return b.predefined(NewHideOthers, &text)
}

// ShowAll adds a show all app windows menu item to the menu.
func (b *sharedMenuBuilder[B]) ShowAll() B { return b.predefined(NewShowAll, nil) }

// ShowAllWithText is ShowAll with the specified text.
func (b *sharedMenuBuilder[B]) ShowAllWithText(text string) B { return b.predefined(NewShowAll, &text) }

// CloseWindow adds a close window menu item to the menu.
func (b *sharedMenuBuilder[B]) CloseWindow() B { return b.predefined(NewCloseWindow, nil) }

// CloseWindowWithText is CloseWindow with the specified text.
func (b *sharedMenuBuilder[B]) CloseWindowWithText(text string) B {
	return b.predefined(NewCloseWindow, &text)
}

// Quit adds a quit app menu item to the menu.
func (b *sharedMenuBuilder[B]) Quit() B { return b.predefined(NewQuit, nil) }

// QuitWithText is Quit with the specified text.
func (b *sharedMenuBuilder[B]) QuitWithText(text string) B { return b.predefined(NewQuit, &text) }

// Services adds a services menu item to the menu.
func (b *sharedMenuBuilder[B]) Services() B { return b.predefined(NewServices, nil) }

// ServicesWithText is Services with the specified text.
func (b *sharedMenuBuilder[B]) ServicesWithText(text string) B {
	return b.predefined(NewServices, &text)
}

// BringAllToFront adds a "Bring all to front" menu item to the menu.
func (b *sharedMenuBuilder[B]) BringAllToFront() B { return b.predefined(NewBringAllToFront, nil) }

// BringAllToFrontWithText is BringAllToFront with the specified text.
func (b *sharedMenuBuilder[B]) BringAllToFrontWithText(text string) B {
	return b.predefined(NewBringAllToFront, &text)
}

// MenuBuilder is a builder type for Menu.
type MenuBuilder struct {
	sharedMenuBuilder[*MenuBuilder]
}

// NewMenuBuilder creates a new menu builder.
func NewMenuBuilder(manager Manager) *MenuBuilder {
	b := new(MenuBuilder)
	b.self, b.manager = b, manager
	return b
}

// NewMenuBuilderWithID creates a new menu builder with the specified id.
func NewMenuBuilderWithID(manager Manager, id string) *MenuBuilder {
	return NewMenuBuilder(manager).ID(id)
}

// Build builds this menu.
func (b *MenuBuilder) Build() (*Menu, error) {
	if b.used {
		return nil, errMoved
	}
	defer b.Close()
	menu, err := newMenu(b.manager, b.id)
	if err == nil {
		err = b.build(menu)
	}
	if err != nil {
		return nil, err
	}
	return menu, nil
}

// SubmenuBuilder is a builder type for Submenu.
type SubmenuBuilder struct {
	sharedMenuBuilder[*SubmenuBuilder]
	text       string
	enabled    bool
	icon       *image.Image
	nativeIcon *NativeIcon
}

// NewSubmenuBuilder creates a new submenu builder.
func NewSubmenuBuilder(manager Manager, text string) *SubmenuBuilder {
	b := &SubmenuBuilder{text: text, enabled: true}
	b.self, b.manager = b, manager
	return b
}

// NewSubmenuBuilderWithID creates a new submenu builder with the specified id.
func NewSubmenuBuilderWithID(manager Manager, id, text string) *SubmenuBuilder {
	return NewSubmenuBuilder(manager, text).ID(id)
}

// SubmenuIcon sets an icon for the submenu, instead of a native icon.
func (b *SubmenuBuilder) SubmenuIcon(icon image.Image) *SubmenuBuilder {
	b.icon, b.nativeIcon = &icon, nil
	return b
}

// SubmenuNativeIcon sets a native icon for the submenu, instead of an icon.
func (b *SubmenuBuilder) SubmenuNativeIcon(icon NativeIcon) *SubmenuBuilder {
	b.icon, b.nativeIcon = nil, &icon
	return b
}

// Enabled sets the enabled state for the submenu.
func (b *SubmenuBuilder) Enabled(enabled bool) *SubmenuBuilder { b.enabled = enabled; return b }

// Build builds this submenu.
func (b *SubmenuBuilder) Build() (*Submenu, error) {
	if b.used {
		return nil, errMoved
	}
	defer b.Close()
	submenu, err := newSubmenu(b.manager, b.id, b.text, b.enabled, b.icon, b.nativeIcon)
	if err == nil {
		err = b.build(submenu)
	}
	if err != nil {
		return nil, err
	}
	return submenu, nil
}
