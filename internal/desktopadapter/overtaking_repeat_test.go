package desktopadapter_test

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/http"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

// The requests of two calls arrive before the announcement of their document and wait for it. The first command runs on
// the main thread and turns the event loop, as a dialog does. The page loses both requests meanwhile, for example to a
// navigation that becomes a download, and sends both calls again. The second request is let in only after that.
// Everything but the page runs on one goroutine, like the main thread.
func TestARepeatThatOvertakesItsRequestRunsTheCommandOnce(t *testing.T) {
	p := newLatePage(t)
	cmd := exec.Command("node", "-e", latePageProgram, p.script, lateOrigin+"/page", "", "dialog")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	defer func() { _ = in.Close() }()

	var mu sync.Mutex
	answer := func(a map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		return json.NewEncoder(in).Encode(a)
	}
	type sending struct {
		URL, Body, Result string
		Headers           map[string]string
	}
	lines := bufio.NewScanner(out)
	next := func() (s sending) {
		if !lines.Scan() {
			t.Fatal("the page has ended")
		}
		if err := json.Unmarshal(lines.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	status := map[string]uint16{}
	request := func(s sending, reply func(http.Response[[]byte])) {
		b := http.NewRequestBuilder().URI(s.URL).Method("POST").Header("Origin", lateOrigin)
		for k, v := range s.Headers {
			b = b.Header(k, v)
		}
		r, err := http.BuildRequest(b, []byte(s.Body))
		if err != nil {
			t.Fatal(err)
		}
		scheme, _, _ := strings.Cut(s.URL, ":")
		p.pending.UriSchemeProtocols[scheme]("view", r, reply)
	}

	message := func(s sending) {
		sender := rt.CommittedSender{Label: "view", URL: lateOrigin + "/page", MainFrame: true}
		r, err := http.BuildRequest(http.NewRequestBuilder().URI(sender.URL).Extension(sender), s.Body)
		if err != nil {
			t.Fatal(err)
		}
		p.pending.IpcHandler(rt.DetachedWebview{Label: "view"}, r)
	}

	var messages, direct []sending
	for len(direct) < 2 {
		if s := next(); s.URL == "" {
			messages = append(messages, s)
		} else {
			direct = append(direct, s)
		}
	}
	for _, s := range direct {
		if !strings.Contains(s.URL, "/__ipc__/") {
			t.Fatal("not a direct request:", s.URL)
		}
		request(s, func(r http.Response[[]byte]) { status[s.URL] = r.Status.Uint16() }) // nobody listens any more
	}
	dialogs := 0
	repeatsSent := 0
	type repeatAnswer struct {
		url    string
		status uint16
		body   string
		err    error
	}
	repeatAnswers := make(chan repeatAnswer, len(direct))
	p.bindings.Bind("dialog", func(context.Context, json.RawMessage) (any, error) {
		if dialogs++; dialogs > 1 {
			return nil, nil
		}
		for _, s := range direct {
			if err := answer(map[string]any{"url": s.URL, "lost": true}); err != nil {
				t.Fatal(err)
			}
		}
		for repeatsSent < len(direct) {
			s := next()
			if s.URL == "" {
				message(s) // after a failure the page announces itself once more
				continue
			}
			repeatsSent++
			if !strings.HasPrefix(s.URL, "ipc:") {
				t.Fatalf("not a repeat: %+v", s)
			}
			request(s, func(r http.Response[[]byte]) {
				headers := map[string]string{}
				for _, h := range r.Headers.Iter() {
					headers[h.Name.String()] = string(h.Value.Bytes())
				}
				err := answer(map[string]any{"url": s.URL, "status": r.Status.Uint16(), "body": string(r.Body), "headers": headers})
				repeatAnswers <- repeatAnswer{url: s.URL, status: r.Status.Uint16(), body: string(r.Body), err: err}
			})
		}
		return nil, nil
	})
	if len(messages) == 0 || p.runs != 0 || dialogs != 0 {
		t.Fatal("the requests did not wait for the announcement", len(messages), p.runs, dialogs)
	}
	for _, s := range messages {
		message(s)
	}
	gotReplies := map[string]repeatAnswer{}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for i := 0; i < repeatsSent; i++ {
		select {
		case a := <-repeatAnswers:
			if a.err != nil {
				t.Fatalf("answer to repeat %s: %v", a.url, a.err)
			}
			gotReplies[a.url] = a
		case <-timer.C:
			t.Fatalf("timed out waiting for repeat answers: got %d of %d", i, repeatsSent)
		}
	}
	result := ""
	for result == "" {
		result = next().Result
	}
	if result != "ok 1" || p.runs != 1 || dialogs != 1 {
		t.Fatalf("%s, save ran %d times, dialog %d times", result, p.runs, dialogs)
	}
	if got := status[direct[1].URL]; got != 403 {
		t.Fatal("the overtaken request:", got)
	}
	const wantDialog = `{"id":"req_1","ok":true,"data":null}`
	if a, ok := gotReplies["ipc://localhost/dialog"]; !ok || a.status != 200 || a.body != wantDialog {
		t.Fatalf("dialog repeat: %+v (ok=%v), want 200 %s", a, ok, wantDialog)
	}
}
