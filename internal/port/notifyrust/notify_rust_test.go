// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package notifyrust

import (
	"testing"
	"time"
)

func TestCloseReasonFromU32(t *testing.T) {
	if r, _ := CloseReasonFromU32(1); r != CloseReasonExpired {
		t.Fatalf("got %v", r)
	}
	if r, _ := CloseReasonFromU32(2); r != CloseReasonDismissed {
		t.Fatalf("got %v", r)
	}
	if r, _ := CloseReasonFromU32(3); r != CloseReasonCloseAction {
		t.Fatalf("got %v", r)
	}
	if r, o := CloseReasonFromU32(99); r != CloseReasonOther || o != 99 {
		t.Fatalf("got %v %d", r, o)
	}
}

func TestNotificationResponseDefault(t *testing.T) {
	if !(NotificationResponse{Kind: NotificationResponseDefault}).IsDefaultAction() {
		t.Fatal("expected default action")
	}
	if (NotificationResponse{Kind: NotificationResponseAction, Value: "x"}).IsDefaultAction() {
		t.Fatal("unexpected default action")
	}
}

func TestTimeoutConversions(t *testing.T) {
	if got := TimeoutFromI32(234); got.Kind != TimeoutMilliseconds || got.MS != 234 {
		t.Fatalf("got %+v", got)
	}
	if got := TimeoutFromI32(-234); got.Kind != TimeoutDefault || got.Int32() != -1 {
		t.Fatalf("got %+v", got)
	}
	if got := TimeoutFromI32(0); got.Kind != TimeoutNever || got.Int32() != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := TimeoutFromDuration(5 * time.Second); got.MS != 5000 || got.Int32() != 5000 {
		t.Fatalf("got %+v", got)
	}
	if got, err := ParseTimeout("never"); err != nil || got.Kind != TimeoutNever {
		t.Fatalf("got %+v %v", got, err)
	}
	if got, err := ParseTimeout("default"); err != nil || got.Kind != TimeoutDefault {
		t.Fatalf("got %+v %v", got, err)
	}
	if got, err := ParseTimeout("42"); err != nil || got.MS != 42 {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := ParseTimeout("bad"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestUrgencyParsing(t *testing.T) {
	if u, err := ParseUrgency("LOW"); err != nil || u != UrgencyLow {
		t.Fatalf("got %v %v", u, err)
	}
	if u, err := ParseUrgency("medium"); err != nil || u != UrgencyNormal {
		t.Fatalf("got %v %v", u, err)
	}
	if u, err := ParseUrgency("critical"); err != nil || u != UrgencyCritical {
		t.Fatalf("got %v %v", u, err)
	}
	if _, err := ParseUrgency("bogus"); err == nil {
		t.Fatal("expected error for bogus urgency")
	}
	if UrgencyFromU64(0) != UrgencyLow || UrgencyFromU64(1) != UrgencyNormal || UrgencyFromU64(5) != UrgencyCritical {
		t.Fatal("UrgencyFromU64 mismatch")
	}
}

func TestNotificationBuilder(t *testing.T) {
	n := New().
		AppName("demo").
		Summary("Title").
		Subtitle("Sub").
		Body("Body").
		Icon("icon.png").
		SoundName("default").
		ImagePath("/tmp/x.png").
		Action("yes", "Yes").
		AppID("com.example.app").
		Timeout(TimeoutFromI32(1000)).
		Urgency(UrgencyCritical)
	cp := n.Finalize()
	cp.Actions[0] = "changed"
	if n.Actions[0] != "yes" {
		t.Fatal("Finalize did not copy actions slice")
	}
	if n.AutoIcon().IconName == "" && n.Appname != "" {
		t.Fatal("AutoIcon cleared icon unexpectedly")
	}
}
