// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package tauriutils

import "testing"

func TestBundleTypeFromMarker(t *testing.T) {
	cases := []struct {
		marker string
		goos   string
		want   BundleType
		wantOK bool
	}{
		{"__TAURI_BUNDLE_TYPE_VAR_DEB", "linux", BundleTypeDeb, true},
		{"__TAURI_BUNDLE_TYPE_VAR_RPM", "linux", BundleTypeRpm, true},
		{"__TAURI_BUNDLE_TYPE_VAR_APP", "linux", BundleTypeAppImage, true},
		{"__TAURI_BUNDLE_TYPE_VAR_MSI", "windows", BundleTypeMsi, true},
		{"__TAURI_BUNDLE_TYPE_VAR_NSS", "windows", BundleTypeNsis, true},
		{"__TAURI_BUNDLE_TYPE_VAR_DEB", "darwin", BundleTypeDeb, true},
		{"__TAURI_BUNDLE_TYPE_VAR_UNK", "darwin", BundleTypeApp, true},
		{"", "darwin", BundleTypeApp, true},
		{"__TAURI_BUNDLE_TYPE_VAR_UNK", "linux", "", false},
		{"", "windows", "", false},
		{"unknown", "linux", "", false},
	}
	for _, tc := range cases {
		got, ok := BundleTypeFromMarker(tc.marker, tc.goos)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("BundleTypeFromMarker(%q, %q) = (%q, %v), want (%q, %v)", tc.marker, tc.goos, got, ok, tc.want, tc.wantOK)
		}
	}
}
