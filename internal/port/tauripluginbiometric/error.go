// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/error.rs.

package tauripluginbiometric

import "github.com/choism4/gouri/internal/port/plugincommand"

const notAvailable = "biometryNotAvailable"

// Unavailable and AuthenticationFailed serialize to the same object.
// A missing code is omitted from an error but null in a status response.
type failure struct {
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

func (e *failure) reject(c *plugincommand.Call) error {
	// Rejections go through serde_json::Value. Unless preserve_order is
	// enabled, the frontend observes the keys in lexical order.
	if c.Webview != nil && c.Webview.JSONFeatures().PreserveOrder {
		return plugincommand.Reject(e)
	}
	return plugincommand.Reject(struct {
		Code    string `json:"code,omitempty"`
		Message string `json:"message"`
	}{e.Code, e.Message})
}

func (e *failure) unavailable(biometry uint8) Status {
	code := e.Code
	if code == "" {
		code = notAvailable
	}
	return Status{BiometryType: biometry, Error: &e.Message, ErrorCode: &code}
}
