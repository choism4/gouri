// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/webview.rs.

package tauri

import rt "github.com/choism4/gouri/internal/port/tauriruntime"

func (m *AppManager) PrepareWebview(owner Manager, p *rt.PendingWebview, windowLabel string) error {
	return MissingSliceError{"manager/webview.rs prepare_webview"}
}
func (m *AppManager) AttachWebview(w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
	return nil, MissingSliceError{"manager/webview.rs attach_webview"}
}
