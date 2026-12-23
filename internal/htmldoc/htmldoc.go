// Package htmldoc tracks whether the document a webview shows is one the
// application loaded from an HTML string. Such a document has the address
// about:blank, which any page can have, so the address alone says nothing.
package htmldoc

// Tracker follows the navigations of one webview. All methods are called on
// the thread that owns the webview.
type Tracker struct {
	expected int // loads that were announced and have not started
	older    int // those of them announced before load token started
	loading  bool
	token    uint64
	current  bool
}

// Expect announces that the application asked the webview to load an HTML string.
// It can do so again before the webview reports the start of the first load.
func (t *Tracker) Expect() { t.expected++ }

// Failed takes back the last Expect: the webview did not accept the load.
func (t *Tracker) Failed() {
	if t.expected > 0 {
		t.expected--
	}
}

// Cancel forgets the loads that were announced and have not started.
func (t *Tracker) Cancel() { t.expected, t.older = 0, 0 }

// Started records the start of navigation token. blank tells whether it can be
// an announced load, judged by its address.
func (t *Tracker) Started(token uint64, blank bool) {
	if t.expected > 0 && blank {
		t.expected--
		t.older = t.expected
		t.loading, t.token = true, token
		return
	}
	if token == t.token {
		t.loading = false
	}
}

// Committed records that navigation token replaced the document. Loads announced
// before this one started are void then: a webview may drop a replaced load
// without reporting its start.
func (t *Tracker) Committed(token uint64) {
	t.current = t.loading && token == t.token
	if t.current {
		t.expected = max(0, t.expected-t.older)
		t.older = 0
		t.loading = false
	}
}

// Current reports whether the webview shows a document of the application.
func (t *Tracker) Current() bool { return t.current }
