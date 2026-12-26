//go:build (darwin && !ios) || windows

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (macOS and Windows).

package tauripluginnotification

import "github.com/choism4/gouri/internal/port/notifyrust"

type platformTracker struct{}

// shownNotification is what this file uses of a NotificationHandle.
type shownNotification interface {
	WaitForResponse(func(notifyrust.NotificationResponse)) error
	Close()
}

// showNotification is replaced by tests, which must not show anything.
var showNotification = func(n *notifyrust.Notification) (shownNotification, error) { return n.Show() }

// showOrTrack is show, or show_tracked if somebody listens to actions.
func (imp impNotification) showOrTrack(s *shared, _ func()) error {
	n, err := imp.build()
	if err != nil {
		return err
	}
	go func() {
		h, err := showNotification(n)
		if err != nil {
			return
		}
		if !imp.report {
			h.Close()
			return
		}
		// What is left of wait: this goroutine lives until the user acts or the notification goes away.
		_ = h.WaitForResponse(func(response notifyrust.NotificationResponse) {
			switch response.Kind {
			case notifyrust.NotificationResponseDefault:
				s.dispatch(performedPayload("tap", imp.data))
			case notifyrust.NotificationResponseAction:
				s.dispatch(performedPayload(response.Value, imp.data))
			}
		})
	}()
	return nil
}

// closeTracked is close: notify-rust cannot remove a shown notification here.
func closeTracked(*shared, func(int32) bool) {}
