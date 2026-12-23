// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/macos/ns_glass_effect_view_tagged.rs.

package windowvibrancy

// GlassEffectViewTagged holds the tag ivar and macOS 27+ interactive capability flag
// for the NSGlassEffectViewTagged subclass.
type GlassEffectViewTagged struct {
	Tag                      int64
	RespondsToSetInteractive bool
	Interactive              bool
}

// GetTag mirrors -[NSGlassEffectViewTagged tag].
func (v *GlassEffectViewTagged) GetTag() int64 {
	return v.Tag
}

// SupportsEffectIsInteractive mirrors NSGlassEffectViewTagged::supportsEffectIsInteractive.
func (v *GlassEffectViewTagged) SupportsEffectIsInteractive() bool {
	return v.RespondsToSetInteractive
}

// EffectIsInteractive mirrors NSGlassEffectViewTagged::effectIsInteractive.
func (v *GlassEffectViewTagged) EffectIsInteractive() bool {
	if !v.SupportsEffectIsInteractive() {
		return false
	}
	return v.Interactive
}

// SetEffectIsInteractive mirrors NSGlassEffectViewTagged::setEffectIsInteractive.
// Returns false (no-op) when the receiver does not respond to setEffectIsInteractive:
// (macOS 26 and earlier).
func (v *GlassEffectViewTagged) SetEffectIsInteractive(interactive bool) bool {
	if !v.SupportsEffectIsInteractive() {
		return false
	}
	v.Interactive = interactive
	return true
}
