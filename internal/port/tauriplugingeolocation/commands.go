// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/commands.rs and src/desktop.rs.

package tauriplugingeolocation

import (
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func getCurrentPosition(c *plugincommand.Call) (any, error) {
	// The desktop plugin returns Position::default() without sampling a device.
	var options *PositionOptions
	return Position{}, c.Args("options", &options)
}

func watchPosition(c *plugincommand.Call) (any, error) {
	var options PositionOptions
	var channel ipc.Channel
	if err := c.Args("options", &options, "channel", &channel); err != nil {
		return nil, err
	}
	// watch_position_inner drops the channel immediately on desktop.
	// Its end message lets the guest unregister its callback.
	channel.Close()
	return nil, nil
}

func clearWatch(c *plugincommand.Call) (any, error) {
	var id uint32
	return nil, c.Args("channelId", &id)
}

func checkPermissions(c *plugincommand.Call) (any, error) {
	return PermissionStatus{}, nil
}

func requestPermissions(c *plugincommand.Call) (any, error) {
	var permissions *[]PermissionType
	return PermissionStatus{}, c.Args("permissions", &permissions)
}
