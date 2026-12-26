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
	"time"

	"github.com/choism4/gouri/internal/port/dbus"
	"github.com/choism4/gouri/internal/port/dbus/dbustest"
	"github.com/choism4/gouri/internal/port/notifyrust"
)

// sent is a notification that arrived at the server of the test.
type sent struct {
	signature, app, icon, title, body string
	replaces                          uint32
	actions                           []string
}

func TestNotificationServer(t *testing.T) {
	dbustest.Session(t)
	arrived, closed := make(chan sent, 1), make(chan uint32, 1)
	number := uint32(40)
	server, err := dbus.Session(func(c dbus.Call) error {
		switch c.Member {
		case "Notify":
			s := sent{signature: c.Signature, app: c.Body.String(), replaces: c.Body.Uint32(), icon: c.Body.String(),
				title: c.Body.String(), body: c.Body.String(), actions: c.Body.Strings()}
			number++
			c.Return(number)
			arrived <- s
			return c.Body.Err()
		case "CloseNotification":
			closed <- c.Body.Uint32()
			return nil
		}
		return c.UnknownMethod()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err := server.RequestName(notifyrust.BusName); err != nil {
		t.Fatal(err)
	}
	next := func(what string, c <-chan string) string {
		t.Helper()
		select {
		case s := <-c:
			return s
		case <-time.After(10 * time.Second):
			t.Fatal("no", what)
			return ""
		}
	}
	emit := func(member string, args ...any) {
		t.Helper()
		if err := server.Emit(notifyrust.ObjectPath, notifyrust.Interface, member, args...); err != nil {
			t.Fatal(err)
		}
	}

	n := initDesktop(nil)
	exe := notifyrust.New().Appname
	if err := n.Builder().Title("한글").Body("body").Sound("bell").Show(); err != nil {
		t.Fatal(err)
	}
	want := sent{signature: "susssasa{sv}i", app: exe, icon: exe, title: "한글", body: "body", actions: []string{}}
	if got := <-arrived; !slices.Equal(got.actions, want.actions) || got.title != want.title || got.body != want.body ||
		got.app != want.app || got.icon != want.icon || got.signature != want.signature || got.replaces != 0 {
		t.Errorf("%+v, want %+v", got, want)
	}

	done := make(chan string, 9)
	if err := n.OnAction(func(p *ActionPerformed) { done <- p.ActionID }); err != nil {
		t.Fatal(err)
	}
	if err := n.RegisterActionTypes([]ActionType{{ID: "mail", Actions: []Action{{ID: "read", Title: "Read"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := n.Builder().ID(7).Title("t").Icon("i").ActionTypeID("mail").OnClose(func() { done <- "closed" }).Show(); err != nil {
		t.Fatal(err)
	}
	if got := <-arrived; !slices.Equal(got.actions, []string{"read", "Read", "default", ""}) || got.icon != "i" {
		t.Errorf("%+v", got)
	}
	emit("ActionInvoked", uint32(41), "default") // the first one, which nobody listened to
	emit("ActionInvoked", uint32(42), "default")
	emit("ActionInvoked", uint32(42), "read")
	emit("ActionInvoked", uint32(42)) // not of this shape
	for _, want := range []string{"tap", "read"} {
		if got := next("action", done); got != want {
			t.Errorf("action %q, want %q", got, want)
		}
	}
	if err := n.RemoveActive([]int32{8}); err != nil {
		t.Fatal(err)
	}
	if err := n.RemoveActive([]int32{7}); err != nil {
		t.Fatal(err)
	}
	if got := <-closed; got != 42 {
		t.Errorf("%d was closed", got)
	}
	emit("NotificationClosed", uint32(42), uint32(3))
	if got := next("end", done); got != "closed" {
		t.Error(got)
	}
	_ = n.RemoveAllActive()
	if len(closed) != 0 || len(done) != 0 {
		t.Error("the notification is still known")
	}

	// Without the subscription notify-rust shows it over a connection of its own.
	h, err := notifyrust.New().Summary("alone").SoundName("bell").ID(5).Timeout(notifyrust.Timeout{Kind: notifyrust.TimeoutNever}).Show()
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	if got := <-arrived; got.title != "alone" || got.replaces != 5 || got.signature != want.signature {
		t.Errorf("%+v", got)
	}
}

func TestWithoutBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+t.TempDir()+"/none")
	n := initDesktop(nil)
	impNotification{}.track(n.shared, notifyrust.New(), nil)
	if err := n.RemoveAllActive(); err != nil || n.shared.tracker.connection != nil {
		t.Error(err)
	}
}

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
