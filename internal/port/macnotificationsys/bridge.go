// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, src/bridge.rs.

package macnotificationsys

import "time"

// deliveryTimeoutSecs matches DELIVERY_TIMEOUT_SECS in bridge.rs and
// kDeliveryTimeoutSecs in objc/notify.m.
const deliveryTimeoutSecs = 2

func completeNotification(id [16]byte, response NotificationResponse) {
	entry := getPending(id)
	if entry == nil {
		return
	}
	// Acquire result lock BEFORE checking done so check-and-set is atomic
	// (first-wins guard, matching upstream bridge.rs).
	entry.mu.Lock()
	if !entry.done.Load() {
		entry.result = response
		entry.done.Store(true)
		close(entry.doneCh)
	}
	entry.mu.Unlock()
}

// notificationActivated mirrors rust_notification_activated.
// activationType: 0=none, 1=actionClicked, 2=contentsClicked, 3=replied.
func notificationActivated(id [16]byte, activationType uint8, actionValue string, _ int64) {
	var response NotificationResponse
	switch activationType {
	case 1:
		response = NotificationResponse{Kind: ResponseActionButton, Content: actionValue}
	case 2:
		response = NotificationResponse{Kind: ResponseClick}
	case 3:
		response = NotificationResponse{Kind: ResponseReply, Content: actionValue}
	default:
		response = NotificationResponse{Kind: ResponseNone}
	}
	completeNotification(id, response)
}

// notificationDismissed mirrors rust_notification_dismissed.
func notificationDismissed(id [16]byte, buttonTitle string) {
	completeNotification(id, NotificationResponse{Kind: ResponseCloseButton, Content: buttonTitle})
}

// notificationAutoDismissed mirrors rust_notification_auto_dismissed.
func notificationAutoDismissed(id [16]byte) {
	completeNotification(id, NotificationResponse{Kind: ResponseNone})
}

// notificationIsDone mirrors rust_notification_is_done.
func notificationIsDone(id [16]byte) bool {
	entry := getPending(id)
	if entry == nil {
		return true
	}
	return entry.done.Load()
}

// waitForNotification mirrors rust_wait_for_notification.
func waitForNotification(id [16]byte) {
	entry := getPending(id)
	if entry == nil {
		return
	}
	<-entry.doneCh
}

// notificationDelivered mirrors rust_notification_delivered.
func notificationDelivered(id [16]byte) {
	entry := getPending(id)
	if entry == nil {
		return
	}
	entry.deliveredMu.Lock()
	if !entry.delivered {
		entry.delivered = true
		close(entry.deliveredCh)
	}
	entry.deliveredMu.Unlock()
}

// notificationIsDelivered mirrors rust_notification_is_delivered.
func notificationIsDelivered(id [16]byte) bool {
	entry := getPending(id)
	if entry == nil {
		return true
	}
	entry.deliveredMu.Lock()
	d := entry.delivered
	entry.deliveredMu.Unlock()
	return d
}

// waitForDelivery mirrors rust_wait_for_delivery.
func waitForDelivery(id [16]byte) {
	entry := getPending(id)
	if entry == nil {
		return
	}
	timer := time.NewTimer(deliveryTimeoutSecs * time.Second)
	defer timer.Stop()
	select {
	case <-entry.deliveredCh:
	case <-timer.C:
	}
}
