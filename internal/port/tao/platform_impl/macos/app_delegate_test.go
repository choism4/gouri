// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package macos

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/url"
)

// opened runs a loop, calls the delegate in it and returns the addresses of
// every EventOpened, and what was logged.
//
// A process has one event loop at a time and fakeLoop closes it when its test
// ends, so each call is a test of its own.
func opened(t *testing.T, call func(*EventLoop)) (events [][]*url.URL, log string) {
	t.Helper()
	t.Run("loop", func(t *testing.T) {
		var buf bytes.Buffer
		_, f, l := fakeLoop(t)
		// After fakeLoop: the fake has a log of its own, which it puts back.
		slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
		f.script = func() {
			l.launched()
			call(l)
			l.terminate()
		}
		l.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
			if v, ok := e.(tao.EventOpened); ok {
				events = append(events, v.URLs)
			}
		})
		log = buf.String()
	})
	return events, log
}

// The table is the one of the iOS part: 105 links with the answers of url
// 2.5.9. Both delegate methods get each of them.
func TestOpenedLinks(t *testing.T) {
	data, err := os.ReadFile("../ios/testdata/links.tsv")
	if err != nil {
		t.Fatal(err)
	}
	type link struct{ raw, want, reason string }
	var links []link
	for _, row := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		raw, want, ok := strings.Cut(row, "\t")
		if !ok {
			t.Fatalf("malformed row %q", row)
		}
		if reason, refused := strings.CutPrefix(want, "!"); refused {
			links = append(links, link{raw: raw, reason: reason})
		} else {
			links = append(links, link{raw: raw, want: want})
		}
	}
	if len(links) != 105 {
		t.Fatalf("%d links, want 105", len(links))
	}

	// openURLs: one event for the whole list, without the refused ones, and
	// nothing in the log.
	var raws, want []string
	for _, k := range links {
		raws = append(raws, k.raw)
		if k.reason == "" {
			want = append(want, k.want)
		}
	}
	if len(want) == len(links) {
		t.Fatal("the table has no malformed link")
	}
	events, log := opened(t, func(l *EventLoop) { l.openURLs(raws) })
	if len(events) != 1 || len(events[0]) != len(want) || log != "" {
		t.Fatalf("%d events, log %q", len(events), log)
	}
	for i, u := range events[0] {
		if u.String() != want[i] {
			t.Errorf("openURLs gave %q, want %q", u, want[i])
		}
	}

	// continueActivity: an event and true, or the reason in the log and false.
	for _, k := range links {
		var handled bool
		events, log := opened(t, func(l *EventLoop) { handled = l.continueActivity(k.raw) })
		if k.reason != "" {
			if handled || len(events) != 0 || !strings.Contains(log, "failed to parse url "+k.reason) {
				t.Errorf("%q: handled %v, %d events, log %q", k.raw, handled, len(events), log)
			}
			continue
		}
		if !handled || len(events) != 1 || len(events[0]) != 1 || events[0][0].String() != k.want || log != "" {
			t.Errorf("%q: handled %v, events %v, log %q", k.raw, handled, events, log)
		}
	}
}

// Upstream sends the event also when no address is left.
func TestOpenedNothingLeft(t *testing.T) {
	events, log := opened(t, func(l *EventLoop) { l.openURLs([]string{"%", "myapp://host:99999/"}) })
	if len(events) != 1 || len(events[0]) != 0 || log != "" {
		t.Fatal(events, log)
	}
}

// An empty query or fragment is not the same as none.
func TestOpenedComponents(t *testing.T) {
	events, _ := opened(t, func(l *EventLoop) {
		l.openURLs([]string{"myapp://auth?code=1#", "https://example.org/x#"})
	})
	if len(events) != 1 || len(events[0]) != 2 {
		t.Fatal(events)
	}
	for i, want := range []struct {
		text, host, path, query string
		hasQuery                bool
	}{
		{"myapp://auth?code=1#", "auth", "", "code=1", true},
		{"https://example.org/x#", "example.org", "/x", "", false},
	} {
		u := events[0][i]
		q, hasQuery := u.Query()
		f, hasFragment := u.Fragment()
		if u.String() != want.text || u.HostStr() != want.host || u.Path() != want.path || q != want.query || hasQuery != want.hasQuery || f != "" || !hasFragment {
			t.Errorf("lost components of %s", want.text)
		}
	}
}

func TestShouldTerminate(t *testing.T) {
	var l EventLoop
	l.loopState = &loopState{}
	if !l.shouldTerminate() {
		t.Error("nobody is asked, and the process does not end")
	}
	answer := false
	l.SetShouldTerminate(func() bool { return answer })
	if l.shouldTerminate() {
		t.Error("the answer no ends the process")
	}
	answer = true
	if !l.shouldTerminate() {
		t.Error("the answer yes does not end the process")
	}
}
