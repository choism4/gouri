// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/models.rs.

package tauriplugingeolocation

import (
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
