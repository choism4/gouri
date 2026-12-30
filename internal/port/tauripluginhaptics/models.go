// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/models.rs.

package tauripluginhaptics

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Rust's default impact is medium. The variant list used for diagnostics
// follows the declaration order, starting with light.
type ImpactFeedbackStyle uint8

const (
	ImpactMedium ImpactFeedbackStyle = iota
	ImpactLight
	ImpactHeavy
	ImpactSoft
	ImpactRigid
)

var impactNames = []string{"light", "medium", "heavy", "soft", "rigid"}
var impactValues = []ImpactFeedbackStyle{ImpactLight, ImpactMedium, ImpactHeavy, ImpactSoft, ImpactRigid}

func (dst *ImpactFeedbackStyle) UnmarshalTauriValue(v ipc.JSONValue) error {
	value, err := ipc.UnitVariant(v.Value, impactNames)
	if err == nil {
		*dst = impactValues[slices.Index(impactNames, value)]
	}
	return err
}

func (s ImpactFeedbackStyle) MarshalJSON() ([]byte, error) {
	i := slices.Index(impactValues, s)
	if i < 0 {
		return nil, fmt.Errorf("invalid impact feedback style %d", s)
	}
	return json.Marshal(impactNames[i])
}
func (dst *ImpactFeedbackStyle) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return dst.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}

type NotificationFeedbackType uint8

const (
	FeedbackSuccess NotificationFeedbackType = iota
	FeedbackWarning
	FeedbackError
)

var notificationNames = []string{"success", "warning", "error"}

func (dst *NotificationFeedbackType) UnmarshalTauriValue(v ipc.JSONValue) error {
	value, err := ipc.UnitVariant(v.Value, notificationNames)
	if err == nil {
		*dst = NotificationFeedbackType(slices.Index(notificationNames, value))
	}
	return err
}

func (n NotificationFeedbackType) MarshalJSON() ([]byte, error) {
	if int(n) >= len(notificationNames) {
		return nil, fmt.Errorf("invalid notification feedback type %d", n)
	}
	return json.Marshal(notificationNames[n])
}
func (dst *NotificationFeedbackType) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return dst.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}
