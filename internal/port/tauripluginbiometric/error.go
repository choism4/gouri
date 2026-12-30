// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/error.rs.

package tauripluginbiometric

import (
	"encoding/json"

	"github.com/choism4/gouri/internal/port/plugincommand"
)

const notAvailable = "biometryNotAvailable"

// Unavailable and AuthenticationFailed serialize to the same object.
// A missing code is omitted from an error but null in a status response.
type failure struct {
	Message           string `json:"message"`
	Code              string `json:"code,omitempty"`
	unavailableDevice bool
}

// AuthenticationError keeps Display separate from the serialized rejection.
type AuthenticationError struct {
	failure
	preserveOrder bool
}

func (e *AuthenticationError) Error() string {
	if e.unavailableDevice {
		return "Biometric unavailable: " + e.Message
	}
	return "Biometric authentication failed: " + e.Message
}

func (e *AuthenticationError) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.payload(e.preserveOrder))
}

func (e *failure) reject(c *plugincommand.Call) error {
	return plugincommand.Reject(e.payload(c.Webview != nil && c.Webview.JSONFeatures().PreserveOrder))
}

func (e *failure) payload(ordered bool) any {
	// Rejections go through serde_json::Value. Unless preserve_order is
	// enabled, the frontend observes the keys in lexical order.
	if ordered {
		return e
	}
	return struct {
		Code    string `json:"code,omitempty"`
		Message string `json:"message"`
	}{e.Code, e.Message}
}

func (e *failure) unavailable(biometry uint8) Status {
	code := e.Code
	if code == "" {
		code = notAvailable
	}
	return Status{BiometryType: BiometryType(biometry), Error: &e.Message, ErrorCode: &code}
}
