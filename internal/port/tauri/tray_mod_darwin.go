// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/tray/mod.rs, for macOS.

//go:build darwin && !ios

package tauri

import (
	"github.com/choism4/gouri/internal/port/muda"
	"github.com/choism4/gouri/internal/port/trayicon/platform_impl/macos"
)

type macosTray struct{ *macos.Backend }

func newTraySystem(*AppHandle) (traySystem, error) {
	b, err := macos.New()
	if err != nil {
		return nil, err
	}
	return macosTray{b}, nil
}

func (macosTray) targetOS() muda.TargetOS { return muda.TargetOSMacOS }
