// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
)

func value(n int) string { return fmt.Sprintf("%032x", n) }

func mainFrame(address string) CommittedSender {
	return CommittedSender{Label: "main", URL: address, MainFrame: true}
}

func (d *Documents) announce(address string, n int) {
	d.Announce(mainFrame(address), d.Prefix()+value(n)+":"+address)
}

func (d *Documents) commit(t *testing.T, address string) {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	d.Commit(u)
}

// ask gives the sender at once, or "waits".
func (d *Documents) ask(n int) string {
	got := "waits"
	d.Sender(value(n), func(s CommittedSender) { got = s.URL })
	return got
}

// said gives the sender of a message, which must not wait.
func (d *Documents) said(sender CommittedSender, value string) CommittedSender {
	got := CommittedSender{URL: "waits"}
	d.Message(sender, value, func(s CommittedSender) { got = s })
	return got
}

func patience(t *testing.T, d time.Duration) {
	old := documentPatience
	documentPatience = d
	t.Cleanup(func() { documentPatience = old })
}

func TestDocumentsLife(t *testing.T) {
	patience(t, time.Hour)
	const a, b = "tauri://localhost/a", "https://example.org/b"
	d := NewDocuments("main")
	ended := 0
	d.OnEnd(func() { ended++ })
	want := func(when string, n int, sender string) {
		t.Helper()
		if got := d.ask(n); got != sender {
			t.Errorf("%s: value %d belongs to %q, want %q", when, n, got, sender)
		}
	}
	want("before the first document", 1, "waits")
	d.commit(t, a)
	d.announce(a, 1)
	want("live", 1, a)
	d.announce(a, 1)
	want("announced again", 1, a)
	if ended != 2 {
		t.Errorf("%d ends", ended)
	}
	var old CommittedSender
	d.Sender(value(1), func(s CommittedSender) { old = s })
	if !old.MainFrame || old.Label != "main" || !old.IsCurrent() {
		t.Error(old)
	}
	d.commit(t, b)
	want("after the navigation", 1, "")
	if old.IsCurrent() || ended != 3 {
		t.Error("the old document goes on", ended)
	}
	d.announce(a, 1)
	want("late and old", 1, "")
	d.announce(b, 2)
	stale := mainFrame(b)
	stale.IsCurrent = func() bool { return false }
	d.Announce(stale, d.Prefix()+value(20)+":"+b) // must not end the live one
	want("the next document", 2, b)
	want("the old value", 1, "")

	// The system tells about the commit after the document has spoken.
	d.announce(a, 3)
	want("early", 3, a)
	want("replaced", 2, "")
	d.commit(t, a+"#place")
	want("its own commit", 3, a)
	d.commit(t, a)
	want("the next one", 3, "")

	d.announce(a, 4)
	got := []string{}
	d.Sender(value(5), func(s CommittedSender) { got = append(got, s.URL) })
	before := ended
	d.Close()
	d.Close()
	want("closed", 4, "")
	want("closed", 6, "")
	d.announce(a, 7)
	want("closed", 7, "")
	if !slices.Equal(got, []string{""}) || ended != before+1 {
		t.Error("what waited", got, ended-before)
	}
}

// What a system tells, in every order that was found to go wrong. "c" is a commit, "a" an announcement.
func TestDocumentsOrder(t *testing.T) {
	patience(t, time.Hour)
	const a, b, c, other = "https://example.org/a", "https://example.org/b", "https://example.org/c", "https://other.example/"
	type step struct{ kind, page string }
	C, A := func(p string) step { return step{"c", p} }, func(p string) step { return step{"a", p} }
	for name, tc := range map[string]struct {
		steps []step
		want  int // the number of the announcement that is live at the end, or 0
	}{
		"the first document, late":     {[]step{A(a), C(a)}, 1},
		"in order":                     {[]step{C(a), A(a), C(b), A(b)}, 2},
		"the same page again":          {[]step{C(a), A(a), C(a), A(a)}, 2},
		"the same page again, late":    {[]step{A(a), C(a), A(a), C(a)}, 2},
		"the same page is left":        {[]step{C(a), A(a), C(a)}, 0},
		"two quick documents":          {[]step{C(a), A(a), A(b), A(c), C(b), C(c)}, 3},
		"one without the script":       {[]step{C(a), A(a), C(b), A(c), C(c)}, 2},
		"another origin":               {[]step{C(a), A(a), A(b), C(other)}, 0},
		"a commit that never came":     {[]step{C(a), A(a), A(b), C(c)}, 0},
		"it does not come later":       {[]step{C(a), A(a), A(b), C(c), C(b)}, 0},
		"nor after the next one":       {[]step{C(a), A(a), A(b), C(c), A(c), C(b)}, 0},
		"one of two never came":        {[]step{A(a), A(b), C(b), C(a)}, 0},
		"a commit is used once":        {[]step{C(a), A(a), A(a), C(a)}, 2},
		"the next one is not expected": {[]step{A(a), C(a), C(a)}, 0},
	} {
		d := NewDocuments("main")
		n := 0
		for _, s := range tc.steps {
			if s.kind == "c" {
				d.commit(t, s.page)
			} else {
				n++
				d.announce(s.page, n)
			}
		}
		for i := 1; i <= n; i++ {
			if got := d.ask(i) != ""; got != (i == tc.want) {
				t.Errorf("%s: document %d live: %t", name, i, got)
			}
		}
		// Whatever happened, a document that is refused draws a new value and goes on.
		d.announce(c, 99)
		if d.ask(99) != c {
			t.Error(name, "for good")
		}
	}
	d := NewDocuments("main")
	for n := range 100 {
		d.announce(a, n)
	}
	if len(d.owed) != documentsOwed {
		t.Error(len(d.owed), "commits are expected")
	}
}

// Commits and announcements that come while the functions of OnEnd run.
func TestDocumentsMeanwhile(t *testing.T) {
	patience(t, time.Hour)
	const a, b = "https://example.org/a", "https://example.org/b"
	var d *Documents
	var during func()
	fresh := func(f func()) {
		d, during = NewDocuments("main"), f
		d.OnEnd(func() {
			if f := during; f != nil {
				during = nil
				f()
			}
		})
	}
	var got []string
	ask := func(n int) { d.Sender(value(n), func(s CommittedSender) { got = append(got, fmt.Sprint(n, s.URL)) }) }
	for name, tc := range map[string]struct {
		during func()
		want   []string
	}{
		"its request waits":  {func() { ask(1); got = append(got, "end") }, []string{"end", "1" + a, "1" + a}},
		"its own commit":     {func() { d.commit(t, a) }, []string{"1" + a}},
		"another commit":     {func() { ask(1); d.commit(t, b); got = append(got, "end") }, []string{"end", "1", "1"}},
		"the next document":  {func() { ask(1); d.announce(b, 2); ask(1); got = append(got, "end") }, []string{"1", "end", "1", "1", "2" + b}},
		"the webview closes": {func() { ask(1); d.Close(); got = append(got, "end") }, []string{"1", "end", "1"}},
	} {
		got = nil
		fresh(tc.during)
		d.announce(a, 1)
		ask(1)
		if tc.want[len(tc.want)-1] == "2"+b {
			ask(2)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if len(d.waiting) != 0 || d.count != 0 {
			t.Error(name, "leaves", d.waiting, d.count)
		}
	}
}

// A commit is still being handled on another goroutine when its document sends its first requests.
func TestDocumentsWaitForTheEnd(t *testing.T) {
	patience(t, time.Hour)
	const a = "https://example.org/a"
	gtk := CommittedSender{Label: "main", URL: a, FrameUnknown: true, TopFrameOnly: true, IsCurrent: func() bool { return true }}
	for name, sender := range map[string]CommittedSender{"main frame": mainFrame(a), "gtk": gtk} {
		d := NewDocuments("main")
		d.WebKitGTK = sender.FrameUnknown
		inside, on := make(chan bool), make(chan bool)
		first := true
		d.OnEnd(func() {
			if first {
				first = false
				inside <- true
				<-on
			}
		})
		done := make(chan bool)
		go func() { u, _ := url.Parse(a); d.Commit(u); close(done) }()
		<-inside
		d.Announce(sender, d.Prefix()+value(1)+":"+a)
		var got []string
		add := func(by string) func(CommittedSender) {
			return func(s CommittedSender) {
				if s.URL != "" && s.FrameUnknown != sender.FrameUnknown {
					t.Error(name, "a message gets the sender of a request")
				}
				got = append(got, fmt.Sprint(by, " ", s.URL, " ", s.IsCurrent != nil && s.IsCurrent()))
			}
		}
		d.Message(sender, value(1), add("message"))
		for range documentWaiters - 1 {
			d.Sender(value(1), func(CommittedSender) {})
		}
		d.Message(sender, value(1), add("second"))
		if len(got) != 0 {
			t.Errorf("%s: %q before the end", name, got)
		}
		d.Sender(value(1), add("too many"))
		close(on)
		<-done
		if want := []string{"too many  false", "message " + a + " true", "second " + a + " true"}; !slices.Equal(got, want) || d.count != 0 {
			t.Errorf("%s: %q, want %q, %d wait", name, got, want, d.count)
		}
	}
}

func TestDocumentsAnnounce(t *testing.T) {
	patience(t, time.Hour)
	const page = "https://example.org/a?q#h"
	gtk := func(current bool) CommittedSender {
		return CommittedSender{Label: "main", URL: page, FrameUnknown: true, TopFrameOnly: true, IsCurrent: func() bool { return current }}
	}
	change := func(s CommittedSender, f func(*CommittedSender)) CommittedSender { f(&s); return s }
	for name, tc := range map[string]struct {
		sender CommittedSender
		body   string // after the prefix
		want   bool
	}{
		"main frame":            {mainFrame(page), value(1) + ":" + page, true},
		"moved in the page":     {mainFrame(page), value(1) + ":https://example.org/other", true},
		"nobody":                {CommittedSender{}, value(1) + ":" + page, false},
		"subframe":              {change(mainFrame(page), func(s *CommittedSender) { s.MainFrame = false }), value(1) + ":" + page, false},
		"another view":          {change(mainFrame(page), func(s *CommittedSender) { s.Label = "other" }), value(1) + ":" + page, false},
		"old document":          {change(mainFrame(page), func(s *CommittedSender) { s.IsCurrent = func() bool { return false } }), value(1) + ":" + page, false},
		"another origin":        {mainFrame(page), value(1) + ":https://evil.example/a", false},
		"another port":          {mainFrame(page), value(1) + ":https://example.org:444/a", false},
		"no address":            {mainFrame(page), value(1), false},
		"opaque":                {mainFrame("about:blank"), value(1) + ":about:blank", false},
		"short":                 {mainFrame(page), "01:" + page, false},
		"capitals":              {mainFrame(page), strings.Repeat("A", 32) + ":" + page, false},
		"gtk":                   {gtk(true), value(1) + ":" + page, true},
		"gtk, another address":  {gtk(true), value(1) + ":https://example.org/other", false},
		"gtk, old":              {gtk(false), value(1) + ":" + page, false},
		"gtk, script in frames": {change(gtk(true), func(s *CommittedSender) { s.TopFrameOnly = false }), value(1) + ":" + page, false},
		"gtk, no generation":    {change(gtk(true), func(s *CommittedSender) { s.IsCurrent = nil }), value(1) + ":" + page, false},
		"unknown, not on gtk":   {gtk(true), value(1) + ":" + page, false},
		"gtk, both":             {change(gtk(true), func(s *CommittedSender) { s.MainFrame = true }), value(1) + ":" + page, false},
	} {
		d := NewDocuments("main")
		d.WebKitGTK = strings.HasPrefix(name, "gtk")
		if !d.Announce(tc.sender, d.Prefix()+tc.body) {
			t.Error(name, "is not taken for an announcement")
		}
		if got := d.ask(1) == page; got != tc.want {
			t.Errorf("%s: live %t", name, got)
		}
	}
	d, other := NewDocuments("main"), NewDocuments("main")
	if d.Prefix() == other.Prefix() || len(d.Prefix()) != 32 {
		t.Fatal("prefix", d.Prefix())
	}
	if d.Announce(mainFrame(page), other.Prefix()+value(1)+":"+page) || d.Announce(mainFrame(page), "{}") {
		t.Error("the message of somebody else is swallowed")
	}

	d.WebKitGTK = true
	// WebKitGTK: the first value of a commit is the only one, until the next commit.
	generation := 1
	sender := func(g int) CommittedSender {
		return change(gtk(true), func(s *CommittedSender) { s.IsCurrent = func() bool { return generation == g } })
	}
	d.Announce(sender(1), d.Prefix()+value(1)+":"+page)
	d.Announce(sender(1), d.Prefix()+value(2)+":"+page)
	if d.ask(1) != page || d.ask(2) != "waits" {
		t.Error("a second value in one commit")
	}
	generation = 2
	if d.ask(1) != "" {
		t.Error("the value outlives the commit")
	}
	d.Announce(sender(2), d.Prefix()+value(1)+":"+page)
	d.Announce(sender(2), d.Prefix()+value(3)+":"+page)
	if d.ask(1) != "" || d.ask(3) != page {
		t.Error("the next commit")
	}
}

// A request overtakes the announcement.
func TestDocumentsWait(t *testing.T) {
	const page = "tauri://localhost/"
	patience(t, time.Hour)
	d := NewDocuments("main")
	var got []string
	ask := func(n int) {
		d.Sender(value(n), func(s CommittedSender) { got = append(got, fmt.Sprint(n, s.URL)) })
	}
	d.OnEnd(func() { got = append(got, "end") })
	ask(1)
	ask(2)
	ask(1)
	d.commit(t, page) // it may be the commit of the document that asked
	d.announce(page, 1)
	if want := []string{"end", "end", "1" + page, "1" + page}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// There is a limit, and it counts only what waits.
	d = NewDocuments("main")
	got = nil
	for range documentWaiters {
		ask(3)
	}
	ask(4)
	if !slices.Equal(got, []string{"4"}) {
		t.Errorf("%q", got)
	}
	d.announce(page, 3)
	got = nil
	ask(4)
	if len(got) != 0 {
		t.Error("nothing waits any more, and it is refused")
	}

	patience(t, 20*time.Millisecond)
	d = NewDocuments("main")
	answers := make(chan CommittedSender, 3)
	for _, n := range []int{1, 1, 2} {
		d.Sender(value(n), func(s CommittedSender) { answers <- s })
	}
	for range 3 {
		if s := <-answers; s.URL != "" || s.Label != "" {
			t.Error(s)
		}
	}
	if len(d.waiting) != 0 || d.count != 0 {
		t.Error("left", d.waiting, d.count)
	}
}

func TestDocumentsMessages(t *testing.T) {
	patience(t, time.Hour)
	const page = "https://example.org/"
	d := NewDocuments("main")
	// The announcement was lost. The system names the main frame, so the message does the same.
	s := d.said(mainFrame(page), value(1))
	if d.ask(1) != page || s.IsCurrent == nil || !s.IsCurrent() {
		t.Error("a message of the main frame", s)
	}
	d.commit(t, page) // late
	d.commit(t, page)
	if s.IsCurrent() {
		t.Error("the message outlives its document")
	}
	// Old values and strange ones change nothing where the system knows better.
	for _, v := range []string{value(1), "", "x"} {
		if s := d.said(mainFrame(page), v); s.IsCurrent != nil || !s.MainFrame {
			t.Error(v, s)
		}
	}
	if s := d.said(CommittedSender{Label: "main", URL: page}, value(2)); s.MainFrame || d.ask(2) != "waits" {
		t.Error("a subframe announces")
	}
	native := true
	from := mainFrame(page)
	from.IsCurrent = func() bool { return native }
	s = d.said(from, value(3))
	if native = false; s.IsCurrent() {
		t.Error("what the adapter says is lost")
	}
	// On WebKitGTK the value is all there is.
	unknown := CommittedSender{Label: "main", URL: page, FrameUnknown: true, TopFrameOnly: true, IsCurrent: func() bool { return true }}
	d = NewDocuments("main")
	d.WebKitGTK = true
	d.Announce(unknown, d.Prefix()+value(4)+":"+page)
	if s := d.said(unknown, value(4)); !s.FrameUnknown || s.URL != page {
		t.Error(s)
	}
	for _, v := range []string{value(5), ""} {
		if s := d.said(unknown, v); s.Label != "" || s.IsCurrent != nil {
			t.Error("a message without the value", v, s)
		}
	}
}

func TestDocumentsRace(t *testing.T) {
	const page = "tauri://localhost/"
	d := NewDocuments("main")
	var answers atomic.Int32
	var wg sync.WaitGroup
	for n := range 200 {
		for range 4 {
			wg.Go(func() {
				d.Sender(value(n), func(s CommittedSender) {
					answers.Add(1)
					if s.IsCurrent != nil {
						s.IsCurrent()
					}
				})
			})
		}
		wg.Go(func() { d.announce(page, n) })
		if n%5 == 0 {
			wg.Go(func() { u, _ := url.Parse(page); d.Commit(u) })
		}
	}
	wg.Wait()
	d.Close()
	if answers.Load() != 800 {
		t.Errorf("%d answers for 800 questions", answers.Load())
	}
}

// leavingView goes after it was asked for the last time and before the command runs.
type leavingView struct{ *pendingView }

func (v *leavingView) Dispatch(AuthorizedInvoke, func(ProtocolReply)) bool { return false }

// Over the custom scheme: who is refused, that everybody gets an answer, and that nobody else sees the
// value.
func TestSchemeDocument(t *testing.T) {
	patience(t, time.Hour)
	const page = "tauri://localhost/"
	p, v := protocolFixture(t)
	d := NewDocuments("main")
	p.Documents = func(ProtocolView) *Documents { return d }
	send := func(cmd, value, origin string) *http.Response[[]byte] {
		r := post(t, cmd, "", nil)
		r.Headers.RemoveStr(DocumentHeader)
		if value != "" {
			setHeader(r.Headers, "GOURI-document", value)
		}
		setHeader(r.Headers, "Origin", origin)
		r.Extensions.Insert(mainFrame(origin)) // does not count
		out := new(http.Response[[]byte])
		p.Get()("main", r, func(res http.Response[[]byte]) {
			if out.Headers != nil {
				t.Error("two answers")
			}
			*out = res
			if h, _ := res.Headers.GetStr("Access-Control-Allow-Origin"); string(h.Bytes()) != "*" {
				t.Error("the script cannot read the answer and leaves the scheme for good")
			}
			if value != "" && strings.Contains(string(res.Body), value) {
				t.Error("the value is in the answer")
			}
		})
		return out
	}
	// The first call of the application is faster than the announcement.
	early := send("read", value(1), "tauri://localhost")
	if early.Headers != nil || v.calls != 0 {
		t.Fatal("not held back")
	}
	d.commit(t, page)
	d.announce(page, 1)
	if string(early.Body) != "true" || v.calls != 1 {
		t.Fatal("the early call is lost")
	}
	if _, ok := v.last.Headers.GetStr(DocumentHeader); ok || v.last.Headers.Len() == 0 {
		t.Error("the command sees the value")
	}
	// The script sends a request again only if its document is not known.
	for name, tc := range map[string]struct {
		value, origin string
		status        uint16
	}{
		"no value": {"", "tauri://localhost", 412}, "strange value": {"x", "tauri://localhost", 412},
		"another origin": {value(1), "https://example.org", 200}, "opaque origin": {value(1), "data:text/plain,x", 200},
	} {
		for _, cmd := range []string{"read", FetchChannelCommand} {
			res := send(cmd, tc.value, tc.origin)
			if v.calls != 1 || res.Status.Uint16() != tc.status || strings.Contains(string(res.Body), "not allowed by ACL") != (tc.status == 200) {
				t.Errorf("%s, %s: %v %q", name, cmd, res.Status, res.Body)
			}
		}
	}
	if send(FetchChannelCommand, value(1), "tauri://localhost"); v.calls != 2 {
		t.Error("the channel fetch is refused")
	}
	d.commit(t, page)
	if send(FetchChannelCommand, value(1), "tauri://localhost"); v.calls != 2 {
		t.Error("an old document fetches")
	}

	// The document ends while the command runs. The system still gets an answer for its request.
	slow := &pendingView{live: true}
	p.Lookup = func(string) ProtocolView { return slow }
	d.announce(page, 2)
	res := send("read", value(2), "tauri://localhost")
	d.commit(t, page)
	slow.complete(ProtocolReply{Body: ProtocolBody{Data: []byte(`"secret"`)}})
	if res.Status.Uint16() != 403 || strings.Contains(string(res.Body), "secret") {
		t.Errorf("%v %q", res.Status, res.Body)
	}
	// The view goes in the moment in which its document is found.
	d.announce(page, 5)
	p.Lookup = func(string) ProtocolView { return &leavingView{slow} }
	if res = send("read", value(5), "tauri://localhost"); res.Status.Uint16() != 403 {
		t.Errorf("%v %q", res.Status, res.Body)
	}
	p.Lookup = func(string) ProtocolView { return slow }
	d.commit(t, page)
	// It ends while the call waits for its document.
	res = send("read", value(3), "tauri://localhost")
	d.Close()
	if res.Headers == nil || strings.Contains(string(res.Body), "secret") {
		t.Error("no answer")
	}
	// A page without the invoke key cannot fill the places of those that wait.
	d = NewDocuments("main")
	p.InvokeKey = "another"
	send("read", value(4), "tauri://localhost")
	r := post(t, "read", "", nil)
	p.SchemeSender(v, r, func(s CommittedSender) {
		if s.URL != "" {
			t.Error("a sender without the key")
		}
	})
	if _, ok := r.Headers.GetStr(DocumentHeader); ok {
		t.Error("the value stays in the request")
	}
	if d.count != 0 {
		t.Error("somebody without the key waits")
	}
	// Nobody told the protocol how to find the documents.
	p, v = protocolFixture(t)
	p.Documents = nil
	if send("read", testDocument, "tauri://localhost"); v.calls != 0 {
		t.Error("allowed without documents")
	}
}

func TestSchemeSenderEmptyViewLabel(t *testing.T) {
	const page = "tauri://localhost/"
	d := NewDocuments("")
	defer d.Close()
	d.commit(t, page)
	d.Announce(CommittedSender{URL: page, MainFrame: true}, d.Prefix()+value(1)+":"+page)
	var sender CommittedSender
	d.Sender(value(1), func(s CommittedSender) { sender = s })
	if !IsSchemeSender(sender, "") || IsSchemeSender(sender, "main") || IsSchemeSender(CommittedSender{}, "") {
		t.Fatal("scheme sender must match the actual view, including an empty label")
	}
	d.commit(t, "tauri://localhost/next")
	if IsSchemeSender(sender, "") {
		t.Fatal("stale document still accepted")
	}
}
