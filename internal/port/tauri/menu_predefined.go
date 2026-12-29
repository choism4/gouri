// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/predefined.rs.

package tauri

import "github.com/choism4/gouri/internal/port/muda"

// gtkVersion is that of the feature gtk3 of muda, which is the one that tauri asks for.
const gtkVersion = 3

type newPredefined func(b muda.PlatformBackend, os muda.TargetOS, gtk int, text *string) *muda.PredefinedMenuItem

func newPredefinedMenuItem(manager Manager, text *string, create newPredefined) (*PredefinedMenuItem, error) {
	m := new(PredefinedMenuItem)
	err := newOnMain(&m.menuHandle, manager, func(system menuSystem) (*muda.PredefinedMenuItem, error) {
		return create(system, system.targetOS(), gtkVersion, text), nil
	})
	if err != nil {
		return nil, err
	}
	return m, nil
}

// NewSeparator is a separator menu item.
func NewSeparator(manager Manager) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, nil, func(b muda.PlatformBackend, os muda.TargetOS, gtk int, _ *string) *muda.PredefinedMenuItem {
		return muda.NewSeparator(b, os, gtk)
	})
}

// NewAbout is an app about menu item. text nil is that of the system, metadata may be nil.
func NewAbout(manager Manager, text *string, metadata *AboutMetadata) (*PredefinedMenuItem, error) {
	native, err := nativeAbout(metadata, manager)
	if err != nil {
		return nil, err
	}
	if native != nil {
		defer closeMenuIcon(native.Icon)
	}
	return newPredefinedMenuItem(manager, text, func(b muda.PlatformBackend, os muda.TargetOS, gtk int, text *string) *muda.PredefinedMenuItem {
		return muda.NewAbout(b, os, gtk, text, native)
	})
}

// NewCopy is a copy menu item. text nil is that of the system.
func NewCopy(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewCopy)
}

// NewCut is a cut menu item. text nil is that of the system.
func NewCut(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewCut)
}

// NewPaste is a paste menu item. text nil is that of the system.
func NewPaste(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewPaste)
}

// NewSelectAll is a select all menu item. text nil is that of the system.
func NewSelectAll(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewSelectAll)
}

// NewUndo is an undo menu item. text nil is that of the system.
func NewUndo(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewUndo)
}

// NewRedo is a redo menu item. text nil is that of the system.
func NewRedo(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewRedo)
}

// NewMinimize is a minimize window menu item. text nil is that of the system.
func NewMinimize(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewMinimize)
}

// NewMaximize is a maximize window menu item. text nil is that of the system.
func NewMaximize(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewMaximize)
}

// NewFullscreen is a fullscreen menu item. text nil is that of the system.
func NewFullscreen(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewFullscreen)
}

// NewHide is a hide window menu item. text nil is that of the system.
func NewHide(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewHide)
}

// NewHideOthers is a hide other windows menu item. text nil is that of the system.
func NewHideOthers(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewHideOthers)
}

// NewShowAll is a show all app windows menu item. text nil is that of the system.
func NewShowAll(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewShowAll)
}

// NewCloseWindow is a close window menu item. text nil is that of the system.
func NewCloseWindow(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewCloseWindow)
}

// NewQuit is a quit app menu item. text nil is that of the system.
func NewQuit(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewQuit)
}

// NewServices is a services menu item. text nil is that of the system.
func NewServices(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewServices)
}

// NewBringAllToFront is a "Bring all to front" menu item. text nil is that of the system.
func NewBringAllToFront(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewBringAllToFront)
}

// Text gets the text for this menu item.
func (m *PredefinedMenuItem) Text() (string, error) { return itemText(&m.menuHandle) }

// SetText sets the text for this menu item; see MenuItem.SetText.
func (m *PredefinedMenuItem) SetText(text string) error { return setItemText(&m.menuHandle, text) }

// NewSectionHeader creates a non-interactive section title.
func NewSectionHeader(manager Manager, text string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, &text, func(b muda.PlatformBackend, os muda.TargetOS, gtk int, text *string) *muda.PredefinedMenuItem {
		return muda.NewSectionHeader(b, os, gtk, *text)
	})
}

// NewPasteAndMatchStyle creates the Paste and Match Style menu item.
func NewPasteAndMatchStyle(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewPasteAndMatchStyle)
}

// NewDelete creates the Delete menu item.
func NewDelete(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewDelete)
}

// NewZoom creates the Zoom menu item.
func NewZoom(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewZoom)
}

// NewActualSize creates the Actual Size menu item.
func NewActualSize(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewActualSize)
}

// NewZoomIn creates the Zoom In menu item.
func NewZoomIn(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewZoomIn)
}

// NewZoomOut creates the Zoom Out menu item.
func NewZoomOut(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewZoomOut)
}

// NewStartSpeaking creates the Start Speaking menu item.
func NewStartSpeaking(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewStartSpeaking)
}

// NewStopSpeaking creates the Stop Speaking menu item.
func NewStopSpeaking(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewStopSpeaking)
}

// NewStartDictation creates the Start Dictation menu item.
func NewStartDictation(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewStartDictation)
}

// NewEmojiAndSymbols creates the Emoji and Symbols menu item.
func NewEmojiAndSymbols(manager Manager, text *string) (*PredefinedMenuItem, error) {
	return newPredefinedMenuItem(manager, text, muda.NewEmojiAndSymbols)
}
