// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app/plugin.rs (data types and argument checks
// only; the App / AppHandle types are not translated yet).

package app

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ResourceID mirrors crate::ResourceId (u32).
type ResourceID uint32

// UUID16 mirrors [u8; 16] used by fetch_data_store_identifiers and remove_data_store.
type UUID16 [16]byte

// Theme mirrors tauri_utils::Theme.
type Theme string

const (
	ThemeLight Theme = "light"
	ThemeDark  Theme = "dark"
)

// ParseTheme validates an optional Theme command argument matching
// tauri-utils/src/lib.rs:244-255: nil stays nil; lowercased "dark" maps to
// ThemeDark; every other string maps to ThemeLight.
func ParseTheme(raw *string) (*Theme, error) {
	if raw == nil {
		return nil, nil
	}
	var t Theme
	if strings.ToLower(*raw) == "dark" {
		t = ThemeDark
	} else {
		t = ThemeLight
	}
	return &t, nil
}

// ParseUUID16 validates a 16-byte data store identifier argument.
func ParseUUID16(bytes []byte) (UUID16, error) {
	if len(bytes) != 16 {
		return UUID16{}, fmt.Errorf("invalid length %d, expected 16 bytes", len(bytes))
	}
	var out UUID16
	copy(out[:], bytes)
	return out, nil
}

// String formats UUID16 as lowercase hex (matches standard debugging).
func (u UUID16) String() string {
	return hex.EncodeToString(u[:])
}

// BundleType mirrors tauri_utils::config::BundleType.
type BundleType string

const (
	BundleTypeNsis     BundleType = "nsis"
	BundleTypeMsi      BundleType = "msi"
	BundleTypeDeb      BundleType = "deb"
	BundleTypeRpm      BundleType = "rpm"
	BundleTypeAppImage BundleType = "appimage"
	BundleTypeApp      BundleType = "app"
	BundleTypeDmg      BundleType = "dmg"
)

// PackageInfo mirrors the fields of tauri::PackageInfo used by src/app/plugin.rs.
type PackageInfo struct {
	Name    string
	Version string
}

// AppPluginConfig mirrors the fields of tauri::Config used by src/app/plugin.rs.
type AppPluginConfig struct {
	Identifier string
}

// ErrMissingHost is returned when a plugin helper is invoked with a nil host.
var ErrMissingHost = errors.New("app plugin host is nil")

// FocusedWindow is the minimal subset used by set_dock_visibility on macOS to
// restore focus after updating dock visibility.
type FocusedWindow interface {
	IsFocused() bool
	SetFocus() error
}

// AppPluginHost is the minimal interface replacing AppHandle / Webview in
// src/app/plugin.rs until the App type is translated.
type AppPluginHost interface {
	OS() string // "darwin", "windows", "linux", "ios", "android"
	PackageInfo() PackageInfo
	Config() AppPluginConfig
	TauriVersion() string
	BundleType() *BundleType
	SupportsMultipleWindows() bool
	Show() error
	Hide() error
	Exit(code int32)
	FetchDataStoreIdentifiers() ([]UUID16, error)
	RemoveDataStore(uuid UUID16) error
	DefaultWindowIconID() *ResourceID
	SetTheme(theme *Theme)
	SetDockVisibility(visible bool) error
	Windows() []FocusedWindow
}

// Version mirrors app::plugin::version.
func Version(h AppPluginHost) (string, error) {
	if h == nil {
		return "", ErrMissingHost
	}
	return h.PackageInfo().Version, nil
}

// Name mirrors app::plugin::name.
func Name(h AppPluginHost) (string, error) {
	if h == nil {
		return "", ErrMissingHost
	}
	return h.PackageInfo().Name, nil
}

// TauriVersion mirrors app::plugin::tauri_version.
func TauriVersion(h AppPluginHost) (string, error) {
	if h == nil {
		return "", ErrMissingHost
	}
	return h.TauriVersion(), nil
}

// Identifier mirrors app::plugin::identifier.
func Identifier(h AppPluginHost) (string, error) {
	if h == nil {
		return "", ErrMissingHost
	}
	return h.Config().Identifier, nil
}

// AppShow mirrors app::plugin::app_show (no-op outside macOS).
func AppShow(h AppPluginHost) error {
	if h == nil {
		return ErrMissingHost
	}
	if h.OS() == "darwin" {
		return h.Show()
	}
	return nil
}

// AppHide mirrors app::plugin::app_hide (no-op outside macOS).
func AppHide(h AppPluginHost) error {
	if h == nil {
		return ErrMissingHost
	}
	if h.OS() == "darwin" {
		return h.Hide()
	}
	return nil
}

// Exit mirrors app::plugin::exit.
func Exit(h AppPluginHost, code int32) error {
	if h == nil {
		return ErrMissingHost
	}
	h.Exit(code)
	return nil
}

// FetchDataStoreIdentifiers mirrors app::plugin::fetch_data_store_identifiers.
// Returns an empty slice outside Apple platforms.
func FetchDataStoreIdentifiers(h AppPluginHost) ([]UUID16, error) {
	if h == nil {
		return nil, ErrMissingHost
	}
	if h.OS() == "darwin" || h.OS() == "ios" {
		return h.FetchDataStoreIdentifiers()
	}
	return []UUID16{}, nil
}

// RemoveDataStore mirrors app::plugin::remove_data_store.
// Validates uuid length even on non-Apple platforms; no-op outside Apple platforms.
func RemoveDataStore(h AppPluginHost, uuidBytes []byte) error {
	if h == nil {
		return ErrMissingHost
	}
	uuid, err := ParseUUID16(uuidBytes)
	if err != nil {
		return err
	}
	if h.OS() == "darwin" || h.OS() == "ios" {
		return h.RemoveDataStore(uuid)
	}
	return nil
}

// DefaultWindowIcon mirrors app::plugin::default_window_icon.
// Note: upstream inserts an owned icon clone into the invoking webview's
// resource table on every call. Adapters implementing AppPluginHost must return
// a fresh per-invocation resource ID bound to the invoking webview's table.
func DefaultWindowIcon(h AppPluginHost) (*ResourceID, error) {
	if h == nil {
		return nil, ErrMissingHost
	}
	return h.DefaultWindowIconID(), nil
}

// SetAppTheme mirrors app::plugin::set_app_theme.
func SetAppTheme(h AppPluginHost, rawTheme *string) error {
	if h == nil {
		return ErrMissingHost
	}
	theme, err := ParseTheme(rawTheme)
	if err != nil {
		return err
	}
	h.SetTheme(theme)
	return nil
}

// SetDockVisibility mirrors app::plugin::set_dock_visibility.
// On macOS, remembers the first focused window and restores its focus afterward.
func SetDockVisibility(h AppPluginHost, visible bool) error {
	if h == nil {
		return ErrMissingHost
	}
	if h.OS() != "darwin" {
		return nil
	}
	var focused FocusedWindow
	for _, w := range h.Windows() {
		if w != nil && w.IsFocused() {
			focused = w
			break
		}
	}
	if err := h.SetDockVisibility(visible); err != nil {
		return err
	}
	if focused != nil {
		_ = focused.SetFocus()
	}
	return nil
}

// BundleTypeCmd mirrors app::plugin::bundle_type.
func BundleTypeCmd(h AppPluginHost) (*BundleType, error) {
	if h == nil {
		return nil, ErrMissingHost
	}
	return h.BundleType(), nil
}

// SupportsMultipleWindows mirrors app::plugin::supports_multiple_windows.
func SupportsMultipleWindows(h AppPluginHost) (bool, error) {
	if h == nil {
		return false, ErrMissingHost
	}
	return h.SupportsMultipleWindows(), nil
}

// CheckCommandArgs validates known app plugin command names (lowercase/snake_case).
// CheckCommandArgs reports whether name is a known command in plugin.rs.
// Note: this trims surrounding whitespace and must not be used as an exact dispatcher.
func CheckCommandArgs(name string) bool {
	switch strings.TrimSpace(name) {
	case "version", "name", "tauri_version", "identifier",
		"app_show", "app_hide", "exit",
		"fetch_data_store_identifiers", "remove_data_store",
		"fetch_profile_identifiers", "remove_profile",
		"default_window_icon", "set_app_theme", "set_dock_visibility",
		"bundle_type", "supports_multiple_windows":
		return true
	default:
		return false
	}
}
