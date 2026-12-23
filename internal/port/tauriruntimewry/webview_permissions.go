// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/webview_permissions.rs.

package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
)

// PermissionKind mirrors tauri_runtime::webview::PermissionKind.
type PermissionKind = tauriruntime.PermissionKind

const (
	PermissionKindMicrophone PermissionKind = iota
	PermissionKindCamera
	PermissionKindGeolocation
	PermissionKindNotifications
	PermissionKindClipboardRead
	PermissionKindDisplayCapture
	PermissionKindMidi
	PermissionKindSensors
	PermissionKindMediaKeySystemAccess
	PermissionKindLocalFonts
	PermissionKindWindowManagement
	PermissionKindPointerLock
	PermissionKindAutomaticDownloads
	PermissionKindFileSystemAccess
	PermissionKindAutoplay
	PermissionKindOther
)

// PermissionResponse mirrors tauri_runtime::webview::PermissionResponse.
type PermissionResponse = tauriruntime.PermissionResponse

const (
	PermissionResponseAllow PermissionResponse = iota
	PermissionResponseDeny
	PermissionResponseDefault
)

// FromWryPermissionKind mirrors webview_permissions::from_wry_permission_kind.
func FromWryPermissionKind(kind wry.PermissionKind) PermissionKind {
	switch kind {
	case wry.PermissionKindMicrophone:
		return PermissionKindMicrophone
	case wry.PermissionKindCamera:
		return PermissionKindCamera
	case wry.PermissionKindGeolocation:
		return PermissionKindGeolocation
	case wry.PermissionKindNotifications:
		return PermissionKindNotifications
	case wry.PermissionKindClipboardRead:
		return PermissionKindClipboardRead
	case wry.PermissionKindDisplayCapture:
		return PermissionKindDisplayCapture
	case wry.PermissionKindMidi:
		return PermissionKindMidi
	case wry.PermissionKindSensors:
		return PermissionKindSensors
	case wry.PermissionKindMediaKeySystemAccess:
		return PermissionKindMediaKeySystemAccess
	case wry.PermissionKindLocalFonts:
		return PermissionKindLocalFonts
	case wry.PermissionKindWindowManagement:
		return PermissionKindWindowManagement
	case wry.PermissionKindPointerLock:
		return PermissionKindPointerLock
	case wry.PermissionKindAutomaticDownloads:
		return PermissionKindAutomaticDownloads
	case wry.PermissionKindFileSystemAccess:
		return PermissionKindFileSystemAccess
	case wry.PermissionKindAutoplay:
		return PermissionKindAutoplay
	case wry.PermissionKindOther:
		return PermissionKindOther
	default:
		return PermissionKindOther
	}
}

// ToWryPermissionResponse mirrors webview_permissions::to_wry_permission_response.
func ToWryPermissionResponse(response PermissionResponse) wry.PermissionResponse {
	switch response {
	case PermissionResponseAllow:
		return wry.PermissionResponseAllow
	case PermissionResponseDeny:
		return wry.PermissionResponseDeny
	case PermissionResponseDefault:
		return wry.PermissionResponseDefault
	default:
		return wry.PermissionResponseDefault
	}
}
