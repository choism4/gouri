//go:build darwin && !ios

// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package notifyrust

import (
	"errors"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/macnotificationsys"
)

// answer replaces the notification centre: it records what would be sent and responds.
func answer(t *testing.T, r macnotificationsys.NotificationResponse, err error) *[]*macnotificationsys.Notification {
	t.Helper()
	var sent []*macnotificationsys.Notification
	real := send
	send = func(n *macnotificationsys.Notification) (macnotificationsys.NotificationResponse, error) {
		sent = append(sent, n)
		return r, err
	}
	t.Cleanup(func() { send = real })
	return &sent
}

func macResponse(kind macnotificationsys.NotificationResponseKind, content string) macnotificationsys.NotificationResponse {
	return macnotificationsys.NotificationResponse{Kind: kind, Content: content}
}

// Show sends nothing. An unused handle sends when it is closed, without waiting, and only once.
func TestUnusedHandleSendsAsynchronously(t *testing.T) {
	sent := answer(t, macResponse(macnotificationsys.ResponseNone, ""), nil)
	n := New().Summary("title").Body("body").SoundName("Ping").Action("y", "Yes")
	h, err := n.Show()
	if err != nil || len(*sent) != 0 {
		t.Fatalf("Show = %v and sent %d", err, len(*sent))
	}
	n.Summary("changed later")
	h.Close()
	h.Close()
	if err := h.WaitForResponse(func(NotificationResponse) { t.Error("a used handle answered") }); err != nil {
		t.Error(err)
	}
	want := macnotificationsys.NewNotification().Title("title").Message("body").Sound("Ping").
		MainButton(macnotificationsys.SingleAction("Yes")).Asynchronous(true).WaitForClick(false)
	if len(*sent) != 1 || !reflect.DeepEqual((*sent)[0], want) {
		t.Fatalf("sent %+v, want %+v once", *sent, want)
	}
}

func TestWaitForResponse(t *testing.T) {
	type native = macnotificationsys.NotificationResponse
	n := New().Summary("t").Action("y", "Yes").Action("n", "No")
	for _, c := range []struct {
		native native
		want   NotificationResponse
		action string
	}{
		{macResponse(macnotificationsys.ResponseClick, ""), NotificationResponse{Kind: NotificationResponseDefault}, "default"},
		{macResponse(macnotificationsys.ResponseActionButton, "No"), NotificationResponse{Kind: NotificationResponseAction, Value: "n"}, "n"},
		// A click on the button of the menu itself reports its title.
		{macResponse(macnotificationsys.ResponseActionButton, "Options"), NotificationResponse{Kind: NotificationResponseAction, Value: "y"}, "y"},
		{macResponse(macnotificationsys.ResponseReply, "text"), NotificationResponse{Kind: NotificationResponseReply, Value: "text"}, "text"},
		{macResponse(macnotificationsys.ResponseCloseButton, "Close"), NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonDismissed}, "__closed"},
		{macResponse(macnotificationsys.ResponseNone, ""), NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonExpired}, "__closed"},
	} {
		sent := answer(t, c.native, nil)
		h, _ := n.Show()
		var got NotificationResponse
		if err := h.WaitForResponse(func(r NotificationResponse) { got = r }); err != nil || got != c.want {
			t.Errorf("%+v: WaitForResponse = %+v, %v, want %+v", c.native, got, err, c.want)
		}
		h, _ = n.Show()
		action := ""
		h.WaitForAction(func(s string) { action = s })
		if action != c.action {
			t.Errorf("%+v: WaitForAction = %q, want %q", c.native, action, c.action)
		}
		want := macnotificationsys.NewNotification().Title("t").Message("").
			MainButton(macnotificationsys.DropdownActions("Options", []string{"Yes", "No"})).Asynchronous(false).WaitForClick(true)
		if !reflect.DeepEqual((*sent)[0], want) {
			t.Errorf("sent %+v, want %+v", (*sent)[0], want)
		}
	}
}

func TestWaitErrors(t *testing.T) {
	answer(t, macnotificationsys.NotificationResponse{}, errors.New("no"))
	h, _ := New().Show()
	var e Error
	if err := h.WaitForResponse(func(NotificationResponse) { t.Error("answered") }); !errors.As(err, &e) || e.Kind != ErrorKindMacNotificationSys || err.Error() != "no" {
		t.Errorf("err = %#v", err)
	}
	h, _ = New().Show()
	got := ""
	h.WaitForAction(func(s string) { got = s })
	if got != "__closed" {
		t.Errorf("WaitForAction = %q", got)
	}
}

// on_close asks for a button to close with, and a click on the notification is not a close.
func TestOnClose(t *testing.T) {
	for _, c := range []struct {
		kind macnotificationsys.NotificationResponseKind
		want []CloseReason
	}{
		{macnotificationsys.ResponseCloseButton, []CloseReason{CloseReasonDismissed}},
		{macnotificationsys.ResponseNone, []CloseReason{CloseReasonExpired}},
		{macnotificationsys.ResponseClick, nil},
	} {
		sent := answer(t, macResponse(c.kind, ""), nil)
		h, _ := New().Show()
		var got []CloseReason
		h.OnClose(func(r CloseReason) { got = append(got, r) })
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("kind %v: reasons = %v, want %v", c.kind, got, c.want)
		}
		if b := (*sent)[0].CloseBtn; b == nil || *b != "Close" {
			t.Errorf("close button = %v", b)
		}
	}
}

func TestReplyAndSchedule(t *testing.T) {
	sent := answer(t, macResponse(macnotificationsys.ResponseNone, ""), nil)
	h, err := New().Reply("Answer").Action("y", "Yes").ScheduleRaw(4e9)
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	want := macnotificationsys.NewNotification().Title("").Message("").
		MainButton(macnotificationsys.ResponseButton("Answer")).Asynchronous(true).WaitForClick(false).DeliveryDate(4e9)
	if len(*sent) != 1 || !reflect.DeepEqual((*sent)[0], want) {
		t.Fatalf("sent %+v, want %+v once", *sent, want)
	}
}
