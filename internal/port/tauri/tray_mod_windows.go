// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/mod.rs, for Windows.

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon/platform_impl/windows"
)

type windowsTray struct{ *windows.Backend }

func newTraySystem(*AppHandle) (traySystem, error) {
	return windowsTray{windows.NewBackend(windows.System)}, nil
}

func (windowsTray) targetOS() muda.TargetOS { return muda.TargetOSWindows }
