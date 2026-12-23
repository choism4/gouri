// Copyright 2019-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from window-vibrancy 0.8.1, src/macos/ns_visual_effect_view_tagged.rs.

package windowvibrancy

// VisualEffectViewTagged holds the tag ivar of the NSVisualEffectViewTagged subclass.
type VisualEffectViewTagged struct {
	Tag int64
}

// GetTag mirrors -[NSVisualEffectViewTagged tag].
func (v *VisualEffectViewTagged) GetTag() int64 {
	return v.Tag
}
