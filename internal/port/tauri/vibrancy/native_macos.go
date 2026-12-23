// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build darwin && !ios

package vibrancy

import (
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
)

// SetWindowEffects is vibrancy::set_window_effects for the handle of a window of the runtime. It removes them if
// effects is nil. Main thread only. As upstream it does nothing with a handle of another system.
func SetWindowEffects(handle any, effects *tauriutils.WindowEffectsConfig) error {
	appKit, ok := handle.(wkwebview.AppKitWindowHandle)
	if !ok || appKit.NSView == 0 {
		return nil
	}
	raw := windowvibrancy.RawWindowHandle{Kind: windowvibrancy.HandleAppKit, NSView: uintptr(appKit.NSView)}
	var err error
	objc.AutoreleasePool(func() {
		err = SetWindowEffectsMacOS(windowvibrancy.NativeVibrancy(), windowvibrancy.NativeLiquidGlass(), raw, fromConfig(effects))
	})
	return err
}
