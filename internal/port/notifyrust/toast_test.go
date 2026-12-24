// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package notifyrust

import (
	"reflect"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/notifyrust/winrtnotification"
)

func handleWith(r NotificationResponse) *toastHandle {
	e := newEvents(1)
	e.send(r)
	e.dropSender()
	return &toastHandle{notification: New(), events: e}
}

func TestToastHandleWaits(t *testing.T) {
	// wait_for_action_returns_custom_action and wait_for_action_keeps_closed_compatibility_keyword
	for _, c := range []struct {
		event NotificationResponse
		want  string
	}{
		{NotificationResponse{Kind: NotificationResponseAction, Value: "clicked_a"}, "clicked_a"},
		{NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonDismissed}, "__closed"},
		{NotificationResponse{Kind: NotificationResponseDefault}, "__closed"},
	} {
		got := ""
		handleWith(c.event).WaitForAction(func(s string) { got = s })
		if got != c.want {
			t.Errorf("%+v: WaitForAction = %q, want %q", c.event, got, c.want)
		}
	}

	// wait_for_response_preserves_close_reason
	var got NotificationResponse
	expired := NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonExpired}
	if err := handleWith(expired).WaitForResponse(func(r NotificationResponse) { got = r }); err != nil || got != expired {
		t.Errorf("WaitForResponse = %+v, %v", got, err)
	}
}

// A toast that Windows lets go of without an event ends the wait. Otherwise a goroutine would stay
// for every such toast.
func TestToastWaitEndsWithItsHandlers(t *testing.T) {
	_, received := prepareToast(New())
	h := &toastHandle{events: received}
	done := make(chan error, 1)
	go func() {
		done <- h.WaitForResponse(func(r NotificationResponse) { t.Errorf("unexpected response %+v", r) })
	}()
	received.dropSender()
	select {
	case err := <-done:
		t.Fatalf("ended with %v while one handler is left", err)
	case <-time.After(20 * time.Millisecond):
	}
	received.dropSender()
	select {
	case err := <-done:
		if err == nil || err.Error() != "failed to get notification response: receiving on a closed channel" {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting although no handler is left")
	}
	closed := false
	h.OnClose(func(CloseReason) { closed = true })
	if closed {
		t.Fatal("OnClose reported a toast that was not closed")
	}
}

func TestOnCloseSkipsActions(t *testing.T) {
	e := newEvents(2)
	e.send(NotificationResponse{Kind: NotificationResponseAction, Value: "a"})
	e.send(NotificationResponse{Kind: NotificationResponseClosed, Reason: CloseReasonCloseAction})
	var got []CloseReason
	(&toastHandle{events: e}).OnClose(func(r CloseReason) { got = append(got, r) })
	if len(got) != 1 || got[0] != CloseReasonCloseAction {
		t.Fatalf("reasons = %v", got)
	}
}

func TestCloseReasonFromToast(t *testing.T) {
	reason := func(r winrtnotification.ToastDismissalReason) *winrtnotification.ToastDismissalReason { return &r }
	for _, c := range []struct {
		reason *winrtnotification.ToastDismissalReason
		want   CloseReason
	}{
		{nil, CloseReasonOther},
		{reason(winrtnotification.ToastDismissalReasonTimedOut), CloseReasonExpired},
		{reason(winrtnotification.ToastDismissalReasonUserCanceled), CloseReasonDismissed},
		{reason(winrtnotification.ToastDismissalReasonApplicationHidden), CloseReasonCloseAction},
		{reason(7), CloseReasonOther},
	} {
		if got := closeReasonFromToast(c.reason); got != c.want {
			t.Errorf("reason %v = %v, want %v", c.reason, got, c.want)
		}
	}
}

func TestBuildToast(t *testing.T) {
	for _, c := range []struct {
		name string
		n    *Notification
		want *winrtnotification.Toast
	}{
		// The subtitle is there although it is empty, and a notification without a sound is silent.
		{"plain", New().Summary("s").Body("b"),
			winrtnotification.New(winrtnotification.PowershellAppID).Title("s").Text1("").Text2("b").Sound(nil).Duration(winrtnotification.DurationShort)},
		{"unknown sound", New().SoundName("Ping"),
			winrtnotification.New(winrtnotification.PowershellAppID).Title("").Text1("").Text2("").Sound(nil).Duration(winrtnotification.DurationShort)},
		{"all", New().Summary("s").Subtitle("u").Body("b").SoundName("Default").AppID("").Urgency(UrgencyCritical).
			ImagePath(`C:\i.png`).Timeout(TimeoutFromI32(25000)),
			winrtnotification.New("").Title("s").Text1("u").Text2("b").Sound(&winrtnotification.SoundDefault).
				Duration(winrtnotification.DurationLong).Scenario(winrtnotification.ScenarioReminder).Image(`C:\i.png`, "")},
		{"never", New().Timeout(TimeoutFromI32(0)).Urgency(UrgencyLow),
			winrtnotification.New(winrtnotification.PowershellAppID).Title("").Text1("").Text2("").Sound(nil).Duration(winrtnotification.DurationLong)},
		{"short", New().Timeout(TimeoutFromI32(24999)),
			winrtnotification.New(winrtnotification.PowershellAppID).Title("").Text1("").Text2("").Sound(nil).Duration(winrtnotification.DurationShort)},
	} {
		if got := buildToast(c.n); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// The label is what the button shows, the identifier what a click reports. A lone identifier is dropped.
	want := winrtnotification.New("a").AddButton("Yes", "y").AddButton("No", "n")
	if got := addButtons(winrtnotification.New("a"), []string{"y", "Yes", "n", "No", "x"}); !reflect.DeepEqual(got, want) {
		t.Errorf("buttons: %+v, want %+v", got, want)
	}
}

func TestParseTexts(t *testing.T) {
	for s, want := range map[string]Timeout{
		"default":    {Kind: TimeoutDefault},
		"never":      {Kind: TimeoutNever},
		"0":          {Kind: TimeoutMilliseconds},
		"+5":         {Kind: TimeoutMilliseconds, MS: 5},
		"4294967295": {Kind: TimeoutMilliseconds, MS: 4294967295},
	} {
		if got, err := ParseTimeout(s); err != nil || got != want {
			t.Errorf("ParseTimeout(%q) = %+v, %v", s, got, err)
		}
	}
	for s, want := range map[string]string{
		"":           "cannot parse integer from empty string",
		"+":          "invalid digit found in string",
		"-1":         "invalid digit found in string",
		"1_0":        "invalid digit found in string",
		"4294967296": "number too large to fit in target type",
	} {
		if _, err := ParseTimeout(s); err == nil || err.Error() != want {
			t.Errorf("ParseTimeout(%q) error = %v, want %s", s, err, want)
		}
	}
	zero, two := uint64(0), uint64(2)
	if UrgencyFromOption(nil) != UrgencyNormal || UrgencyFromOption(&zero) != UrgencyLow || UrgencyFromOption(&two) != UrgencyCritical {
		t.Error("UrgencyFromOption")
	}
}

func TestBuilderSetsEveryField(t *testing.T) {
	n := New().AppName("a").Icon("i").Reply("r").ID(3).SetActions([]string{"x", "X"}).Action("y", "Y").ImagePath("p").SoundName("s")
	if n.Appname != "a" || n.IconName != "i" || *n.ReplyPlaceholder != "r" || *n.IDVal != 3 || *n.PathToImage != "p" || *n.SoundNameVal != "s" ||
		!reflect.DeepEqual(n.Actions, []string{"x", "X", "y", "Y"}) {
		t.Errorf("%+v", n)
	}
	copied := n.Finalize()
	n.Actions[0] = "changed"
	if copied.Actions[0] != "x" {
		t.Error("Finalize shares the actions")
	}
	if New().Appname != exeName() || New().AutoIcon().IconName != exeName() || exeName() == "" {
		t.Error("the name of the executable")
	}
}
