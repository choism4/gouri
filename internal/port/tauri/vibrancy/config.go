// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream, where these types and those of tauri_utils::config are the same.

package vibrancy

import (
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/windowvibrancy"
)

// fromConfig returns nil for nil.
func fromConfig(config *tauriutils.WindowEffectsConfig) *WindowEffectsConfig {
	if config == nil {
		return nil
	}
	out := &WindowEffectsConfig{Radius: config.Radius, Interactive: &config.Interactive}
	for _, effect := range config.Effects {
		out.Effects = append(out.Effects, Effect(effect))
	}
	if config.State != nil {
		state := EffectState(*config.State)
		out.State = &state
	}
	if config.Color != nil {
		color := windowvibrancy.Color(*config.Color)
		out.Color = &color
	}
	return out
}
