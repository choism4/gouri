//go:build linux && !android

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-notification 2.8.1, src/desktop.rs (Linux/BSD).

package tauripluginnotification

import (
	"sync"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/notifyrust"
)

type shownEntry struct {
	id   int32
	data any
}

// platformTracker is Tracker. Servers such as the one of GNOME close a notification when the connection that sent it
// ends, so all of them go over one that stays open. It also brings the signals of all of them.
type platformTracker struct {
	connect    sync.Once
	connection *dbus.Conn // nil when it could not be set up

	mu      sync.Mutex
	shown   map[uint32]shownEntry // what the server still shows, by its number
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

// OnClose sets what runs once the server reports that the notification is closed.
func (b *NotificationBuilder) OnClose(fn func()) *NotificationBuilder { b.onClose = fn; return b }

// showOrTrack is show_tracked.
func (imp impNotification) showOrTrack(s *shared, onClose func()) error {
	n, err := imp.build()
	if err != nil {
		return err
	}
	if imp.report {
		n.Action("default", "") // A server reports a click on the notification itself only for one that has this action.
	}
	go imp.track(s, n, onClose)
	return nil
}

func (imp impNotification) track(s *shared, n *notifyrust.Notification, onClose func()) {
	t := &s.tracker
	t.connect.Do(func() { t.connection = listen(s) })
	if t.connection == nil {
		if h, err := n.Show(); err == nil {
			h.Close()
		}
		return
	}
	// A signal that arrives before the number is recorded has to wait for it.
	t.mu.Lock()
	defer t.mu.Unlock()
	number, err := notify(t.connection, n)
	if err != nil {
		return
	}
	t.ensure()
	if imp.report {
		t.shown[number] = shownEntry{imp.id, imp.data}
	}
	if onClose != nil {
		t.onClose[number] = onClose
	}
}

// notify sends the notification and returns the number that the server gave it.
func notify(connection *dbus.Conn, n *notifyrust.Notification) (uint32, error) {
	hints := dbus.Strings{} // the only one that the plugin sets
	if n.SoundNameVal != nil {
		hints["sound-name"] = *n.SoundNameVal
	}
	r, err := connection.Call(notifyrust.BusName, notifyrust.ObjectPath, notifyrust.Interface, "Notify",
		n.Appname, uint32(0), n.IconName, n.SummaryText, n.BodyText, n.Actions, hints, int32(-1))
	if err != nil {
		return 0, err
	}
	return r.Uint32(), r.Err()
}

// listen connects to the session bus. No signal of a later notification is missed.
func listen(s *shared) *dbus.Conn {
	connection, err := dbus.Session(nil)
	if err != nil {
		return nil
	}
	if err := connection.Subscribe(notifyrust.ObjectPath, notifyrust.Interface, func(signal dbus.Signal) {
		number := signal.Body.Uint32()
		action := ""
		if want := map[string]string{"ActionInvoked": "us", "NotificationClosed": "uu"}[signal.Member]; want == "" || signal.Signature != want {
			return
		}
		if signal.Member == "ActionInvoked" {
			action = signal.Body.String()
		}
		if signal.Body.Err() == nil {
			onSignal(s, signal.Member, number, action)
		}
	}); err != nil {
		_ = connection.Close()
		return nil
	}
	return connection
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

// closeTracked is close. The server reports each one that it closed, and only then it is forgotten.
func closeTracked(s *shared, which func(id int32) bool) {
	t := &s.tracker
	t.mu.Lock()
	connection := t.connection
	var numbers []uint32
	for number, entry := range t.shown {
		if which(entry.id) {
			numbers = append(numbers, number)
		}
	}
	t.mu.Unlock()
	if connection == nil {
		return
	}
	for _, number := range numbers {
		_, _ = connection.Call(notifyrust.BusName, notifyrust.ObjectPath, notifyrust.Interface, "CloseNotification", number)
	}
}
