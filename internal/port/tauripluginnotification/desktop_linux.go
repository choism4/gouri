//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (Linux/BSD).
//
// Upstream talks to the notification server over D-Bus. The port has no D-Bus client, so nothing is
// shown on Linux yet and no signal arrives: only what happens on a signal is translated.

package tauripluginnotification

import (
	"sync"

	"github.com/choism4/gouri/internal/port/notifyrust"
)

type shownEntry struct {
	id   int32
	data any
}

type platformTracker struct {
	mu      sync.Mutex
	shown   map[uint32]shownEntry
	onClose map[uint32]func()
}

func (t *platformTracker) ensure() {
	if t.shown == nil {
		t.shown = make(map[uint32]shownEntry)
	}
	if t.onClose == nil {
		t.onClose = make(map[uint32]func())
	}
}

func configurePlatformNotification(*notifyrust.Notification, string, bool) error {
	return nil
}

func (imp impNotification) showOrTrack(_ *shared, _ func()) error {
	n, err := imp.build()
	if err != nil {
		return err
	}
	if imp.report {
		n.Action("default", "")
	}
	go func() { _, _ = n.Show() }()
	return nil
}

func onSignal(s *shared, member string, serverID uint32, action string) {
	switch member {
	case "ActionInvoked":
		s.tracker.mu.Lock()
		entry, ok := s.tracker.shown[serverID]
		s.tracker.mu.Unlock()
		if ok {
			if action == "default" {
				action = "tap"
			}
			s.dispatch(performedPayload(action, entry.data))
		}
	case "NotificationClosed":
		s.tracker.mu.Lock()
		s.tracker.ensure()
		delete(s.tracker.shown, serverID)
		cb := s.tracker.onClose[serverID]
		delete(s.tracker.onClose, serverID)
		s.tracker.mu.Unlock()
		if cb != nil {
			func() {
				defer func() { _ = recover() }()
				cb()
			}()
		}
	}
}

func closeTracked(*shared, []int32) {}
