// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !windows

package desktopadapter

import "github.com/choism4/gouri/internal/port/tauri"

// Only Windows needs help with the keys of a menu bar.

func (m *Menus) connectKeys(*tauri.Context) {}
func (m *Menus) attachKeys(*tauri.Webview)  {}
