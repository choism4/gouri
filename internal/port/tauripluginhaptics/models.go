// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/models.rs.

package tauripluginhaptics

import "github.com/choism4/gouri/internal/port/tauri/ipc"

type ImpactFeedbackStyle string

func (dst *ImpactFeedbackStyle) UnmarshalTauriValue(v ipc.JSONValue) error {
	value, err := ipc.UnitVariant(v.Value, []string{"light", "medium", "heavy", "soft", "rigid"})
	if err == nil {
		*dst = ImpactFeedbackStyle(value)
	}
	return err
}

type NotificationFeedbackType string

func (dst *NotificationFeedbackType) UnmarshalTauriValue(v ipc.JSONValue) error {
	value, err := ipc.UnitVariant(v.Value, []string{"success", "warning", "error"})
	if err == nil {
		*dst = NotificationFeedbackType(value)
	}
	return err
}
