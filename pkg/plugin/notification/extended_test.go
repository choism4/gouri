package notification

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type recordingBackend struct {
	mu   sync.Mutex
	sent []NotificationOptions
}

func (b *recordingBackend) Notify(_ context.Context, opts NotificationOptions) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sent = append(b.sent, opts)
	return nil
}
func (b *recordingBackend) IsPermissionGranted(context.Context) (bool, error) { return true, nil }
func (b *recordingBackend) RequestPermission(context.Context) (PermissionState, error) {
	return PermissionGranted, nil
}
func (b *recordingBackend) titles() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, o := range b.sent {
		out = append(out, o.Title)
	}
	return out
}

type fakeTimer struct {
	at      time.Time
	f       func()
	stopped bool
}

func (t *fakeTimer) Stop() bool { was := !t.stopped; t.stopped = true; return was }

// fakeClock drives the scheduler: advance runs the timers that are due.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *fakeClock) AfterFunc(d time.Duration, f func()) timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
	for {
		c.mu.Lock()
		var due *fakeTimer
		for _, t := range c.timers {
			if !t.stopped && !t.at.After(c.now) && (due == nil || t.at.Before(due.at)) {
				due = t
			}
		}
		if due != nil {
			due.stopped = true
		}
		c.mu.Unlock()
		if due == nil {
			return
		}
		due.f()
	}
}

func (c *fakeClock) live() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped {
			n++
		}
	}
	return n
}

type harness struct {
	t       *testing.T
	p       *Plugin
	r       *ipc.Router
	backend *recordingBackend
	clock   *fakeClock
	mu      sync.Mutex
	evals   map[string][]string // window label -> evaluated JS
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, backend: &recordingBackend{}, evals: map[string][]string{}}
	h.clock = &fakeClock{now: time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)}
	h.p = New(WithBackend(h.backend), WithWindowEval(func(label, js string) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		if label == "gone" {
			return context.Canceled
		}
		h.evals[label] = append(h.evals[label], js)
		return nil
	}))
	h.p.now = h.clock.Now
	h.p.afterFunc = h.clock.AfterFunc
	h.r = ipc.NewRouter()
	if err := h.p.RegisterOnRouter(h.r); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.p.Close() })
	return h
}

func (h *harness) callFrom(window, cmd, args string) core.InvokeResponse {
	h.t.Helper()
	ctx := ipc.WithNativeWindowLabel(context.Background(), window)
	return h.r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd, Args: json.RawMessage(args)})
}

func (h *harness) call(cmd, args string) json.RawMessage {
	h.t.Helper()
	resp := h.callFrom("main", cmd, args)
	if !resp.OK {
		h.t.Fatalf("%s %s: %s", cmd, args, resp.Error)
	}
	b, _ := json.Marshal(resp.Data)
	return b
}

var messageRe = regexp.MustCompile(`t\.runCallback\((\d+),\{message:(.*),index:\d+\}\);`)

// messages returns the payloads delivered to channel id in window.
func (h *harness) messages(window string, id int) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, js := range h.evals[window] {
		m := messageRe.FindStringSubmatch(js)
		if m != nil && m[1] == itoa(id) {
			out = append(out, m[2])
		}
	}
	return out
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestScheduledNotificationsArePendingUntilDue(t *testing.T) {
	h := newHarness(t)
	h.call(CmdRegisterListener, `{"event":"notification","handler":"__CHANNEL__:7"}`)
	h.call(CmdNotify, `{"id":1,"title":"later","body":"b","schedule":{"at":{"date":"2030-01-01T12:10:00.000Z","repeating":false,"allowWhileIdle":false}},"extra":{"k":1}}`)
	h.call(CmdNotify, `{"id":2,"title":"tick","schedule":{"every":{"interval":"minute","count":5,"allowWhileIdle":false}}}`)

	if got := h.backend.titles(); len(got) != 0 {
		t.Fatalf("shown before due: %v", got)
	}
	var pending []PendingNotification
	_ = json.Unmarshal(h.call(CmdGetPending, `{}`), &pending)
	if len(pending) != 2 || pending[0].ID != 1 || pending[0].Title != "later" || pending[0].Body != "b" ||
		!strings.Contains(string(pending[0].Schedule), `"2030-01-01T12:10:00.000Z"`) || pending[1].ID != 2 {
		t.Fatalf("pending = %+v", pending)
	}

	h.clock.advance(5 * time.Minute)
	h.clock.advance(5 * time.Minute)
	if got := strings.Join(h.backend.titles(), ","); got != "tick,later,tick" && got != "tick,tick,later" {
		t.Fatalf("shown = %s", got)
	}
	_ = json.Unmarshal(h.call(CmdGetPending, `{}`), &pending)
	if len(pending) != 1 || pending[0].ID != 2 {
		t.Fatalf("pending after the one-shot fired = %+v", pending)
	}
	// Delivered notifications reach onNotificationReceived with their options.
	msgs := h.messages("main", 7)
	if len(msgs) != 3 || !strings.Contains(strings.Join(msgs, ""), `"extra":{"k":1}`) {
		t.Fatalf("notification events = %v", msgs)
	}

	// cancel([2]) stops the repeating one; cancelAll() (no list) the rest.
	h.call(CmdCancel, `{"notifications":[2]}`)
	h.clock.advance(time.Hour)
	if n := len(h.backend.titles()); n != 3 {
		t.Fatalf("cancelled notification still fires: %d shown", n)
	}
	h.call(CmdNotify, `{"id":3,"title":"x","schedule":{"every":{"interval":"hour","count":1,"allowWhileIdle":false}}}`)
	h.call(CmdCancel, `{}`)
	if string(h.call(CmdGetPending, `{}`)) != `[]` || h.clock.live() != 0 {
		t.Fatalf("cancelAll left pending notifications or timers")
	}
}

func TestScheduleRejectsPastDatesAndReplacesSameID(t *testing.T) {
	h := newHarness(t)
	resp := h.callFrom("main", CmdNotify, `{"title":"x","schedule":{"at":{"date":"2029-01-01T00:00:00.000Z","repeating":false,"allowWhileIdle":false}}}`)
	if resp.OK || !strings.Contains(resp.Error, "past") {
		t.Fatalf("past schedule: %+v", resp)
	}
	h.call(CmdNotify, `{"id":5,"title":"first","schedule":{"every":{"interval":"minute","count":1,"allowWhileIdle":false}}}`)
	h.call(CmdNotify, `{"id":5,"title":"second","schedule":{"every":{"interval":"minute","count":2,"allowWhileIdle":false}}}`)
	h.clock.advance(2 * time.Minute)
	if got := h.backend.titles(); len(got) != 1 || got[0] != "second" {
		t.Fatalf("replaced schedule fired %v", got)
	}
}

func TestMissedOccurrencesAreSkippedAfterSleep(t *testing.T) {
	h := newHarness(t)
	h.call(CmdNotify, `{"id":1,"title":"x","schedule":{"every":{"interval":"minute","count":1,"allowWhileIdle":false}}}`)
	// The machine sleeps for an hour: the timer fires late, once.
	h.clock.mu.Lock()
	h.clock.now = h.clock.now.Add(time.Hour)
	h.clock.mu.Unlock()
	h.clock.advance(0)
	if n := len(h.backend.titles()); n != 1 {
		t.Fatalf("shown %d times after a sleep, want 1", n)
	}
	var pending []struct{ ID int }
	_ = json.Unmarshal(h.call(CmdGetPending, `{}`), &pending)
	if len(pending) != 1 {
		t.Fatalf("pending = %v", pending)
	}
}

func TestActiveNotificationsAndRemoveActive(t *testing.T) {
	h := newHarness(t)
	h.call(CmdNotify, `{"id":1,"title":"a","body":"x","group":"g","actionTypeId":"t","extra":{"n":1}}`)
	h.call(CmdNotify, `{"options":{"id":2,"title":"b"}}`)
	h.call(CmdNotify, `{"id":3,"title":"c"}`)
	var active []map[string]any
	_ = json.Unmarshal(h.call(CmdGetActive, `{}`), &active)
	if len(active) != 3 {
		t.Fatalf("active = %v", active)
	}
	first, _ := json.Marshal(active[0])
	for _, want := range []string{`"id":1`, `"title":"a"`, `"body":"x"`, `"group":"g"`, `"actionTypeId":"t"`, `"extra":{"n":1}`, `"groupSummary":false`, `"data":{}`, `"attachments":[]`} {
		if !strings.Contains(string(first), want) {
			t.Fatalf("active[0] = %s, missing %s", first, want)
		}
	}
	h.call(CmdRemoveActive, `{"notifications":[{"id":1},{"id":3}]}`)
	_ = json.Unmarshal(h.call(CmdGetActive, `{}`), &active)
	if len(active) != 1 || active[0]["id"].(float64) != 2 {
		t.Fatalf("after removeActive: %v", active)
	}
	h.call(CmdRemoveActive, `{}`)
	if got := string(h.call(CmdGetActive, `{}`)); got != `[]` {
		t.Fatalf("after removeAllActive: %s", got)
	}
	// An id without one is assigned, positive.
	h.call(CmdNotify, `{"title":"auto"}`)
	_ = json.Unmarshal(h.call(CmdGetActive, `{}`), &active)
	if len(active) != 1 || active[0]["id"].(float64) <= 0 {
		t.Fatalf("auto id: %v", active)
	}
}

func TestActiveListIsBounded(t *testing.T) {
	h := newHarness(t)
	for i := 1; i <= maxActive+10; i++ {
		h.call(CmdNotify, `{"id":`+itoa(i)+`,"title":"t"}`)
	}
	var active []struct{ ID int }
	_ = json.Unmarshal(h.call(CmdGetActive, `{}`), &active)
	if len(active) != maxActive || active[0].ID != 11 {
		t.Fatalf("active has %d entries starting at %d", len(active), active[0].ID)
	}
}

func TestChannelsAreKept(t *testing.T) {
	h := newHarness(t)
	h.call(CmdCreateChannel, `{"id":"b","name":"B","importance":4,"visibility":1,"vibration":true}`)
	h.call(CmdCreateChannel, `{"id":"a","name":"A"}`)
	h.call(CmdCreateChannel, `{"id":"a","name":"A2","description":"d"}`)
	if got := string(h.call(CmdListChannels, `{}`)); got != `[{"id":"a","name":"A2","description":"d"},{"id":"b","name":"B","importance":4,"visibility":1,"vibration":true}]` {
		t.Fatalf("channels = %s", got)
	}
	h.call(CmdDeleteChannel, `{"id":"b"}`)
	if got := string(h.call(CmdListChannels, `{}`)); got != `[{"id":"a","name":"A2","description":"d"}]` {
		t.Fatalf("after delete: %s", got)
	}
	if resp := h.callFrom("main", CmdCreateChannel, `{"id":"x"}`); resp.OK {
		t.Fatal("channel without a name accepted")
	}
}

func TestActionTypesAndActionListeners(t *testing.T) {
	h := newHarness(t)
	h.call(CmdRegisterActionTypes, `{"types":[{"id":"chat","actions":[{"id":"reply","title":"Reply","input":true}]}]}`)
	types := h.p.ActionTypes()
	if len(types) != 1 || len(types["chat"].Actions) != 1 {
		t.Fatalf("action types = %+v", types)
	}
	if resp := h.callFrom("main", CmdRegisterActionTypes, `{"types":[{"actions":[]}]}`); resp.OK {
		t.Fatal("action type without id accepted")
	}

	h.call(CmdRegisterListener, `{"event":"actionPerformed","handler":"__CHANNEL__:3"}`)
	if resp := h.callFrom("other", CmdRegisterListener, `{"event":"actionPerformed","handler":"__CHANNEL__:3"}`); !resp.OK {
		t.Fatal(resp.Error)
	}
	h.call(CmdNotify, `{"id":9,"title":"hi","actionTypeId":"chat"}`)
	text := "yo"
	h.p.PerformAction("reply", 9, &text)
	h.p.PerformAction("tap", 404, nil)

	got := h.messages("main", 3)
	if len(got) != 2 ||
		!strings.Contains(got[0], `"actionId":"reply","inputValue":"yo","notification":{`) || !strings.Contains(got[0], `"id":9`) ||
		got[1] != `{"actionId":"tap","inputValue":null,"notification":null}` {
		t.Fatalf("main got %v", got)
	}
	if n := len(h.messages("other", 3)); n != 2 {
		t.Fatalf("other window got %d events", n)
	}

	// remove_listener only removes the caller's listener: channel ids are per webview.
	h.call(CmdRemoveListener, `{"event":"actionPerformed","channelId":3}`)
	h.p.PerformAction("tap", 9, nil)
	if len(h.messages("main", 3)) != 2 || len(h.messages("other", 3)) != 3 {
		t.Fatalf("remove_listener: main %d, other %d", len(h.messages("main", 3)), len(h.messages("other", 3)))
	}
	h.p.RemoveWindowListeners("other")
	h.p.PerformAction("tap", 9, nil)
	if len(h.messages("other", 3)) != 3 {
		t.Fatal("listener of a reset window still called")
	}
}

func TestUnreachableListenerIsDropped(t *testing.T) {
	h := newHarness(t)
	if resp := h.callFrom("gone", CmdRegisterListener, `{"event":"notification","handler":"__CHANNEL__:1"}`); !resp.OK {
		t.Fatal(resp.Error)
	}
	h.call(CmdNotify, `{"id":1,"title":"a"}`)
	h.p.st.mu.Lock()
	n := len(h.p.st.listeners)
	h.p.st.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d listeners left", n)
	}
}

func TestRegisterListenerNeedsSender(t *testing.T) {
	p := New(WithBackend(&recordingBackend{}))
	r := ipc.NewRouter()
	_ = p.RegisterOnRouter(r)
	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: CmdRegisterListener, Args: json.RawMessage(`{"event":"notification","handler":"__CHANNEL__:1"}`)})
	if resp.OK || !strings.Contains(resp.Error, "channel sender") {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestCloseStopsScheduledNotifications(t *testing.T) {
	h := newHarness(t)
	h.call(CmdNotify, `{"id":1,"title":"x","schedule":{"every":{"interval":"second","count":1,"allowWhileIdle":false}}}`)
	_ = h.p.Close()
	h.clock.advance(time.Minute)
	if n := len(h.backend.titles()); n != 0 || h.clock.live() != 0 {
		t.Fatalf("fired %d times after Close; %d timers live", n, h.clock.live())
	}
	if resp := h.callFrom("main", CmdNotify, `{"id":2,"title":"x","schedule":{"every":{"interval":"second","count":1,"allowWhileIdle":false}}}`); resp.OK {
		t.Fatal("scheduled after Close")
	}
}

// The real timer path: a schedule a second away fires on its own.
func TestScheduleFiresWithRealTimers(t *testing.T) {
	backend := &recordingBackend{}
	p := New(WithBackend(backend))
	r := ipc.NewRouter()
	_ = p.RegisterOnRouter(r)
	defer p.Close()
	at := time.Now().Add(1100 * time.Millisecond).UTC().Format("2006-01-02T15:04:05.000Z")
	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: CmdNotify, Args: json.RawMessage(`{"id":1,"title":"real","schedule":{"at":{"date":"` + at + `","repeating":false,"allowWhileIdle":false}}}`)})
	if !resp.OK {
		t.Fatal(resp.Error)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(backend.titles()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := backend.titles(); len(got) != 1 || got[0] != "real" {
		t.Fatalf("shown = %v", got)
	}
}
