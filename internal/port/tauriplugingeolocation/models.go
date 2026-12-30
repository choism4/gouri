// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/models.rs.

package tauriplugingeolocation

import (
	"encoding/json"
	"errors"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// PermissionStatus defaults to prompt for both permissions.
type PermissionStatus struct {
	Location       tauri.PermissionState `json:"location"`
	CoarseLocation tauri.PermissionState `json:"coarseLocation"`
}

// PositionOptions accepts a map or a sequence in declaration order.
type PositionOptions struct {
	EnableHighAccuracy bool   `json:"enableHighAccuracy"`
	Timeout            uint32 `json:"timeout"`
	MaximumAge         uint32 `json:"maximumAge"`
}

type PermissionType string

func (dst *PermissionType) UnmarshalTauriValue(v ipc.JSONValue) error {
	value, err := ipc.UnitVariant(v.Value, []string{"location", "coarseLocation"})
	if err == nil {
		*dst = PermissionType(value)
	}
	return err
}

type Coordinates struct {
	Latitude         float64  `json:"latitude"`
	Longitude        float64  `json:"longitude"`
	Accuracy         float64  `json:"accuracy"`
	AltitudeAccuracy *float64 `json:"altitudeAccuracy"`
	Altitude         *float64 `json:"altitude"`
	Speed            *float64 `json:"speed"`
	Heading          *float64 `json:"heading"`
}

type Position struct {
	Timestamp uint64      `json:"timestamp"`
	Coords    Coordinates `json:"coords"`
}

// WatchEvent is an untagged position or an error string. A non-nil Error
// carries the error variant, even for an empty message.
type WatchEvent struct {
	Position Position
	Error    *string
}

func (e WatchEvent) MarshalJSON() ([]byte, error) {
	if e.Error != nil {
		return json.Marshal(*e.Error)
	}
	s, err := serdejson.Marshal(e.Position)
	return []byte(s), err
}

func (e *WatchEvent) UnmarshalTauriValue(v ipc.JSONValue) error {
	if text, ok := v.Value.(string); ok {
		*e = WatchEvent{Error: &text}
		return nil
	}
	var pos Position
	if err := ipc.DecodeValue(v.Value, &pos); err != nil {
		return errors.New("data did not match any variant of untagged enum WatchEvent")
	}
	*e = WatchEvent{Position: pos}
	return nil
}

func (e *WatchEvent) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return e.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}
