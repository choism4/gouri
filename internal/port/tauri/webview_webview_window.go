// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/webview/webview_window.rs.

package tauri

import "github.com/choism4/gouri/internal/port/tauriutils"

type WebviewWindow struct {
	managerRef
	Window  *Window
	Webview *Webview
}

func buildConfiguredWindow(app *App, cfg *tauriutils.WindowConfig) (*WebviewWindow, error) {
	return nil, MissingSliceError{"webview/webview_window.rs"}
}
