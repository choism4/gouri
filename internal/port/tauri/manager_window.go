// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/window.rs.

package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

func (m *AppManager) PrepareWindow(p *rt.PendingWindow) error {
	return MissingSliceError{"manager/window.rs prepare_window"}
}
func (m *AppManager) AttachWindow(h *AppHandle, d rt.DetachedWindow, menu *WindowMenu) (*Window, error) {
	return nil, MissingSliceError{"manager/window.rs attach_window"}
}
