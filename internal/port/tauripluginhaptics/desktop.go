// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/desktop.rs.

package tauripluginhaptics

import "github.com/choism4/gouri/internal/port/tauri"

// Haptics mirrors the application service. On desktop all four methods
// succeed without opening a device or producing vibration.
type Haptics struct{ app *tauri.AppHandle }

func (*Haptics) Vibrate(duration uint32) error                            { return nil }
func (*Haptics) ImpactFeedback(style ImpactFeedbackStyle) error           { return nil }
func (*Haptics) NotificationFeedback(kind NotificationFeedbackType) error { return nil }
func (*Haptics) SelectionFeedback() error                                 { return nil }
