// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/window/mod.rs.

package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

type WindowMenu struct {
	Menu      *Menu
	IsAppWide bool
}
type Window struct {
	managerRef
	detached rt.DetachedWindow
	menu     *WindowMenu
}

func (w *Window) Label() string                 { return w.detached.Label }
func (w *Window) Dispatcher() rt.WindowDispatch { return w.detached.Dispatcher }
func newWindow(h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
	return nil, MissingSliceError{"window/mod.rs"}
}
