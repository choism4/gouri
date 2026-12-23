// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/menu.rs.

package tauri

import (
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"sync"
)

type MenuManager struct {
	mu        sync.Mutex
	menu      *Menu
	stash     map[string]*Menu
	listeners []func(*AppHandle, MenuEvent)
	windows   map[string]func(*Window, MenuEvent)
}

func (m *MenuManager) PrepareWindowMenuCreationHandler(menu *WindowMenu, theme *tauriutils.Theme) (func(rt.RawWindow), error) {
	return nil, MissingSliceError{"manager/menu.rs"}
}
