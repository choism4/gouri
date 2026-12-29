// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/models.rs.

package tauripluginbiometric

// AuthOptions contains the fields of the desktop command. Only the first
// three options affect LAContext. Rust still validates every supplied option.
type AuthOptions struct {
	AllowDeviceCredential                       bool
	CancelTitle, FallbackTitle, Title, Subtitle *string
	ConfirmationRequired                        *bool
}

type Status struct {
	IsAvailable  bool    `json:"isAvailable"`
	BiometryType uint8   `json:"biometryType"`
	Error        *string `json:"error"`
	ErrorCode    *string `json:"errorCode"`
}
