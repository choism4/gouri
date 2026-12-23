// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/menu/mod.rs.

package tauri

import (
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type Menu struct{ id string }
type MenuEvent struct{ ID string }

func (m *Menu) ID() string { return m.id }
func (m *Menu) initForWindow(raw rt.RawWindow, theme *tauriutils.Theme) error {
	return MissingSliceError{"menu/mod.rs"}
}
