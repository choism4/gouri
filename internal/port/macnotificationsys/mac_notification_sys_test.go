// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Unit tests mirroring mac-notification-sys 0.6.16 src/bridge.rs tests.

package macnotificationsys

import (
	"maps"
	"strings"
	"testing"
)

func TestNeedsResponseTruthTable(t *testing.T) {
	if NewNotification().needsResponse() {
		t.Fatal("default notification should not need response")
	}
	if !NewNotification().MainButton(SingleAction("ok")).needsResponse() {
		t.Fatal("main_button should need response")
	}
	if !NewNotification().CloseButton("X").needsResponse() {
		t.Fatal("close_button should need response")
	}
	if !NewNotification().WaitForClick(true).needsResponse() {
		t.Fatal("wait_for_click should need response")
	}
	if NewNotification().DeliveryDate(1.0).needsResponse() {
		t.Fatal("delivery_date alone should not need response")
	}
	n := NewNotification().MainButton(SingleAction("ok")).Asynchronous(true)
	if n.needsResponse() {
		t.Fatal("asynchronous(true) must override needs_response")
	}
}

func TestToDictionaryMap(t *testing.T) {
	n := NewNotification().
		MainButton(DropdownActions("Options", []string{"One", "Two"})).
		CloseButton("Dismiss").
		DefaultSound().
		WaitForClick(true)
	m := n.toDictionaryMap()
	if m["mainButtonLabel"] != "Options" || m["actions"] != "One,Two" || m["closeButtonLabel"] != "Dismiss" {
		t.Fatalf("unexpected dict: %+v", m)
	}
	if m["sound"] != "NSUserNotificationDefaultSoundName" || m["click"] != "yes" || m["asynchronous"] != "no" {
		t.Fatalf("unexpected dict flags: %+v", m)
	}
	r := NewNotification().MainButton(ResponseButton("Reply...")).Sound("Blow").Asynchronous(true).toDictionaryMap()
	if r["response"] != "yes" || r["sound"] != "Blow" || r["asynchronous"] != "yes" {
		t.Fatalf("unexpected response dict: %+v", r)
	}
}

func TestBridgeCallbacksAndFirstWins(t *testing.T) {
	idReply := [16]byte{0x9a, 1}
	insertPending(idReply, newPendingEntry(false))
	notificationActivated(idReply, 3, "hello world", -1)
	if !notificationIsDone(idReply) {
		t.Fatal("expected done after reply")
	}
	e := removePending(idReply)
	if got, ok := e.result.AsReply(); !ok || got != "hello world" || !e.result.HasContent() {
		t.Fatalf("unexpected reply: %+v", e.result)
	}

	idAction := [16]byte{0x9b, 2}
	insertPending(idAction, newPendingEntry(false))
	notificationActivated(idAction, 1, "Delete", -1)
	e = removePending(idAction)
	if got, ok := e.result.AsActionButton(); !ok || got != "Delete" {
		t.Fatalf("unexpected action: %+v", e.result)
	}

	idClick := [16]byte{0x9b, 3}
	insertPending(idClick, newPendingEntry(false))
	notificationActivated(idClick, 2, "", -1)
	e = removePending(idClick)
	if e.result.Kind != ResponseClick || e.result.HasContent() {
		t.Fatalf("unexpected click: %+v", e.result)
	}

	idClose := [16]byte{0x9c, 3}
	insertPending(idClose, newPendingEntry(false))
	notificationDismissed(idClose, "Nevermind")
	e = removePending(idClose)
	if got, ok := e.result.AsCloseButton(); !ok || got != "Nevermind" {
		t.Fatalf("unexpected close button: %+v", e.result)
	}

	idAuto := [16]byte{0x9d, 4}
	insertPending(idAuto, newPendingEntry(false))
	notificationAutoDismissed(idAuto)
	e = removePending(idAuto)
	if e.result.Kind != ResponseNone {
		t.Fatalf("unexpected auto dismiss: %+v", e.result)
	}

	idFirst := [16]byte{0x9e, 5}
	insertPending(idFirst, newPendingEntry(false))
	notificationActivated(idFirst, 3, "first", -1)
	notificationActivated(idFirst, 3, "second", -1)
	e = removePending(idFirst)
	if e.result.Content != "first" {
		t.Fatalf("first-wins violated: %+v", e.result)
	}
}

func TestBridgeDeliveredAndUnknownUUID(t *testing.T) {
	id := [16]byte{0x9f, 6}
	entry := newPendingEntry(false)
	insertPending(id, entry)
	defer removePending(id)

	if notificationIsDelivered(id) {
		t.Fatal("should not be delivered initially")
	}
	notificationDelivered(id)
	if !notificationIsDelivered(id) {
		t.Fatal("expected delivered")
	}
	if entry.done.Load() {
		t.Fatal("delivered must not set done")
	}
	waitForDelivery(id)

	unknown := [16]byte{0xff}
	if !notificationIsDelivered(unknown) || !notificationIsDone(unknown) {
		t.Fatal("unknown uuid should report delivered and done")
	}
	waitForDelivery(unknown)
	waitForNotification(unknown)
	completeNotification(unknown, NotificationResponse{Kind: ResponseNone})
}

func TestErrorTexts(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{applicationError(ApplicationErrorAlreadySet, "a.b"), "Application 'a.b' can only be set once."},
		{applicationError(ApplicationErrorCouldNotSet, "a.b"), `Could not set application 'a.b', using default "com.apple.Terminal"`},
		{notificationError(NotificationErrorScheduleInThePast), "Can not schedule notification in the past"},
		{notificationError(NotificationErrorUnableToSchedule), "Could not schedule notification"},
		{notificationError(NotificationErrorUnableToDeliver), "Could not deliver notification"},
	}
	for _, tc := range cases {
		if got := tc.err.Error(); got != tc.want {
			t.Fatalf("error text = %q, want %q", got, tc.want)
		}
	}
}

func TestScheduleInThePastRejected(t *testing.T) {
	n := NewNotification().DeliveryDate(1.0)
	_, err := n.Send()
	if err == nil || !strings.Contains(err.Error(), "Can not schedule notification in the past") {
		t.Fatalf("expected ScheduleInThePast, got %v", err)
	}
}

// Upstream's Once::is_completed is false until the closure has returned.
func TestOnceIsCompletedAfterTheClosure(t *testing.T) {
	var o once
	o.callOnce(func() {
		if o.completed.Load() {
			t.Error("completed while the closure still runs")
		}
	})
	if !o.completed.Load() {
		t.Error("not completed after the closure")
	}
	o.callOnce(func() { t.Error("ran twice") })
}

func TestBuilderSetsEveryField(t *testing.T) {
	subtitle, sound := "maybe", "Ping"
	n := NewNotification().Title("t").Message("m").Subtitle("s").AppIconPath("/i").ContentImage("/c").
		MainButton(SingleAction("Go")).Sound("Blow").MaybeSound(nil).DeliveryDate(4e9)
	if n.TitleText != "t" || n.MessageText != "m" || *n.SubtitleText != "s" || n.SoundOpt != nil {
		t.Errorf("%+v", n)
	}
	want := map[string]string{
		"mainButtonLabel": "Go", "actions": "", "closeButtonLabel": "", "appIcon": "/i", "contentImage": "/c",
		"response": "", "deliveryDate": "4000000000", "asynchronous": "no", "sound": "", "click": "no",
	}
	if got := n.toDictionaryMap(); !maps.Equal(got, want) {
		t.Errorf("dictionary = %v, want %v", got, want)
	}
	n.MaybeSubtitle(&subtitle).MaybeSound(&sound)
	if *n.SubtitleText != "maybe" || n.SoundOpt == nil || n.SoundOpt.Custom != "Ping" {
		t.Errorf("%+v", n)
	}
	if n.MaybeSubtitle(nil).SubtitleText != nil {
		t.Error("the subtitle stays")
	}
}
