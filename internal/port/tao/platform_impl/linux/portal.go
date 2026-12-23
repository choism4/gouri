// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/linux/portal.rs.
//
// Ownership:
// - DBusSessionConn returned by DBusSessionOpener is owned by the caller:
//   PortalTheme calls Close() via defer on every return path;
//   ReceiveThemeChanged transfers ownership to the background goroutine, which
//   calls Close() once when Process returns an error (connection closed/lost).

package linux

import (
	"errors"
	"log/slog"
	"time"

	"github.com/choism4/gouri/internal/port/tao"
)

// Exact D-Bus names, paths, interfaces, methods, signals, and timeout from portal.rs.
const (
	PortalBusName              = "org.freedesktop.portal.Desktop"
	PortalObjectPath           = "/org/freedesktop/portal/desktop"
	PortalSettingsInterface    = "org.freedesktop.portal.Settings"
	PortalReadMethod           = "Read"
	PortalSettingChangedSignal = "SettingChanged"
	PortalAppearanceNamespace  = "org.freedesktop.appearance"
	PortalColorSchemeKey       = "color-scheme"
	PortalCallTimeout          = 5 * time.Second
)

// DBusSettingChanged represents a decoded org.freedesktop.portal.Settings.SettingChanged signal.
type DBusSettingChanged struct {
	Namespace string
	Key       string
	Value     uint32
}

// DBusSessionConn abstracts a blocking session D-Bus connection.
type DBusSessionConn interface {
	// CallRead calls org.freedesktop.portal.Settings.Read(namespace, key) on dest/path with timeout.
	CallRead(dest, path, iface, method, namespace, key string, timeout time.Duration) (uint32, error)
	// AddSignalMatch registers a callback for (iface, signal); returns error if match fails.
	AddSignalMatch(iface, signal string, handler func(DBusSettingChanged)) error
	// Process waits up to timeout for incoming D-Bus messages; returns error when connection closes.
	Process(timeout time.Duration) error
	// Close closes the owned D-Bus connection (idempotent).
	Close() error
}

// DBusSessionOpener opens a new owned session D-Bus connection.
// This package has no D-Bus transport yet. Callers must supply the opener.
type DBusSessionOpener func() (DBusSessionConn, error)

// ErrNoDBusTransport means no opener was supplied. No connection was attempted.
var ErrNoDBusTransport = errors.New("portal: missing D-Bus transport (supply a DBusSessionOpener)")

// ErrNoDBusSession indicates that the supplied opener returned no connection.
var ErrNoDBusSession = errors.New("portal: no session D-Bus connection available")

// PortalTheme mirrors portal::theme.
// It always closes the session D-Bus connection before returning.
func PortalTheme(open DBusSessionOpener) (tao.Theme, error) {
	if open == nil {
		return tao.ThemeLight, ErrNoDBusTransport
	}
	conn, err := open()
	if err != nil {
		return tao.ThemeLight, err
	}
	if conn == nil {
		return tao.ThemeLight, ErrNoDBusSession
	}
	defer conn.Close()

	val, err := conn.CallRead(
		PortalBusName,
		PortalObjectPath,
		PortalSettingsInterface,
		PortalReadMethod,
		PortalAppearanceNamespace,
		PortalColorSchemeKey,
		PortalCallTimeout,
	)
	if err != nil {
		return tao.ThemeLight, err
	}
	return ColorSchemeToTheme(val), nil
}

// ReceiveThemeChanged mirrors portal::receive_theme_changed.
// It registers a SettingChanged match rule, forwards matching appearance
// color-scheme updates to onTheme, and runs conn.Process in a goroutine until
// Process returns an error (connection ended), closing conn before exiting.
// Returns the done channel of the background goroutine so callers/tests can wait.
func ReceiveThemeChanged(open DBusSessionOpener, post func(func()), onTheme func(tao.Theme) bool) (<-chan struct{}, error) {
	if open == nil {
		return nil, ErrNoDBusTransport
	}
	if post == nil {
		return nil, errors.New("portal: missing GTK dispatcher")
	}
	if onTheme == nil {
		return nil, errors.New("portal: theme callback is nil")
	}
	conn, err := open()
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, ErrNoDBusSession
	}

	// post enqueues FIFO without blocking the bus. Only GTK reads or clears
	// receiver, including callbacks already queued when the receiver breaks.
	receiver := onTheme
	if err := conn.AddSignalMatch(PortalSettingsInterface, PortalSettingChangedSignal, func(sig DBusSettingChanged) {
		if sig.Namespace == PortalAppearanceNamespace && sig.Key == PortalColorSchemeKey {
			theme := ColorSchemeToTheme(sig.Value)
			post(func() {
				if receiver != nil && !receiver(theme) {
					receiver = nil
					slog.Warn("Failed to send theme change request")
				}
			})
		}
	}); err != nil {
		_ = conn.Close()
		return nil, err
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer conn.Close()
		for {
			if err := conn.Process(PortalCallTimeout); err != nil {
				slog.Warn("D-Bus message processing error", "err", err)
				return
			}
		}
	}()
	return done, nil
}

// ColorSchemeToTheme mirrors portal::color_scheme_to_theme.
// 1 -> Dark (Prefer Dark), 2 -> Light (Prefer Light), anything else -> Light (No Preference).
func ColorSchemeToTheme(colorScheme uint32) tao.Theme {
	switch colorScheme {
	case 1:
		return tao.ThemeDark
	case 2:
		return tao.ThemeLight
	default:
		return tao.ThemeLight
	}
}
