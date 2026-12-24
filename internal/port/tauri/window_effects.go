// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/vibrancy/mod.rs: the window that set_window_effects gets.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/vibrancy"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// applyWindowEffects is the native half.
var applyWindowEffects = vibrancy.SetWindowEffects

func init() { windowEffectsHook = setWindowEffects }

// setWindowEffects runs on the main thread. Upstream asks the window for its handle in each call of
// window-vibrancy and ignores that a closed one has none; this returns the error, which the callers ignore.
func setWindowEffects(w *Window, effects *tauriutils.WindowEffectsConfig) error {
	handle, err := w.WindowHandle()
	if err != nil {
		return err
	}
	return applyWindowEffects(handle, effects)
}
