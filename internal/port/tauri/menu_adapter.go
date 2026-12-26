// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Not a translation. What internal/desktopadapter needs of the native menu and what muda has for users of
// that crate, but Tauri keeps to itself. All of it is for the main thread.

package tauri

import (
	"errors"

	"github.com/choism4/gouri/internal/port/muda"
)

// nativeMenuSystem is a menuSystem whose context menus have a handle.
type nativeMenuSystem interface {
	contextHandle(muda.ContextMenu) (uintptr, error)
}

// commandMenuSystem is a menuSystem whose items have a number (Windows).
type commandMenuSystem interface {
	keyCommand(menu *muda.Menu, key uint16, ctrl, shift, alt bool) (uint32, bool)
	runCommand(menu *muda.Menu, w *Window, id uint32) bool
}

// NativeHandle returns the NSMenu or HMENU that is shown as a context menu, and errors.ErrUnsupported
// where there is none. It is valid as long as the menu.
func (m *Menu) NativeHandle() (handle uintptr, err error) {
	err = withNativeMenu(m, func(n *muda.Menu, target menuTarget) (err error) {
		system, ok := target.(nativeMenuSystem)
		if !ok {
			return errors.ErrUnsupported
		}
		handle, err = system.contextHandle(n)
		return err
	})
	if errors.Is(err, errors.ErrUnsupported) {
		err = errors.ErrUnsupported
	}
	return handle, err
}

func withMenuCommands(m *Menu, f func(*muda.Menu, commandMenuSystem) bool) (ok bool) {
	_ = withNativeMenu(m, func(n *muda.Menu, target menuTarget) error {
		if system, is := target.(commandMenuSystem); is {
			ok = f(n, system)
		}
		return nil
	})
	return ok
}

// KeyCommand returns the command of the enabled item that a virtual key belongs to. Only Windows has it.
func (m *Menu) KeyCommand(key uint16, ctrl, shift, alt bool) (id uint32, ok bool) {
	ok = withMenuCommands(m, func(n *muda.Menu, s commandMenuSystem) (ok bool) {
		id, ok = s.keyCommand(n, key, ctrl, shift, alt)
		return ok
	})
	return id, ok
}

// RunCommand does what a click on the item with this command does. Only Windows has it.
func (m *Menu) RunCommand(w *Window, id uint32) bool {
	return withMenuCommands(m, func(n *muda.Menu, s commandMenuSystem) bool { return s.runCommand(n, w, id) })
}

// Forget takes the menu off the list that App keeps for the accelerators, unless a window or the
// application still has it. RemoveMenu does that too, but not the end of a window: upstream a menu stays on
// the list then, because other windows may share it.
func (m *Menu) Forget() { m.AppHandle().core.RemoveMenuFromStashByID(m.ID()) }
