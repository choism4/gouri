// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !windows && (!darwin || ios)

package vibrancy

import "github.com/choism4/gouri/internal/port/tauriutils"

// SetWindowEffects does nothing, as upstream: only macOS and Windows have effects.
func SetWindowEffects(any, *tauriutils.WindowEffectsConfig) error { return nil }
