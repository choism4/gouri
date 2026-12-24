// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/windows"
)

func (s windowsMenus) contextHandle(menu muda.ContextMenu) (uintptr, error) {
	return s.hpopupmenu(menu), nil
}

func (windowsMenus) keyCommand(menu *muda.Menu, key uint16, ctrl, shift, alt bool) (uint32, bool) {
	return windows.KeyCommand(menu, key, ctrl, shift, alt)
}

func (s windowsMenus) runCommand(menu *muda.Menu, w *Window, id uint32) (ok bool) {
	_ = s.with(w, func(h windows.HWND) error {
		ok = windows.RunCommand(menu, h, id)
		return nil
	})
	return ok
}
