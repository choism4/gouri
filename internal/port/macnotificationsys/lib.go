// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from mac-notification-sys 0.6.16, src/lib.rs.

// Package macnotificationsys translates mac-notification-sys 0.6.16.
package macnotificationsys

import (
	"crypto/rand"
	"sync"
	"sync/atomic"
	"time"
)

// initApplicationSet is INIT_APPLICATION_SET. Upstream asks Once::is_completed, which is false
// until the closure has returned: a notification must not reach the notification centre while
// another thread is still choosing the bundle identifier.
var initApplicationSet once

type once struct {
	once      sync.Once
	completed atomic.Bool
}

func (o *once) callOnce(f func()) {
	o.once.Do(func() {
		f()
		o.completed.Store(true)
	})
}

// SendNotification mirrors mac_notification_sys::send_notification.
func SendNotification(title string, subtitle *string, message string, options *Notification) (NotificationResponse, error) {
	if options != nil && options.DeliveryUnix != nil {
		if *options.DeliveryUnix < float64(time.Now().UTC().Unix()) {
			return NotificationResponse{Kind: ResponseNone}, notificationError(NotificationErrorScheduleInThePast)
		}
	}

	if err := ensureApplicationSet(); err != nil {
		return NotificationResponse{Kind: ResponseNone}, err
	}
	ensureDelegateInitiated()

	shouldWait := false
	opts := options
	if opts == nil {
		opts = NewNotification()
	} else {
		shouldWait = opts.needsResponse()
	}
	dict := opts.toDictionaryMap()

	var id [16]byte // Uuid::new_v4
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80

	entry := newPendingEntry(!shouldWait)
	insertPending(id, entry)
	defer removePending(id)

	sub := ""
	if subtitle != nil {
		sub = *subtitle
	}
	sysSendNotification(title, sub, message, dict, id, shouldWait)

	entry.mu.Lock()
	result := entry.result
	entry.mu.Unlock()
	return result, nil
}

// GetBundleIdentifierOrDefault mirrors get_bundle_identifier_or_default.
func GetBundleIdentifierOrDefault(appName string) string {
	if id, ok := GetBundleIdentifier(appName); ok {
		return id
	}
	return "com.apple.Finder"
}

// GetBundleIdentifier mirrors get_bundle_identifier.
func GetBundleIdentifier(appName string) (string, bool) {
	return sysGetBundleIdentifier(appName)
}

func ensureApplicationSet() error {
	if initApplicationSet.completed.Load() {
		return nil
	}
	bundle := GetBundleIdentifierOrDefault("use_default")
	return SetApplication(bundle)
}

func ensureDelegateInitiated() {
	sysSetupDelegate()
}

// SetApplication mirrors set_application.
func SetApplication(bundleIdent string) error {
	err := applicationError(ApplicationErrorAlreadySet, bundleIdent)
	initApplicationSet.callOnce(func() {
		if sysSetApplication(bundleIdent) {
			err = nil
		} else {
			err = applicationError(ApplicationErrorCouldNotSet, bundleIdent)
		}
	})
	return err
}
