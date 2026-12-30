// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/desktop.rs.

package tauriplugingeolocation

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Geolocation is shared by managers of one application.
type Geolocation struct{ app *tauri.AppHandle }

// GetCurrentPosition returns the zero position on desktop without reading a device.
func (*Geolocation) GetCurrentPosition(_ *PositionOptions) (Position, error) {
	return Position{}, nil
}

// WatchPosition reserves a normal Tauri channel ID. The desktop plugin
// drops its channel immediately and never calls the callback.
func (g *Geolocation) WatchPosition(options PositionOptions, callback func(WatchEvent)) (uint32, error) {
	channel := ipc.NewChannel(func(body ipc.InvokeResponseBody) error {
		if callback != nil {
			callback(watchEvent(body))
		}
		return nil
	})
	id := channel.ID()
	return id, g.watchPositionInner(options, channel)
}

func watchEvent(body ipc.InvokeResponseBody) WatchEvent {
	var event WatchEvent
	if body.Kind != ipc.InvokeResponseBodyJSON {
		msg := "Unexpected watch event payload."
		return WatchEvent{Error: &msg}
	}
	if err := event.UnmarshalJSON([]byte(body.JSON)); err != nil {
		msg := fmt.Sprintf("Couldn't deserialize watch event payload: `%s`", err)
		return WatchEvent{Error: &msg}
	}
	return event
}

func (*Geolocation) watchPositionInner(_ PositionOptions, channel ipc.Channel) error {
	// On a guest channel this also unregisters the JavaScript callback.
	channel.Close()
	return nil
}

// ClearWatch succeeds for any ID, including an already cleared one.
func (*Geolocation) ClearWatch(_ uint32) error { return nil }

// CheckPermissions returns prompt for both location permissions.
func (*Geolocation) CheckPermissions() (PermissionStatus, error) { return PermissionStatus{}, nil }

// RequestPermissions returns the default status without opening a prompt.
func (*Geolocation) RequestPermissions(_ []PermissionType) (PermissionStatus, error) {
	return PermissionStatus{}, nil
}
