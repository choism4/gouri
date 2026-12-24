//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (tests).

package tauripluginnotification

import (
	"slices"
	"testing"
)

func TestSignalsOfTrackedNotificationAreReportedUntilItCloses(t *testing.T) {
	n := initDesktop(nil)
	var seen []string
	if err := n.OnAction(func(p *ActionPerformed) { seen = append(seen, p.ActionID) }); err != nil {
		t.Fatal(err)
	}
	s := n.shared
	s.tracker.ensure()
	s.tracker.shown[41] = shownEntry{7, map[string]any{"id": 7}}

	onSignal(s, "ActionInvoked", 41, "default")
	onSignal(s, "ActionInvoked", 41, "snooze")
	onSignal(s, "ActionInvoked", 42, "default") // maybe of another app
	onSignal(s, "NotificationClosed", 41, "")
	onSignal(s, "ActionInvoked", 41, "default")
	if !slices.Equal(seen, []string{"tap", "snooze"}) || len(s.tracker.shown) != 0 {
		t.Fatalf("seen = %v, shown = %v", seen, s.tracker.shown)
	}
}

func TestOnCloseRunsOnceWithoutTheLockHeld(t *testing.T) {
	s := newShared()
	closed := 0
	s.tracker.ensure()
	s.tracker.onClose[41] = func() {
		s.tracker.mu.Lock() // deadlocks if the callback runs with the lock held
		defer s.tracker.mu.Unlock()
		if _, ok := s.tracker.onClose[41]; ok {
			t.Error("the callback is still registered")
		}
		closed++
	}
	s.tracker.onClose[42] = func() { panic("boom") }
	for _, id := range []uint32{42, 41, 41} {
		onSignal(s, "NotificationClosed", id, "")
	}
	if closed != 1 {
		t.Fatalf("the callback ran %d times", closed)
	}
}
