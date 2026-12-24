//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/xdg/mod.rs (minimal surface used by
// tauri-plugin-notification 2.8.1).
// Note: Go has no zbus/D-Bus dependency in go.mod; the Linux plugin path falls
// back to ErrorKindImplementationMissing when no D-Bus session client is wired.

package notifyrust

// NotificationHandle mirrors notify_rust::xdg::NotificationHandle.
type NotificationHandle struct {
	notification Notification
}

func showNotification(n *Notification) (*NotificationHandle, error) {
	return &NotificationHandle{notification: *n.Finalize()}, Error{Kind: ErrorKindImplementationMissing}
}

func (h *NotificationHandle) WaitForAction(fn func(string))                    { fn("__closed") }
func (h *NotificationHandle) WaitForResponse(func(NotificationResponse)) error { return nil }
func (h *NotificationHandle) OnClose(func(CloseReason))                        {}
func (h *NotificationHandle) Close()                                           {}
