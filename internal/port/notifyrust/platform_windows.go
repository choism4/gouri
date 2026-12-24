//go:build windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/windows.rs.

package notifyrust

import (
	"errors"

	"github.com/choism4/gouri/internal/port/notifyrust/winrtnotification"
)

// NotificationHandle mirrors notify_rust::windows::NotificationHandle.
type NotificationHandle = toastHandle

func showNotification(notification *Notification) (*NotificationHandle, error) {
	toast, received := prepareToast(notification)
	if err := toast.Show(); err != nil {
		text := err.Error()
		var os *winrtnotification.OSError
		if errors.As(err, &os) {
			text = os.Debug()
		}
		return nil, Error{Kind: ErrorKindMsg, Msg: text}
	}
	return &NotificationHandle{notification: notification.Finalize(), events: received}, nil
}
