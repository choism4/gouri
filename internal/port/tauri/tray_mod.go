// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/mod.rs.

package tauri

type TrayIcon struct{ id string }
type TrayIconEvent struct {
	ID    string
	Event any
}

func (t *TrayIcon) ID() string           { return t.id }
func (t *TrayIcon) ResourceName() string { return "TrayIcon" }
func (t *TrayIcon) Close()               { panic(MissingSliceError{"tray/mod.rs close"}) }
