//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from notify-rust 4.19.1, src/macos/mod.rs and src/macos/nsusernotifications.rs.

package notifyrust

import (
	"sync"

	"github.com/choism4/gouri/internal/port/macnotificationsys"
)

// SetApplication mirrors notify_rust::macos::set_application.
func SetApplication(bundleIdent string) error {
	return macnotificationsys.SetApplication(bundleIdent)
}

// GetBundleIdentifierOrDefault mirrors notify_rust::macos::get_bundle_identifier_or_default.
func GetBundleIdentifierOrDefault(appName string) string {
	return macnotificationsys.GetBundleIdentifierOrDefault(appName)
}

// NotificationHandle mirrors notify_rust::macos::NotificationHandle (NSUserNotificationCenter path).
type NotificationHandle struct {
	mu           sync.Mutex
	notification *Notification
}

// NewNotificationHandle mirrors NotificationHandle::new.
func NewNotificationHandle(n Notification) *NotificationHandle {
	return &NotificationHandle{notification: n.Finalize()}
}

type macOptions struct {
	asynchronous     bool
	forceCloseButton bool
	deliveryDate     *float64
}

func (h *NotificationHandle) take() *Notification {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := h.notification
	h.notification = nil
	return n
}

// Close mirrors impl Drop for NotificationHandle: if unused, sends asynchronously.
func (h *NotificationHandle) Close() {
	n := h.take()
	if n == nil {
		return
	}
	_, _ = sendMacNotification(n, macOptions{asynchronous: true})
}

// WaitForAction mirrors NotificationHandle::wait_for_action.
func (h *NotificationHandle) WaitForAction(fn func(string)) {
	n := h.take()
	if n == nil {
		return
	}
	resp, err := sendMacNotification(n, macOptions{})
	if err != nil {
		fn("__closed")
		return
	}
	switch resp.Kind {
	case macnotificationsys.ResponseActionButton:
		fn(resp.Content)
	case macnotificationsys.ResponseClick:
		fn("default")
	case macnotificationsys.ResponseReply:
		fn(resp.Content)
	default:
		fn("__closed")
	}
}

// WaitForResponse mirrors NotificationHandle::wait_for_response.
func (h *NotificationHandle) WaitForResponse(handler func(NotificationResponse)) error {
	n := h.take()
	if n == nil {
		return nil
	}
	resp, err := sendMacNotification(n, macOptions{})
	if err != nil {
		return err
	}
	var out NotificationResponse
	switch resp.Kind {
	case macnotificationsys.ResponseActionButton:
		out = NotificationResponse{Kind: NotificationResponseAction, Value: resp.Content}
	case macnotificationsys.ResponseClick:
		out = NotificationResponse{Kind: NotificationResponseDefault}
	case macnotificationsys.ResponseReply:
		out = NotificationResponse{Kind: NotificationResponseReply, Value: resp.Content}
	case macnotificationsys.ResponseCloseButton:
		out = NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonDismissed}
	default:
		out = NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonExpired}
	}
	handler(out)
	return nil
}

// OnClose mirrors NotificationHandle::on_close.
func (h *NotificationHandle) OnClose(handler func(CloseReason)) {
	n := h.take()
	if n == nil {
		return
	}
	resp, err := sendMacNotification(n, macOptions{forceCloseButton: true})
	if err != nil {
		handler(CloseReasonExpired)
		return
	}
	switch resp.Kind {
	case macnotificationsys.ResponseCloseButton:
		handler(CloseReasonDismissed)
	case macnotificationsys.ResponseNone:
		handler(CloseReasonExpired)
	}
}

// send is replaced by tests, which must not show anything.
var send = (*macnotificationsys.Notification).Send

func sendMacNotification(notification *Notification, opts macOptions) (macnotificationsys.NotificationResponse, error) {
	labels := make([]string, 0, len(notification.Actions)/2)
	labelToID := make(map[string]string, len(notification.Actions)/2)
	for i := 0; i+1 < len(notification.Actions); i += 2 {
		id := notification.Actions[i]
		label := notification.Actions[i+1]
		labels = append(labels, label)
		labelToID[label] = id
	}

	actionsLabel := "Options"
	if notification.ActionsLabel != nil {
		actionsLabel = *notification.ActionsLabel
	}

	var mainButton *macnotificationsys.MainButton
	switch {
	case notification.ReplyPlaceholder != nil:
		b := macnotificationsys.ResponseButton(*notification.ReplyPlaceholder)
		mainButton = &b
	case len(labels) == 0:
	case len(labels) == 1:
		b := macnotificationsys.SingleAction(labels[0])
		mainButton = &b
	default:
		b := macnotificationsys.DropdownActions(actionsLabel, labels)
		mainButton = &b
	}

	n := macnotificationsys.NewNotification().
		Title(notification.SummaryText).
		Message(notification.BodyText).
		MaybeSubtitle(notification.SubtitleText).
		MaybeSound(notification.SoundNameVal)

	if mainButton != nil {
		n.MainButton(*mainButton)
	}
	if notification.CloseButtonLabel != nil {
		n.CloseButton(*notification.CloseButtonLabel)
	}
	if !opts.asynchronous && opts.forceCloseButton && notification.CloseButtonLabel == nil {
		n.CloseButton("Close")
	}
	n.Asynchronous(opts.asynchronous)
	n.WaitForClick(!opts.asynchronous)
	if notification.PathToImage != nil {
		n.ContentImage(*notification.PathToImage)
	}
	if opts.deliveryDate != nil {
		n.DeliveryDate(*opts.deliveryDate)
	}

	resp, err := send(n)
	if err != nil {
		return macnotificationsys.NotificationResponse{Kind: macnotificationsys.ResponseNone},
			Error{Kind: ErrorKindMacNotificationSys, Cause: err}
	}
	if resp.Kind == macnotificationsys.ResponseActionButton {
		if id, ok := labelToID[resp.Content]; ok {
			resp.Content = id
		} else if len(notification.Actions) > 0 {
			resp.Content = notification.Actions[0]
		}
	}
	return resp, nil
}

func showNotification(n *Notification) (*NotificationHandle, error) {
	return NewNotificationHandle(*n), nil
}

// ScheduleRaw mirrors Notification::schedule_raw. timestamp is in seconds since 1970.
func (n *Notification) ScheduleRaw(timestamp float64) (*NotificationHandle, error) {
	return scheduleNotification(n, timestamp)
}

func scheduleNotification(n *Notification, deliveryDate float64) (*NotificationHandle, error) {
	if _, err := sendMacNotification(n, macOptions{asynchronous: true, deliveryDate: &deliveryDate}); err != nil {
		return nil, err
	}
	return &NotificationHandle{}, nil
}
