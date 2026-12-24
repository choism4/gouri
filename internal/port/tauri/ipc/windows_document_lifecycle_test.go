// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"testing"

	"github.com/choism4/gouri/internal/port/url"
)

func TestWindowsDocumentSenderLifecycle(t *testing.T) {
	parse := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	t.Run("old document after cross-origin navigation", func(t *testing.T) {
		d := NewDocuments("main")
		originA := "http://app.localhost/"
		originB := "http://other.example/"
		d.Commit(parse(originA))
		oldDoc := value(1)
		if !d.Announce(CommittedSender{Label: "main", URL: originA, MainFrame: true}, d.Prefix()+oldDoc+":"+originA) {
			t.Fatal("announce failed")
		}
		var live CommittedSender
		d.Sender(oldDoc, func(s CommittedSender) { live = s })
		if live.URL != originA || live.IsCurrent == nil || !live.IsCurrent() {
			t.Fatalf("expected live sender for originA, got %+v", live)
		}

		// Navigate to another origin: old document loses access immediately.
		d.Commit(parse(originB))
		if live.IsCurrent() {
			t.Fatal("old document stayed current after cross-origin navigation")
		}
		var afterNav CommittedSender
		d.Sender(oldDoc, func(s CommittedSender) { afterNav = s })
		if afterNav.URL != "" {
			t.Fatalf("old document still resolved after navigation: %+v", afterNav)
		}
		// On a system that attests the frame, a message carrying oldDoc is judged
		// strictly as its OS-attested originB (never originA), and oldDoc cannot
		// re-announce originA or gain scheme access.
		var msgAfterNav CommittedSender
		d.Message(CommittedSender{Label: "main", URL: originB, MainFrame: true}, oldDoc, func(s CommittedSender) { msgAfterNav = s })
		if msgAfterNav.URL != originB || msgAfterNav.IsCurrent != nil {
			t.Fatalf("old document message was not downgraded to originB without live IsCurrent: %+v", msgAfterNav)
		}
		var stillGone CommittedSender
		d.Sender(oldDoc, func(s CommittedSender) { stillGone = s })
		if stillGone.URL != "" {
			t.Fatalf("oldDoc re-gained scheme access after navigation: %+v", stillGone)
		}
	})

	t.Run("reload invalidates old document", func(t *testing.T) {
		d := NewDocuments("main")
		page := "http://app.localhost/"
		d.Commit(parse(page))
		first, second := value(10), value(11)
		d.Announce(CommittedSender{Label: "main", URL: page, MainFrame: true}, d.Prefix()+first+":"+page)
		var s1 CommittedSender
		d.Sender(first, func(s CommittedSender) { s1 = s })
		if !s1.IsCurrent() {
			t.Fatal("first document should be current")
		}
		d.Commit(parse(page))
		if s1.IsCurrent() {
			t.Fatal("first document remained current after reload")
		}
		d.Announce(CommittedSender{Label: "main", URL: page, MainFrame: true}, d.Prefix()+second+":"+page)
		var s2 CommittedSender
		d.Sender(second, func(s CommittedSender) { s2 = s })
		if s2.URL != page || !s2.IsCurrent() {
			t.Fatalf("second document after reload failed: %+v", s2)
		}
	})

	t.Run("two windows cannot exchange labels", func(t *testing.T) {
		dMain, dSecond := NewDocuments("main"), NewDocuments("second")
		page := "http://app.localhost/"
		doc := value(20)
		dMain.Announce(CommittedSender{Label: "main", URL: page, MainFrame: true}, dMain.Prefix()+doc+":"+page)
		var wrongLabel CommittedSender
		dSecond.Announce(CommittedSender{Label: "main", URL: page, MainFrame: true}, dSecond.Prefix()+doc+":"+page)
		dSecond.Sender(doc, func(s CommittedSender) { wrongLabel = s })
		if wrongLabel.URL != "" {
			t.Fatalf("second window accepted main window sender: %+v", wrongLabel)
		}
	})

	t.Run("late reply after window close", func(t *testing.T) {
		d := NewDocuments("main")
		page := "http://app.localhost/"
		doc := value(30)
		ended := 0
		d.OnEnd(func() { ended++ })
		d.Announce(CommittedSender{Label: "main", URL: page, MainFrame: true}, d.Prefix()+doc+":"+page)
		var live CommittedSender
		d.Sender(doc, func(s CommittedSender) { live = s })
		if !live.IsCurrent() {
			t.Fatal("expected live sender before close")
		}
		d.Close()
		if live.IsCurrent() {
			t.Fatal("sender remained current after close")
		}
		if ended == 0 {
			t.Fatal("expected OnEnd called on close")
		}
		var afterClose CommittedSender
		d.Sender(doc, func(s CommittedSender) { afterClose = s })
		if afterClose.URL != "" {
			t.Fatalf("sender resolved after close: %+v", afterClose)
		}
	})
}
