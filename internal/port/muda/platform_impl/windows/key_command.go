// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not a translation. Upstream leaves the keys of a menu bar to TranslateAcceleratorW, which does not see
// what is pressed in a web page. internal/desktopadapter asks here instead.

package windows

import (
	"maps"
	"slices"

	"github.com/choism4/gouri/internal/port/muda"
)

// KeyCommand returns the command id of the item in menu that a key belongs to, for WM_COMMAND. There is
// none for a disabled item, and for Copy, Cut, Paste, SelectAll, Undo and Redo: those press the same key
// again when they are chosen, so whoever takes the key from the page for them never comes to an end.
func KeyCommand(menu *muda.Menu, key uint16, ctrl, shift, alt bool) (id uint32, ok bool) {
	want := ACCEL{FVirt: FVIRTKEY, Key: key}
	for _, x := range []struct {
		down bool
		flag uint8
	}{{ctrl, FCONTROL}, {shift, FSHIFT}, {alt, FALT}} {
		if x.down {
			want.FVirt |= x.flag
		}
	}
	_ = withMenu(menu, func(m *PlatformMenu) error {
		entries := m.acceleratorTable.entries
		for _, i := range slices.Sorted(maps.Keys(entries)) { // the oldest first, as in rebuild
			if a := entries[i]; a.Key != want.Key || a.FVirt != want.FVirt {
				continue
			}
			ref, found := findByID(i, m.children)
			if !found {
				continue
			}
			item := platformItem(ref)
			edits := item.pressesKeys()
			enabled, known := item.IsEnabled()
			ref.Close()
			if edits {
				continue
			}
			id, ok = i, enabled || !known
			return nil
		}
		return nil
	})
	if !ok {
		return 0, false
	}
	return id, true
}

// pressesKeys is true for what runEditCommand does.
func (i *PlatformMenuItem) pressesKeys() bool {
	if i.click.Kind != muda.MenuItemActionPredefined {
		return false
	}
	state, ok := i.click.Predef.Upgrade()
	if !ok {
		return false
	}
	defer state.Close()
	edits := false
	state.Read(func(s *muda.PredefinedMenuItemState) {
		switch s.PredefinedItemType.Kind {
		case muda.PredefinedCopy, muda.PredefinedCut, muda.PredefinedPaste, muda.PredefinedSelectAll, muda.PredefinedUndo, muda.PredefinedRedo:
			edits = true
		}
	})
	return edits
}

// RunCommand does what the selection of the item with this command id in a context menu of hwnd does. It
// is for a menu that something else shows with TPM_RETURNCMD.
func RunCommand(menu *muda.Menu, hwnd HWND, id uint32) bool {
	var w *window
	var item muda.PlatformItemRef
	found := false
	_ = withMenu(menu, func(m *PlatformMenu) error {
		if w = watch(m.sys, hwnd); w != nil {
			item, found = findByID(id, m.children)
		}
		return nil
	})
	if w == nil {
		return false
	}
	defer w.release()
	return dispatchSelection(w, item, found)
}
