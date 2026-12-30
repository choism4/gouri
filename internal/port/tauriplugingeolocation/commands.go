// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-geolocation 2.5.0, src/commands.rs and src/desktop.rs.

package tauriplugingeolocation

import (
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func forCommand(c *plugincommand.Call) *Geolocation {
	if c.App == nil { // plugincommand's test page has no application.
		return &Geolocation{}
	}
	return *tauri.ManagedState[*Geolocation](c.App).Inner()
}

func getCurrentPosition(c *plugincommand.Call) (any, error) {
	var options *PositionOptions
	if err := c.Args("options", &options); err != nil {
		return nil, err
	}
	return forCommand(c).GetCurrentPosition(options)
}

func watchPosition(c *plugincommand.Call) (any, error) {
	var options PositionOptions
	var channel ipc.Channel
	if err := c.Args("options", &options, "channel", &channel); err != nil {
		return nil, err
	}
	return nil, forCommand(c).watchPositionInner(options, channel)
}

func clearWatch(c *plugincommand.Call) (any, error) {
	var id uint32
	if err := c.Args("channelId", &id); err != nil {
		return nil, err
	}
	return nil, forCommand(c).ClearWatch(id)
}

func checkPermissions(c *plugincommand.Call) (any, error) {
	return forCommand(c).CheckPermissions()
}

func requestPermissions(c *plugincommand.Call) (any, error) {
	var permissions *[]PermissionType
	if err := c.Args("permissions", &permissions); err != nil {
		return nil, err
	}
	if permissions == nil {
		return forCommand(c).RequestPermissions(nil)
	}
	return forCommand(c).RequestPermissions(*permissions)
}
