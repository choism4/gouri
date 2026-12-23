// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime 2.12.4, src/webview_permissions.rs.

package tauriruntime

import "strconv"

// PermissionKind is a permission type that can be requested by the webview. Upstream may add more.
type PermissionKind int

// The permissions, with the systems whose backends can report them.
const (
	// PermissionKindMicrophone is microphone access.
	PermissionKindMicrophone PermissionKind = iota
	// PermissionKindCamera is camera access.
	PermissionKindCamera
	// PermissionKindGeolocation is geolocation access (Windows, Linux, Android).
	PermissionKindGeolocation
	// PermissionKindNotifications is for notifications (Windows, Linux).
	PermissionKindNotifications
	// PermissionKindClipboardRead is reading the clipboard (Windows).
	PermissionKindClipboardRead
	// PermissionKindDisplayCapture is display capture (for getDisplayMedia).
	PermissionKindDisplayCapture
	// PermissionKindMidi is midi access (Windows, Android).
	PermissionKindMidi
	// PermissionKindSensors is access to sensors: accelerometer, gyroscope, etc. (Windows).
	PermissionKindSensors
	// PermissionKindMediaKeySystemAccess is media key system access (Android).
	PermissionKindMediaKeySystemAccess
	// PermissionKindLocalFonts is access to local fonts (Windows).
	PermissionKindLocalFonts
	// PermissionKindWindowManagement is window management (Windows).
	PermissionKindWindowManagement
	// PermissionKindPointerLock is pointer lock (Linux).
	PermissionKindPointerLock
	// PermissionKindAutomaticDownloads is multiple downloads without user interaction (Windows).
	PermissionKindAutomaticDownloads
	// PermissionKindFileSystemAccess is read/write via the File System Access API (Windows).
	PermissionKindFileSystemAccess
	// PermissionKindAutoplay is media autoplay (Windows).
	PermissionKindAutoplay
	// PermissionKindOther is an unrecognized permission type.
	PermissionKindOther
)

var permissionKindNames = [...]string{
	"microphone", "camera", "geolocation", "notifications", "clipboard-read", "display-capture",
	"midi", "sensors", "media-key-system-access", "local-fonts", "window-management", "pointer-lock",
	"automatic-downloads", "file-system-access", "autoplay", "other",
}

// String is the Display implementation.
func (k PermissionKind) String() string {
	if k < 0 || int(k) >= len(permissionKindNames) {
		return "PermissionKind(" + strconv.Itoa(int(k)) + ")"
	}
	return permissionKindNames[k]
}

// PermissionResponse is the response to a permission request.
//
// The zero value is Allow, as the order is that of upstream. The default is
// DefaultPermissionResponse, and a handler that does not know what to say returns that.
type PermissionResponse int

const (
	// PermissionResponseAllow grants the permission. Android: not supported for runtime permissions;
	// the normal Android permission flow is used instead.
	PermissionResponseAllow PermissionResponse = iota
	// PermissionResponseDeny denies the permission.
	PermissionResponseDeny
	// PermissionResponseDefault uses the platform or browser default behavior: the permission flow
	// of the platform goes on, except on Linux, where it is Deny.
	PermissionResponseDefault
)

// DefaultPermissionResponse is PermissionResponse::Default.
func DefaultPermissionResponse() PermissionResponse { return PermissionResponseDefault }

// String is the Display implementation.
func (r PermissionResponse) String() string {
	switch r {
	case PermissionResponseAllow:
		return "allow"
	case PermissionResponseDeny:
		return "deny"
	case PermissionResponseDefault:
		return "default"
	}
	return "PermissionResponse(" + strconv.Itoa(int(r)) + ")"
}
