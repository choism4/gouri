// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/permissions.rs.

package wry

import "fmt"

// PermissionKind represents permission types that can be requested by the webview.
//
// See WebViewBuilder.WithPermissionHandler.
// Upstream marks PermissionKind as #[non_exhaustive].
type PermissionKind int

// Permission kinds in upstream declaration order.
const (
	// PermissionKindMicrophone is microphone access permission.
	PermissionKindMicrophone PermissionKind = iota
	// PermissionKindCamera is camera access permission.
	PermissionKindCamera
	// PermissionKindGeolocation is geolocation access permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_GEOLOCATION.
	// - Linux: Supported via GeolocationPermissionRequest.
	// - Android: Supported via WebChromeClient.onGeolocationPermissionsShowPrompt.
	// - macOS / iOS: Not yet supported by platform backends.
	PermissionKindGeolocation
	// PermissionKindNotifications is notifications permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_NOTIFICATIONS.
	// - Linux: Supported via NotificationPermissionRequest.
	// - macOS / Android / iOS: Not yet supported by platform backends.
	PermissionKindNotifications
	// PermissionKindClipboardRead is clipboard read permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_CLIPBOARD_READ.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindClipboardRead
	// PermissionKindDisplayCapture is display capture permission (for getDisplayMedia).
	PermissionKindDisplayCapture
	// PermissionKindMidi is Midi access permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_MIDI_SYSTEM_EXCLUSIVE_MESSAGES.
	// - Android: Supported via android.webkit.resource.MIDI_SYSEX.
	// - macOS / Linux / iOS: Not yet supported by platform backends.
	PermissionKindMidi
	// PermissionKindSensors is sensors (accelerometer, gyroscope, etc.) access permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_OTHER_SENSORS.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindSensors
	// PermissionKindMediaKeySystemAccess is media key system access permission.
	//
	// Platform-specific:
	// - Android: Supported via android.webkit.resource.PROTECTED_MEDIA_ID.
	// - Windows / macOS / Linux / iOS: Not yet supported by platform backends.
	PermissionKindMediaKeySystemAccess
	// PermissionKindLocalFonts is local fonts access permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_LOCAL_FONTS.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindLocalFonts
	// PermissionKindWindowManagement is window management permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_WINDOW_MANAGEMENT.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindWindowManagement
	// PermissionKindPointerLock is pointer lock permission.
	//
	// Platform-specific:
	// - Linux: Supported via PointerLockPermissionRequest.
	// - Windows / macOS / Android / iOS: Not yet supported by platform backends.
	PermissionKindPointerLock
	// PermissionKindAutomaticDownloads is automatic downloads permission
	// (multiple downloads without user interaction).
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_MULTIPLE_AUTOMATIC_DOWNLOADS.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindAutomaticDownloads
	// PermissionKindFileSystemAccess is file system access permission
	// (read/write via File System Access API).
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_FILE_READ_WRITE.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindFileSystemAccess
	// PermissionKindAutoplay is media autoplay permission.
	//
	// Platform-specific:
	// - Windows: Supported via COREWEBVIEW2_PERMISSION_KIND_AUTOPLAY.
	// - macOS / Linux / Android / iOS: Not yet supported by platform backends.
	PermissionKindAutoplay
	// PermissionKindOther is any other unrecognized permission type.
	PermissionKindOther
)

// String implements fmt::Display for PermissionKind.
func (k PermissionKind) String() string {
	switch k {
	case PermissionKindMicrophone:
		return "microphone"
	case PermissionKindCamera:
		return "camera"
	case PermissionKindGeolocation:
		return "geolocation"
	case PermissionKindNotifications:
		return "notifications"
	case PermissionKindClipboardRead:
		return "clipboard-read"
	case PermissionKindDisplayCapture:
		return "display-capture"
	case PermissionKindMidi:
		return "midi"
	case PermissionKindSensors:
		return "sensors"
	case PermissionKindMediaKeySystemAccess:
		return "media-key-system-access"
	case PermissionKindLocalFonts:
		return "local-fonts"
	case PermissionKindWindowManagement:
		return "window-management"
	case PermissionKindPointerLock:
		return "pointer-lock"
	case PermissionKindAutomaticDownloads:
		return "automatic-downloads"
	case PermissionKindFileSystemAccess:
		return "file-system-access"
	case PermissionKindAutoplay:
		return "autoplay"
	case PermissionKindOther:
		return "other"
	default:
		return fmt.Sprintf("PermissionKind(%d)", int(k))
	}
}

// PermissionResponse is the response for permission requests.
//
// See WebViewBuilder.WithPermissionHandler.
// Constants are kept in upstream declaration order (Allow, Deny, Default).
// Upstream marks Default as #[default], so use DefaultPermissionResponse()
// rather than the Go zero value (which is PermissionResponseAllow).
type PermissionResponse int

// Permission responses in upstream declaration order.
const (
	// PermissionResponseAllow grants the permission.
	//
	// Platform-specific:
	// - Android: Not supported for runtime permissions; the normal Android
	//   permission flow is used instead.
	PermissionResponseAllow PermissionResponse = iota
	// PermissionResponseDeny denies the permission.
	PermissionResponseDeny
	// PermissionResponseDefault uses the platform or browser default behavior.
	//
	// Platform-specific:
	// - Windows / macOS / Android: The default behavior is to continue the
	//   platform or browser permission flow.
	// - Linux: The default behavior is PermissionResponseDeny.
	PermissionResponseDefault
)

// DefaultPermissionResponse returns PermissionResponse::default().
func DefaultPermissionResponse() PermissionResponse {
	return PermissionResponseDefault
}

// String implements fmt::Display for PermissionResponse.
func (r PermissionResponse) String() string {
	switch r {
	case PermissionResponseAllow:
		return "allow"
	case PermissionResponseDeny:
		return "deny"
	case PermissionResponseDefault:
		return "default"
	default:
		return fmt.Sprintf("PermissionResponse(%d)", int(r))
	}
}
