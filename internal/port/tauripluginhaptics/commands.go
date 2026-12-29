// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-haptics 2.4.2, src/commands.rs and src/desktop.rs.

package tauripluginhaptics

import (
	"github.com/choism4/gouri/internal/port/plugincommand"
)

func vibrate(c *plugincommand.Call) (any, error) {
	// All four desktop methods return Ok(()) after the command
	// arguments have been deserialized. No device is opened.
	var duration uint32
	return nil, c.Args("duration", &duration)
}

func impactFeedback(c *plugincommand.Call) (any, error) {
	var style ImpactFeedbackStyle
	return nil, c.Args("style", &style)
}

func notificationFeedback(c *plugincommand.Call) (any, error) {
	var kind NotificationFeedbackType
	return nil, c.Args("type", &kind)
}

func selectionFeedback(c *plugincommand.Call) (any, error) {
	return nil, nil
}
