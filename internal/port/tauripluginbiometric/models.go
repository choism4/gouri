// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-biometric 2.5.0, src/models.rs.

package tauripluginbiometric

import (
	"fmt"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

type AuthOptions struct {
	AllowDeviceCredential bool    `json:"allowDeviceCredential"`
	CancelTitle           *string `json:"cancelTitle"`
	DataToEncrypt         *string `json:"dataToEncrypt"`
	DataToDecrypt         *string `json:"dataToDecrypt"`
	FallbackTitle         *string `json:"fallbackTitle"`
	Title                 *string `json:"title"`
	Subtitle              *string `json:"subtitle"`
	ConfirmationRequired  *bool   `json:"confirmationRequired"`
}

type BiometryType uint8

const (
	BiometryNone BiometryType = iota
	BiometryTouchID
	BiometryFaceID
)

// BiometryType uses serde_repr, including its distinction between a
// number outside u8 and a valid u8 without a corresponding variant.
func (dst *BiometryType) UnmarshalTauriValue(v ipc.JSONValue) error {
	var n uint8
	if err := ipc.DecodeValue(v.Value, &n); err != nil {
		return err
	}
	if n > uint8(BiometryFaceID) {
		return fmt.Errorf("invalid value: %d, expected one of: 0, 1, 2", n)
	}
	*dst = BiometryType(n)
	return nil
}
func (dst *BiometryType) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return dst.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}

type Status struct {
	IsAvailable  bool         `json:"isAvailable"`
	BiometryType BiometryType `json:"biometryType"`
	Error        *string      `json:"error"`
	ErrorCode    *string      `json:"errorCode"`
}

type CipherResult struct {
	Data string `json:"data"`
}
