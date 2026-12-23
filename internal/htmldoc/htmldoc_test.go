package htmldoc

import "testing"

func TestOnlyTheAnnouncedLoadIsOwn(t *testing.T) {
	var tr Tracker
	tr.Started(1, true)
	tr.Committed(1)
	if tr.Current() {
		t.Fatal("a blank page nobody announced counts as own")
	}

	tr.Expect()
	if tr.Started(2, true); tr.Current() {
		t.Fatal("the old document became own before the new one replaced it")
	}
	tr.Committed(2)
	if !tr.Current() {
		t.Fatal("the announced document is not own")
	}

	tr.Started(3, false)
	if !tr.Current() {
		t.Fatal("the document lost its state before it was replaced")
	}
	tr.Committed(3)
	if tr.Current() {
		t.Fatal("the next page inherited the state")
	}
}

func TestSupersededLoadIsNotOwn(t *testing.T) {
	// WebKitGTK has no navigation id: every navigation has token 0.
	var tr Tracker
	tr.Expect()
	tr.Started(0, true)
	tr.Started(0, false)
	tr.Committed(0)
	if tr.Current() {
		t.Fatal("a navigation that replaced the announced load counts as own")
	}

	tr.Expect()
	tr.Started(7, false)
	tr.Committed(7)
	if tr.Current() {
		t.Fatal("a page with an address took the announced load")
	}
	tr.Cancel()
	tr.Started(8, true)
	tr.Committed(8)
	if tr.Current() {
		t.Fatal("a cancelled load still counts")
	}
}

func TestOtherCommitKeepsThePendingLoad(t *testing.T) {
	var tr Tracker
	tr.Expect()
	tr.Started(5, true)
	tr.Committed(4)
	if tr.Current() {
		t.Fatal("another page counts as own")
	}
	tr.Committed(5)
	if !tr.Current() {
		t.Fatal("the announced document is not own after another page")
	}
}
