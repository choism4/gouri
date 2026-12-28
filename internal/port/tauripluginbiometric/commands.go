// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/commands.rs.

package tauripluginbiometric

import "github.com/choism4/gouri/internal/port/plugincommand"

type biometric interface {
	status() Status
	authenticate(reason string, options AuthOptions) *failure
}

type desktop struct{}

// The plugin command handler already runs this beside the event loop.
func authenticate(c *plugincommand.Call, b biometric) (any, error) {
	var reason string
	var allow *bool
	var opts AuthOptions
	if err := c.Args("reason", &reason, "allowDeviceCredential", &allow,
		"cancelTitle", &opts.CancelTitle, "fallbackTitle", &opts.FallbackTitle,
		"title", &opts.Title, "subtitle", &opts.Subtitle,
		"confirmationRequired", &opts.ConfirmationRequired); err != nil {
		return nil, err
	}
	opts.AllowDeviceCredential = allow != nil && *allow
	if err := b.authenticate(reason, opts); err != nil {
		return nil, err.reject(c)
	}
	return nil, nil
}
