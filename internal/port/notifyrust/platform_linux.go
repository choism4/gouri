//go:build linux && !android

// Copyright (c) 2017 Hendrik Sollich
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/xdg/mod.rs and src/xdg/zbus_rs.rs (what tauri-plugin-notification 2.8.1 uses).

package notifyrust

import "github.com/choism4/gouri/internal/port/dbus"

// The Desktop Notifications Specification.
const (
	BusName    = "org.freedesktop.Notifications"
	ObjectPath = "/org/freedesktop/Notifications"
	Interface  = "org.freedesktop.Notifications"
)

// NotificationHandle has the connection that sent the notification. Some servers close the notification with it.
type NotificationHandle struct{ connection *dbus.Conn }

func showNotification(n *Notification) (*NotificationHandle, error) {
	connection, err := dbus.Session(nil)
	if err != nil {
		return nil, Error{Kind: ErrorKindMsg, Cause: err}
	}
	id, hints := uint32(0), dbus.Strings{}
	if n.IDVal != nil {
		id = *n.IDVal
	}
	if n.SoundNameVal != nil {
		hints["sound-name"] = *n.SoundNameVal
	}
	if _, err := connection.Call(BusName, ObjectPath, Interface, "Notify",
		n.Appname, id, n.IconName, n.SummaryText, n.BodyText, n.Actions, hints, n.TimeoutVal.Int32()); err != nil {
		_ = connection.Close()
		return nil, Error{Kind: ErrorKindMsg, Cause: err}
	}
	return &NotificationHandle{connection}, nil
}

// Close ends the connection, which Rust does when the handle is dropped.
func (h *NotificationHandle) Close() { _ = h.connection.Close() }
