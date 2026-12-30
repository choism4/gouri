// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/commands.rs and src/desktop.rs.

package tauripluginhaptics

import (
	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
)

func forCommand(c *plugincommand.Call) *Haptics {
	if c.App == nil {
		return &Haptics{}
	}
	return *tauri.ManagedState[*Haptics](c.App).Inner()
}

func vibrate(c *plugincommand.Call) (any, error) {
	// All four desktop methods return Ok(()) after the command
	// arguments have been deserialized. No device is opened.
	var duration uint32
	if err := c.Args("duration", &duration); err != nil {
		return nil, err
	}
	return nil, forCommand(c).Vibrate(duration)
}

func impactFeedback(c *plugincommand.Call) (any, error) {
	var style ImpactFeedbackStyle
	if err := c.Args("style", &style); err != nil {
		return nil, err
	}
	return nil, forCommand(c).ImpactFeedback(style)
}

func notificationFeedback(c *plugincommand.Call) (any, error) {
	var kind NotificationFeedbackType
	if err := c.Args("type", &kind); err != nil {
		return nil, err
	}
	return nil, forCommand(c).NotificationFeedback(kind)
}

func selectionFeedback(c *plugincommand.Call) (any, error) {
	return nil, forCommand(c).SelectionFeedback()
}
