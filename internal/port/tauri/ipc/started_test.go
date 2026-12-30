// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
)

// repeatView runs commands that end when the test says so, and notes what the page hears in messages.
type repeatView struct {
	protocolTestView
	mu      sync.Mutex
	runs    int
	refuse  bool
	running []func(ProtocolReply)
	heard   []string
}

func (v *repeatView) Dispatch(_ AuthorizedInvoke, done func(ProtocolReply)) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.refuse {
		return false
	}
	v.runs++
	v.running = append(v.running, done)
	return true
}
func (v *repeatView) FormatRaw(id uint32, b string) (string, error) {
	return fmt.Sprintf("%d:%s", id, b), nil
}
func (v *repeatView) Eval(js string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.heard = append(v.heard, js)
	return nil
}

// finish ends the oldest command that runs.
func (v *repeatView) finish(answer string) {
	v.mu.Lock()
	done := v.running[0]
	v.running = v.running[1:]
	v.mu.Unlock()
	done(ProtocolReply{Body: ProtocolBody{Data: []byte(answer)}})
}

func (v *repeatView) expect(t *testing.T, runs int, heard ...string) {
	t.Helper()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.runs != runs || strings.Join(v.heard, "\n") != strings.Join(heard, "\n") {
		t.Fatalf("the command ran %d times and the page heard %q, want %d and %q", v.runs, v.heard, runs, heard)
	}
}

type repeatPage struct {
	t *testing.T
	p Protocol
	v *repeatView
	d *Documents
}

var repeatSender = CommittedSender{Label: "main", URL: "tauri://localhost/", MainFrame: true}

// newRepeatPage has a document that keeps answers for the usual time, or for grace.
func newRepeatPage(t *testing.T, grace ...time.Duration) *repeatPage {
	v := &repeatView{}
	p := Protocol{Authority: testAuthority(t, nil, &acl.Resolved{}), Lookup: func(string) ProtocolView { return v }, InvokeKey: "1234ahdsjkl123"}
	d := p.at(repeatSender)
	r := &repeatPage{t, p, v, d}
	r.calls().grace = append(grace, 0)[0]
	return r
}

// request sends a call to the scheme and returns the status, 0 without an answer.
func (r *repeatPage) request(cmd, document string, callback int) (status uint16) {
	r.t.Helper()
	req := post(r.t, cmd, jsonType, []byte("{}"))
	setHeader(req.Headers, callbackHeader, fmt.Sprint(callback))
	setHeader(req.Headers, DocumentHeader, document)
	r.p.GetOwned()("main", req, func(res http.Response[[]byte]) { status = res.Status.Uint16() })
	return status
}

// message sends a call as the key script does after a request that failed.
func (r *repeatPage) message(cmd, document string, callback int, key ...string) {
	r.t.Helper()
	key = append(key, r.p.InvokeKey)
	req, err := http.BuildRequest(http.NewRequestBuilder().Extension(repeatSender).URI("tauri://localhost/"), fmt.Sprintf(
		`{"__TAURI_DOCUMENT__":%q,"cmd":%q,"callback":%d,"error":2,"payload":{},"options":{"customProtocolIpcBlocked":true},"__TAURI_INVOKE_KEY__":%q}`,
		document, cmd, callback, key[0]))
	if err != nil {
		r.t.Fatal(err)
	}
	r.p.MessageHandler()("main", req)
}

func (r *repeatPage) calls() *startedCalls {
	calls := r.p.startedCalls(r.v, testDocument)
	if calls == nil {
		r.t.Fatal("the document is not live")
	}
	return calls
}

const (
	answerGone   = `2:"the command ran, but its answer was lost and is no longer kept"`
	answerShared = `2:"the command is still running, and another repeat of this call waits for its answer"`
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// The common case: the content policy of the page stops every request, so the messages are all there is.
func TestRepeatOfARequestThatNeverCame(t *testing.T) {
	r := newRepeatPage(t)
	r.message("save", testDocument, 1)
	r.message("save", testDocument, 5)
	r.v.finish(`"a"`)
	r.v.finish(`"b"`)
	r.v.expect(t, 2, `1:"a"`, `5:"b"`)
}

func TestRepeatOfARequestThatWasRefused(t *testing.T) {
	r := newRepeatPage(t)
	if status := r.request("save", strings.Repeat("9", 32), 1); r.v.runs != 0 || status == 200 {
		t.Fatal("an unknown document ran a command")
	}
	// 412: the document is not known.
	other := newRepeatPage(t)
	other.d.Commit(mustURL(t, "tauri://localhost/"))
	other.d.Announce(repeatSender, other.d.Prefix()+strings.Repeat("a", 32)+":"+repeatSender.URL)
	if status := other.request("save", testDocument, 1); status != DocumentRefused.Uint16() {
		t.Fatal(status)
	}
	other.message("save", strings.Repeat("a", 32), 1)
	other.v.finish("1")
	other.v.expect(t, 1, "1:1")

	// Refused after all checks, before the command.
	r.v.refuse = true
	if status := r.request("save", testDocument, 1); status != 403 {
		t.Fatal(status)
	}
	r.v.refuse = false
	r.message("save", testDocument, 1)
	r.v.finish("1")
	r.v.expect(t, 1, "1:1")

	// A command that the page may not call is judged again.
	r.request("plugin:demo%7Cread", testDocument, 3)
	r.message("plugin:demo|read", testDocument, 3)
	r.v.expect(t, 1, "1:1", `2:"Command plugin:demo|read not allowed by ACL"`)
}

func TestRepeatWhileTheCommandRuns(t *testing.T) {
	r := newRepeatPage(t)
	r.request("save", testDocument, 1)
	r.message("save", testDocument, 1)
	r.message("save", testDocument, 1) // the script never does this
	r.v.expect(t, 1, answerShared)
	r.v.finish(`"done"`)
	r.v.expect(t, 1, answerShared, `1:"done"`)
}

func TestRepeatAfterTheEnd(t *testing.T) {
	r := newRepeatPage(t, time.Hour)
	r.request("save", testDocument, 1)
	r.v.finish(`"done"`)
	r.message("save", testDocument, 1)
	r.message("save", testDocument, 1)
	r.v.expect(t, 1, `1:"done"`, `1:"done"`)
	// Another command or callback is another call.
	r.message("load", testDocument, 1)
	r.message("save", testDocument, 3)
	r.v.expect(t, 3, `1:"done"`, `1:"done"`)
	// The checks come first.
	r.message("save", testDocument, 1, "wrong key")
	r.v.expect(t, 3, `1:"done"`, `1:"done"`)
}

func TestRepeatWhoseAnswerIsNoLongerKept(t *testing.T) {
	t.Run("time", func(t *testing.T) {
		r := newRepeatPage(t, 5*time.Millisecond)
		r.request("save", testDocument, 1)
		r.v.finish(`"done"`)
		calls := r.calls()
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			calls.mu.Lock()
			bytes, stopped := calls.bytes, calls.timer == nil
			calls.mu.Unlock()
			if bytes == 0 && stopped {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the answer is still kept")
			}
		}
		r.message("save", testDocument, 1)
		r.v.expect(t, 1, answerGone)
	})
	t.Run("size", func(t *testing.T) {
		r := newRepeatPage(t, time.Hour)
		big := strings.Repeat(" ", maxKeptAnswers-1) + "1"
		r.request("load", testDocument, 1)
		r.request("save", testDocument, 3)
		r.v.finish(big)
		r.v.finish("22")
		r.message("save", testDocument, 3)
		r.v.expect(t, 2, answerGone)
		if n := r.calls().bytes; n != maxKeptAnswers {
			t.Fatal(n)
		}
	})
}

func TestStartedCallsLimit(t *testing.T) {
	s := startedCalls{grace: time.Hour}
	answer := ProtocolReply{Body: ProtocolBody{Data: []byte("1")}}
	long := s.begin(0, "watch")
	for i := range uint32(maxStartedCalls + 10) {
		s.begin(i+1, "save").finish(answer)
		s.begin(1<<31, "same callback").finish(answer)
	}
	if len(s.calls) > maxStartedCalls || len(s.finished) > maxStartedCalls || s.bytes > len(s.finished) {
		t.Fatal(len(s.calls), len(s.finished), s.bytes)
	}
	heard := 0
	hear := func(ProtocolReply) { heard++ }
	if s.again(1, "save", hear) || !s.again(maxStartedCalls+10, "save", hear) || heard != 1 {
		t.Fatal("not the oldest call was pushed out")
	}
	if !s.again(0, "watch", hear) || heard != 1 {
		t.Fatal("a call that runs was pushed out")
	}
	long.finish(answer)
	if heard != 2 {
		t.Fatal("the repeat did not hear the answer")
	}

	full := startedCalls{grace: time.Hour}
	for i := range uint32(maxStartedCalls) {
		full.begin(i, "watch")
	}
	if full.begin(maxStartedCalls, "watch") != nil || len(full.calls) != maxStartedCalls {
		t.Fatal("no limit for calls that run")
	}
}

func TestRepeatFromAnotherDocument(t *testing.T) {
	next := strings.Repeat("b", 32)
	r := newRepeatPage(t, time.Hour)
	r.request("save", testDocument, 1)
	r.request("save", testDocument, 3)
	r.v.finish(`"secret"`)
	r.message("save", testDocument, 3) // waits
	old := r.calls()
	r.d.Commit(mustURL(t, "tauri://localhost/"))
	r.d.Announce(repeatSender, r.d.Prefix()+next+":"+repeatSender.URL)
	if old.calls != nil || old.finished != nil || old.timer != nil || old.bytes != 0 {
		t.Fatal("the end of the document left something")
	}
	r.message("save", next, 1)
	r.message("save", next, 3)
	r.v.expect(t, 4) // its own calls, and nothing of the old one
	r.v.finish(`"late"`)
	r.v.expect(t, 4)
	r.v.finish(`"own"`)
	r.v.expect(t, 4, `1:"own"`)

	// Another web view with the same callback.
	other := newRepeatPage(t)
	other.message("save", testDocument, 1)
	other.v.expect(t, 1)
}

func TestRepeatWaitsWhileTheWebviewCloses(t *testing.T) {
	r := newRepeatPage(t)
	r.request("save", testDocument, 1)
	r.message("save", testDocument, 1)
	var wait sync.WaitGroup
	wait.Go(r.d.Close)
	wait.Go(func() { r.v.finish("1") })
	wait.Wait()
	if r.v.runs != 1 || len(r.v.heard) > 1 {
		t.Fatal(r.v.runs, r.v.heard)
	}

	r = newRepeatPage(t)
	r.request("save", testDocument, 1)
	r.message("save", testDocument, 1)
	calls := r.calls()
	r.d.Close()
	if calls.calls != nil || calls.timer != nil {
		t.Fatal("the end of the web view left something")
	}
	r.v.finish("1")
	r.v.expect(t, 1)
}

// The command ends on one goroutine while the repeat arrives on another.
func TestRepeatMeetsTheAnswer(t *testing.T) {
	for range 200 {
		r := newRepeatPage(t, time.Hour)
		r.request("save", testDocument, 1)
		var wait sync.WaitGroup
		wait.Go(func() { r.v.finish("1") })
		wait.Go(func() { r.message("save", testDocument, 1) })
		wait.Wait()
		r.v.expect(t, 1, "1:1")
	}
}
