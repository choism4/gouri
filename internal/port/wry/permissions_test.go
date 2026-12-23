// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests written for the Go translation of src/permissions.rs; upstream has none.

package wry

import "testing"

func TestPermissionKindOrderAndString(t *testing.T) {
	want := []struct {
		kind PermissionKind
		text string
	}{
		{PermissionKindMicrophone, "microphone"},
		{PermissionKindCamera, "camera"},
		{PermissionKindGeolocation, "geolocation"},
		{PermissionKindNotifications, "notifications"},
		{PermissionKindClipboardRead, "clipboard-read"},
		{PermissionKindDisplayCapture, "display-capture"},
		{PermissionKindMidi, "midi"},
		{PermissionKindSensors, "sensors"},
		{PermissionKindMediaKeySystemAccess, "media-key-system-access"},
		{PermissionKindLocalFonts, "local-fonts"},
		{PermissionKindWindowManagement, "window-management"},
		{PermissionKindPointerLock, "pointer-lock"},
		{PermissionKindAutomaticDownloads, "automatic-downloads"},
		{PermissionKindFileSystemAccess, "file-system-access"},
		{PermissionKindAutoplay, "autoplay"},
		{PermissionKindOther, "other"},
	}

	for i, tc := range want {
		if int(tc.kind) != i {
			t.Fatalf("PermissionKind %q has value %d, want %d", tc.text, tc.kind, i)
		}
		if got := tc.kind.String(); got != tc.text {
			t.Fatalf("PermissionKind(%d).String() = %q, want %q", tc.kind, got, tc.text)
		}
	}

	if got := PermissionKind(99).String(); got != "PermissionKind(99)" {
		t.Fatalf("unknown PermissionKind String() = %q", got)
	}
}

func TestPermissionResponseOrderDefaultAndString(t *testing.T) {
	if PermissionResponseAllow != 0 || PermissionResponseDeny != 1 || PermissionResponseDefault != 2 {
		t.Fatalf("unexpected PermissionResponse values: allow=%d deny=%d default=%d",
			PermissionResponseAllow, PermissionResponseDeny, PermissionResponseDefault)
	}
	if got := DefaultPermissionResponse(); got != PermissionResponseDefault {
		t.Fatalf("DefaultPermissionResponse() = %v, want PermissionResponseDefault", got)
	}

	cases := []struct {
		resp PermissionResponse
		want string
	}{
		{PermissionResponseAllow, "allow"},
		{PermissionResponseDeny, "deny"},
		{PermissionResponseDefault, "default"},
		{PermissionResponse(99), "PermissionResponse(99)"},
	}
	for _, tc := range cases {
		if got := tc.resp.String(); got != tc.want {
			t.Fatalf("PermissionResponse(%d).String() = %q, want %q", tc.resp, got, tc.want)
		}
	}
}
