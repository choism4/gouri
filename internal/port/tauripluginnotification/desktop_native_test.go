//go:build (darwin && !ios) || windows

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package tauripluginnotification

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/choism4/gouri/internal/port/notifyrust"
)

// fakeShown is a handle whose notification gets the response at once.
type fakeShown struct {
	response notifyrust.NotificationResponse
	calls    []string
}

func (f *fakeShown) Close() { f.calls = append(f.calls, "close") }

func (f *fakeShown) WaitForResponse(handler func(notifyrust.NotificationResponse)) error {
	f.calls = append(f.calls, "wait")
	handler(f.response)
	return nil
}

// fakeShow replaces what shows a notification, and returns what is shown.
func fakeShow(t *testing.T, h *fakeShown, err error) *[]*notifyrust.Notification {
	t.Helper()
	stubApplication(t)
	var shown []*notifyrust.Notification
	real := showNotification
	t.Cleanup(func() { showNotification = real })
	showNotification = func(n *notifyrust.Notification) (shownNotification, error) {
		shown = append(shown, n)
		return h, err
	}
	return &shown
}

// Everything that the builder of upstream gives to notify-rust.
func TestShownNotificationHasTheOptions(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, c := range map[string]struct {
		build func(*NotificationBuilder)
		want  func(*notifyrust.Notification)
	}{
		"nothing": {func(*NotificationBuilder) {}, func(n *notifyrust.Notification) {
			n.IconName = filepath.Base(os.Args[0]) // auto_icon
		}},
		"everything": {func(b *NotificationBuilder) {
			b.Title("the title").Body("the body").Icon("the icon").Sound("the sound").ActionTypeID("type")
		}, func(n *notifyrust.Notification) {
			n.SummaryText, n.BodyText, n.IconName, n.SoundNameVal = "the title", "the body", "the icon", str("the sound")
			n.Actions = []string{"y", "Yes", "n", "No"}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shown := fakeShow(t, &fakeShown{}, nil)
				n := initDesktop(nil)
				_ = n.OnAction(func(*ActionPerformed) {})
				if err := n.RegisterActionTypes([]ActionType{{ID: "type", Actions: []Action{{ID: "y", Title: "Yes"}, {ID: "n", Title: "No"}}}}); err != nil {
					t.Fatal(err)
				}
				b := n.Builder()
				c.build(b)
				if err := b.Show(); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if len(*shown) != 1 {
					t.Fatalf("%d notifications were shown", len(*shown))
				}
				want := notifyrust.New()
				c.want(want)
				if err := configurePlatformNotification(want, "", false); err != nil {
					t.Fatal(err)
				}
				if got := (*shown)[0]; !reflect.DeepEqual(got, want) {
					t.Errorf("shown = %+v\nwant    %+v", got, want)
				}
			})
		})
	}
}

// Somebody has to listen for the plugin to wait. A click is "tap", a button is its identifier, and
// nothing else is reported.
func TestResponseIsReported(t *testing.T) {
	for name, c := range map[string]struct {
		listen   bool
		response notifyrust.NotificationResponse
		showErr  error
		calls    []string
		want     []string
	}{
		"nobody listens": {false, notifyrust.NotificationResponse{Kind: notifyrust.NotificationResponseDefault}, nil, []string{"close"}, nil},
		"click":          {true, notifyrust.NotificationResponse{Kind: notifyrust.NotificationResponseDefault}, nil, []string{"wait"}, []string{"tap"}},
		"button":         {true, notifyrust.NotificationResponse{Kind: notifyrust.NotificationResponseAction, Value: "snooze"}, nil, []string{"wait"}, []string{"snooze"}},
		"closed":         {true, notifyrust.NotificationResponse{Kind: notifyrust.NotificationResponseClosed}, nil, []string{"wait"}, nil},
		"reply":          {true, notifyrust.NotificationResponse{Kind: notifyrust.NotificationResponseReply, Value: "text"}, nil, []string{"wait"}, nil},
		"not shown":      {true, notifyrust.NotificationResponse{}, errors.New("refused"), nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &fakeShown{response: c.response}
				shown := fakeShow(t, h, c.showErr)
				n := initDesktop(nil)
				var seen []*ActionPerformed
				b := n.Builder().ID(7).Title("Standup")
				if c.listen {
					_ = n.OnAction(func(p *ActionPerformed) { seen = append(seen, p) })
				}
				if err := b.Show(); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if len(*shown) != 1 || !reflect.DeepEqual(h.calls, c.calls) {
					t.Errorf("%d shown, then %q, want 1 and %q", len(*shown), h.calls, c.calls)
				}
				var got []string
				for _, p := range seen {
					got = append(got, p.ActionID)
					if p.Notification == nil || p.Notification.ID != 7 || p.Notification.Title == nil || *p.Notification.Title != "Standup" {
						t.Errorf("the notification of the action = %+v", p.Notification)
					}
				}
				if !reflect.DeepEqual(got, c.want) {
					t.Errorf("reported %q, want %q", got, c.want)
				}
			})
		})
	}
}
