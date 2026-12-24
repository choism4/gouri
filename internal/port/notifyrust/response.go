// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/response.rs.

package notifyrust

// CloseReason mirrors notify_rust::CloseReason.
type CloseReason int

const (
	CloseReasonExpired CloseReason = iota
	CloseReasonDismissed
	CloseReasonCloseAction
	CloseReasonOther
)

// CloseReasonFromU32 mirrors impl From<u32> for CloseReason.
func CloseReasonFromU32(raw uint32) (CloseReason, uint32) {
	switch raw {
	case 1:
		return CloseReasonExpired, 0
	case 2:
		return CloseReasonDismissed, 0
	case 3:
		return CloseReasonCloseAction, 0
	default:
		return CloseReasonOther, raw
	}
}

// NotificationResponseKind mirrors notify_rust::NotificationResponse variants.
type NotificationResponseKind int

const (
	NotificationResponseDefault NotificationResponseKind = iota
	NotificationResponseAction
	NotificationResponseReply
	NotificationResponseClosed
)

// NotificationResponse mirrors notify_rust::NotificationResponse.
type NotificationResponse struct {
	Kind   NotificationResponseKind
	Value  string
	Reason CloseReason
	Other  uint32
}

// IsDefaultAction mirrors NotificationResponse::is_default_action.
func (r NotificationResponse) IsDefaultAction() bool {
	return r.Kind == NotificationResponseDefault
}
