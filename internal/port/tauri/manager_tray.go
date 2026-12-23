// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/tray.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/resources"
	"sync"
)

type trayEntry struct {
	id  string
	rid resources.ResourceId
}
type TrayManager struct {
	mu        sync.Mutex
	icons     []trayEntry
	listeners []func(*AppHandle, TrayIconEvent)
	handlers  map[string]func(*TrayIcon, TrayIconEvent)
}

func (m *TrayManager) Register(id string, rid resources.ResourceId, handler func(*TrayIcon, TrayIconEvent)) error {
	return MissingSliceError{"manager/tray.rs"}
}
