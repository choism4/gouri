// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs, the parts for macOS.

//go:build darwin && !ios

package tauri

import (
	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/muda/platform_impl/macos"
)

type macosMenus struct{ *macos.Backend }

func newMenuSystem(*AppHandle) (menuSystem, error) {
	b, err := macos.New()
	if err != nil {
		return nil, err
	}
	return macosMenus{b}, nil
}

func (macosMenus) targetOS() muda.TargetOS { return muda.TargetOSMacOS }

func (macosMenus) popup(menu muda.ContextMenu, w *Window, position dpi.Position) error {
	view, ok := any(w).(interface{ NSView() (uintptr, error) })
	if !ok {
		return MissingSliceError{"window/mod.rs ns_view"}
	}
	number, err := view.NSView()
	if err != nil {
		return nil // as upstream
	}
	_, err = macos.ShowContextMenuForNSView(menu, number, position)
	return err
}

func (macosMenus) initForApp(menu *muda.Menu) error   { return macos.InitForNSApp(menu) }
func (macosMenus) removeForApp(menu *muda.Menu) error { return macos.RemoveForNSApp(menu) }
func (macosMenus) setAsWindowsMenu(submenu *muda.Submenu) error {
	return macos.SetAsWindowsMenuForNSApp(submenu)
}
func (macosMenus) setAsHelpMenu(submenu *muda.Submenu) error {
	return macos.SetAsHelpMenuForNSApp(submenu)
}
