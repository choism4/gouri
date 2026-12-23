// Package htmldoc tracks whether the document a webview shows is one the
// application loaded from an HTML string. Such a document has the address
// about:blank, which any page can have, so the address alone says nothing.
package htmldoc

// Tracker follows the navigations of one webview. All methods are called on
// the thread that owns the webview.
type Tracker struct {
	expected bool
	loading  bool
	token    uint64
	current  bool
}

// Expect announces that the application asked the webview to load an HTML string.
func (t *Tracker) Expect() { t.expected = true }

// Cancel forgets a load that was announced and has not started.
func (t *Tracker) Cancel() { t.expected = false }

// Started records the start of navigation token. blank tells whether it can be
// the announced load, judged by its address.
func (t *Tracker) Started(token uint64, blank bool) {
	if t.expected && blank {
		t.expected, t.loading, t.token = false, true, token
		return
	}
	if token == t.token {
		t.loading = false
	}
}

// Committed records that navigation token replaced the document.
func (t *Tracker) Committed(token uint64) {
	t.current = t.loading && token == t.token
	if t.current {
		t.loading = false
	}
}

// Current reports whether the webview shows a document of the application.
func (t *Tracker) Current() bool { return t.current }
