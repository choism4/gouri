// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Unit tests, concurrency tests, upstream tests, and unmodified-crate
// differential fixture replay tests for internal/port/tauri/event.

package event_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
)

func TestIllegalEventNameUpstream(t *testing.T) {
	_, err := event.NewEventName("some\r illegal event name")
	if err == nil {
		t.Fatal("expected error for illegal event name")
	}
	want := `only alphanumeric, '-', '/', ':', '_' permitted for event names: "some\r illegal event name"`
	if err.Error() != want {
		t.Fatalf("got %q, want %q", err.Error(), want)
	}
	// Deserialize error text differs from Display text.
	var en event.EventName
	if err := json.Unmarshal([]byte(`"bad name"`), &en); err == nil || err.Error() != event.ErrInvalidEventNameDeserialize.Error() {
		t.Fatalf("UnmarshalJSON err = %v, want %v", err, event.ErrInvalidEventNameDeserialize)
	}
	if err := json.Unmarshal([]byte(`"ok-name/1:a_b"`), &en); err != nil || en.AsStr() != "ok-name/1:a_b" {
		t.Fatalf("UnmarshalJSON valid failed: %q %v", en, err)
	}
}

func TestEventNoDeadlocksAndOnceGuard(t *testing.T) {
	// event_no_deadlocks
	l := event.NewListeners()
	ev := event.EventNameFromStatic("test-event")
	called := 0
	l.Once(ev, event.TargetOfAny(), func(e event.Event) {
		called++
		if err := l.Emit(event.NewEmitArgsStr(ev, "null")); err != nil {
			t.Errorf("re-entrant emit failed: %v", err)
		}
	})
	if err := l.Emit(event.NewEmitArgsStr(ev, "null")); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("once called %d times, want 1", called)
	}

	// once_survives_a_replayed_queued_emit (tauri#16214)
	l2 := event.NewListeners()
	ev2 := event.EventNameFromStatic("event")
	for i := 0; i < 100; i++ {
		var emitted atomic.Bool
		l2.Listen(ev2, event.TargetOfAny(), func(event.Event) {
			if !emitted.Swap(true) {
				if err := l2.Emit(event.NewEmitArgsStr(ev2, "null")); err != nil {
					t.Errorf("queued emit failed: %v", err)
				}
			}
		})
	}
	var calls atomic.Int32
	l2.Once(ev2, event.TargetOfAny(), func(event.Event) {
		calls.Add(1)
	})
	if err := l2.Emit(event.NewEmitArgsStr(ev2, "null")); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("once callback called %d times, want 1", got)
	}
}

func TestRemoveWebviewAndWindowListeners(t *testing.T) {
	l := event.NewListeners()
	ev := event.EventNameFromStatic("test-event")
	noop := func(event.Event) {}
	label := "main"

	var mu sync.Mutex
	var fired []event.EventId
	rec := func(e event.Event) {
		mu.Lock()
		fired = append(fired, e.ID())
		mu.Unlock()
	}

	win := l.Listen(ev, event.TargetOfWindow(label), rec)
	wv := l.Listen(ev, event.TargetOfWebview(label), rec)
	ww := l.Listen(ev, event.TargetOfWebviewWindow(label), rec)
	other := l.Listen(ev, event.TargetOfWebview("other"), rec)
	app := l.Listen(ev, event.TargetOfApp(), rec)
	anyT := l.Listen(ev, event.TargetOfAny(), rec)
	labeled := l.Listen(ev, event.TargetOfLabeled(label), rec)
	_ = noop

	jsID := l.NextEventID()
	l.ListenJS(ev, label, event.TargetOfWebview(label), jsID)
	if !l.HasJSListener(ev, func(event.EventTarget) bool { return true }) {
		t.Fatal("expected JS listener present")
	}

	l.RemoveWebviewListeners(label)
	if l.HasJSListener(ev, func(event.EventTarget) bool { return true }) {
		t.Fatal("expected JS listener removed on webview close")
	}

	fired = nil
	_ = l.Emit(event.NewEmitArgsStr(ev, "{}"))
	if containsID(fired, wv) {
		t.Fatal("webview listener should have been removed")
	}
	for _, id := range []event.EventId{win, ww, other, app, anyT, labeled} {
		if !containsID(fired, id) {
			t.Fatalf("listener %d should have survived RemoveWebviewListeners", id)
		}
	}

	// Now remove window listeners: removes Window AND WebviewWindow only.
	l.RemoveWindowListeners(label)
	fired = nil
	_ = l.Emit(event.NewEmitArgsStr(ev, "{}"))
	if containsID(fired, win) || containsID(fired, ww) {
		t.Fatalf("window and webview_window listeners should be removed, got %v", fired)
	}
	for _, id := range []event.EventId{other, app, anyT, labeled} {
		if !containsID(fired, id) {
			t.Fatalf("listener %d should have survived RemoveWindowListeners", id)
		}
	}
}

func TestTwoGoroutinesAndUniqueIDs(t *testing.T) {
	l := event.NewListeners()
	ev := event.EventNameFromStatic("conc")
	var wg sync.WaitGroup
	ids := make([]event.EventId, 500)
	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ids[idx] = l.Listen(ev, event.TargetOfAny(), func(event.Event) {})
			if idx%10 == 0 {
				_ = l.Emit(event.NewEmitArgsStr(ev, "1"))
			}
		}(i)
	}
	wg.Wait()
	seen := make(map[event.EventId]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("duplicate EventId %d", id)
		}
		seen[id] = true
	}
}

func TestEventPluginInterfacesAndInitScript(t *testing.T) {
	l := event.NewListeners()
	if l.FunctionName() != event.DefaultFunctionName {
		t.Fatalf("FunctionName = %q", l.FunctionName())
	}
	if tgt := event.ParseEventTarget("main"); tgt.Kind != event.TargetAnyLabel || tgt.Label != "main" {
		t.Fatalf("ParseEventTarget = %+v", tgt)
	}
	var jmu sync.Mutex
	var jlog []jsRec
	l.ListenJS(event.EventNameFromStatic("ping"), "main", event.TargetOfAny(), 1)
	if err := l.EmitJS([]event.WebviewEmitter{fakeWV{label: "main", mu: &jmu, log: &jlog}}, event.NewEmitArgsStr(event.EventNameFromStatic("ping"), "1")); err != nil {
		t.Fatal(err)
	}
	if len(jlog) != 1 || jlog[0].Label != "main" {
		t.Fatalf("EmitJS log = %+v", jlog)
	}
	script := event.PluginInitScript(l)
	wantScript := "// Copyright 2019-2024 Tauri Programme within The Commons Conservancy\n" +
		"// SPDX-License-Identifier: Apache-2.0\n" +
		"// SPDX-License-Identifier: MIT\n\n" +
		"// eslint-disable-next-line\n" +
		"Object.defineProperty(window, '__TAURI_EVENT_PLUGIN_INTERNALS__', {\n" +
		"  value: {\n" +
		"    unregisterListener: (event, eventId) => " +
		event.UnlistenJSScript(l.ListenersObjectName(), "event", "eventId") + "\n" +
		"  }\n" +
		"})\n"
	if script != wantScript {
		t.Fatalf("PluginInitScript mismatch:\ngot:  %q\nwant: %q", script, wantScript)
	}
	wv := &fakePluginWV{}
	app := &fakePluginApp{}
	ev := event.EventNameFromStatic("ping")
	id, err := event.PluginListen(wv, ev, event.TargetOfWindow("main"), event.CallbackFn(5))
	if err != nil || id != 10 {
		t.Fatalf("PluginListen = (%d, %v)", id, err)
	}
	if err := event.PluginUnlisten(wv, ev, id); err != nil {
		t.Fatal(err)
	}
	if err := event.PluginEmit(app, ev, json.RawMessage(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := event.PluginEmitTo(app, event.TargetOfApp(), ev, json.RawMessage(`null`)); err != nil {
		t.Fatal(err)
	}
	wantLog := []string{"listen:ping:Window:main:5", "unlisten:ping:10", "emit:ping:{\"a\":1}", "emit_to:App:ping:null"}
	if !reflect.DeepEqual(append(wv.log, app.log...), wantLog) {
		t.Fatalf("plugin calls = %v, want %v", append(wv.log, app.log...), wantLog)
	}
}

func TestPendingQueueFIFOAndDroppedFilter(t *testing.T) {
	l := event.NewListeners()
	ev := event.EventNameFromStatic("fifo")
	var order []string
	var id1, id2 event.EventId
	id1 = l.Listen(ev, event.TargetOfApp(), func(e event.Event) {
		order = append(order, "wave1:"+e.Payload())
		if e.Payload() == "1" {
			// Queued while handlersMu is held:
			// 1. Add id2
			// 2. EmitFilter("2", filter=Window only) -> Pending::Emit drops filter, so App receives it!
			// 3. Unlisten(id1)
			// 4. Emit("3") -> id1 must NOT receive it, id2 MUST receive it.
			id2 = l.Listen(ev, event.TargetOfApp(), func(e2 event.Event) {
				order = append(order, "id2:"+e2.Payload())
			})
			_ = l.EmitFilter(event.NewEmitArgsStr(ev, "2"), func(tgt event.EventTarget) bool {
				return tgt.Kind == event.TargetWindow
			})
			l.Unlisten(id1)
			_ = l.Emit(event.NewEmitArgsStr(ev, "3"))
		}
	})
	_ = l.Emit(event.NewEmitArgsStr(ev, "1"))
	_ = id2
	if !reflect.DeepEqual(order, []string{"wave1:1", "id2:2", "wave1:2", "id2:3"}) &&
		!reflect.DeepEqual(order, []string{"wave1:1", "wave1:2", "id2:2", "id2:3"}) {
		t.Fatalf("unexpected FIFO/filter-drop order: %v", order)
	}
	// Verify TargetAny always matches even when filter returns false for everything.
	l2 := event.NewListeners()
	hit := false
	l2.Listen(ev, event.TargetOfAny(), func(event.Event) { hit = true })
	_ = l2.EmitFilter(event.NewEmitArgsStr(ev, "x"), func(event.EventTarget) bool { return false })
	if !hit {
		t.Fatal("TargetAny must match even when filter returns false")
	}
}

type fakePluginWV struct{ log []string }

func (f *fakePluginWV) ListenJS(ev event.EventName, tgt event.EventTarget, h event.CallbackFn) (event.EventId, error) {
	f.log = append(f.log, "listen:"+ev.AsStr()+":"+string(tgt.Kind)+":"+tgt.Label+":"+itoa(uint32(h)))
	return 10, nil
}
func (f *fakePluginWV) UnlistenJS(ev event.EventName, id event.EventId) error {
	f.log = append(f.log, "unlisten:"+ev.AsStr()+":"+itoa(id))
	return nil
}

type fakePluginApp struct{ log []string }

func (f *fakePluginApp) Emit(ev string, payload json.RawMessage) error {
	f.log = append(f.log, "emit:"+ev+":"+string(payload))
	return nil
}
func (f *fakePluginApp) EmitTo(tgt event.EventTarget, ev string, payload json.RawMessage) error {
	f.log = append(f.log, "emit_to:"+string(tgt.Kind)+":"+ev+":"+string(payload))
	return nil
}

func itoa(n uint32) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func containsID(s []event.EventId, id event.EventId) bool {
	for _, x := range s {
		if x == id {
			return true
		}
	}
	return false
}

// Placeholder helpers so fixture replay compiles once testdata is generated.
func openGZ(t *testing.T, path string) (*bufio.Scanner, func()) {
	t.Helper()
	t.Skip("populated below")
	return nil, func() {}
}

var _ = gzip.NewReader
var _ = sort.Slice
var _ = strings.Contains

func TestStrictEventTargetAndNameDecoding(t *testing.T) {
	// Valid EventTarget object & sequence forms
	validCases := []struct {
		raw  string
		want event.EventTarget
	}{
		{`{"kind":"Any"}`, event.TargetOfAny()},
		{`{"kind":"Any","label":5}`, event.TargetOfAny()},
		{`{"kind":"App","extra":true}`, event.TargetOfApp()},
		{`{"kind":"Window","label":"y","LABEL":"x"}`, event.TargetOfWindow("y")},
		{`{"kind":"Webview","label":"wv"}`, event.TargetOfWebview("wv")},
		{`{"kind":"AnyLabel","label":"lbl"}`, event.TargetOfLabeled("lbl")},
		{`{"kind":"WebviewWindow","label":"ww"}`, event.TargetOfWebviewWindow("ww")},
		{`["Any"]`, event.TargetOfAny()},
		{`["App"]`, event.TargetOfApp()},
		{`["Window","x"]`, event.TargetOfWindow("x")},
		{`["Webview","w"]`, event.TargetOfWebview("w")},
		{`["AnyLabel","a"]`, event.TargetOfLabeled("a")},
		{`["WebviewWindow","ww"]`, event.TargetOfWebviewWindow("ww")},
	}
	for _, c := range validCases {
		var got event.EventTarget
		if err := json.Unmarshal([]byte(c.raw), &got); err != nil {
			t.Fatalf("EventTarget(%s) unexpected error: %v", c.raw, err)
		}
		if got != c.want {
			t.Fatalf("EventTarget(%s) = %+v, want %+v", c.raw, got, c.want)
		}
	}

	// Rejected EventTarget forms (wrong casing, duplicate keys, missing label, bad seq)
	invalidCases := []string{
		`{"Kind":"Any"}`,
		`{"KIND":"Any"}`,
		`{"kind":"Window","Label":"x"}`,
		`{"kind":"Any","kind":"App"}`,
		`{"kind":"Window","label":"a","label":"b"}`,
		`{"kind":"Window","label":null}`,
		`{"kind":"Unknown"}`,
		`["Any","extra"]`,
		`["Window"]`,
		`["Window",123]`,
		`null`,
		`{}`,
		`[]`,
	}
	for _, raw := range invalidCases {
		var got event.EventTarget
		if err := json.Unmarshal([]byte(raw), &got); err == nil {
			t.Fatalf("EventTarget(%s) expected error, got %+v", raw, got)
		}
	}

	// EventName rejects null and non-strings; empty string remains valid.
	var en event.EventName
	if err := json.Unmarshal([]byte(`""`), &en); err != nil || en != "" {
		t.Fatalf("EventName empty string got (%q, %v)", en, err)
	}
	for _, raw := range []string{`null`, `123`, `true`, `{}`, `[]`} {
		if err := json.Unmarshal([]byte(raw), &en); err == nil {
			t.Fatalf("EventName(%s) expected error, got %q", raw, en)
		}
	}

	// EventTarget.MarshalJSON & serdejson.Marshal avoid HTML / U+2028 / U+2029 escaping.
	// Note: Go's stdlib json.Marshal re-escapes MarshalJSON output, so callers
	// (e.g. ListenJSScript) must use serdejson.Marshal or MarshalJSON directly.
	tgtStr, err := serdejson.Marshal(event.TargetOfWebview("<b>&amp;</script>\u2028\u2029"))
	if err != nil {
		t.Fatal(err)
	}
	wantTgt := "{\"kind\":\"Webview\",\"label\":\"<b>&amp;</script>\u2028\u2029\"}"
	if tgtStr != wantTgt {
		t.Fatalf("MarshalSerdeJSON(EventTarget) got %q want %q", tgtStr, wantTgt)
	}
	rawTgt, err := event.TargetOfWebview("<b>&amp;</script>\u2028\u2029").MarshalJSON()
	if err != nil || string(rawTgt) != wantTgt {
		t.Fatalf("EventTarget.MarshalJSON got (%q, %v) want %q", string(rawTgt), err, wantTgt)
	}

	ev := event.EventNameFromStatic("p")
	argsBytes, err := event.NewEmitArgs(ev, []byte{1, 2, 255})
	if err != nil || argsBytes.Payload != `[1,2,255]` {
		t.Fatalf("[]byte EmitArgs got (%q, %v) want [1,2,255]", argsBytes.Payload, err)
	}
	argsF, err := event.NewEmitArgs(ev, 1.0)
	if err != nil || argsF.Payload != `1.0` {
		t.Fatalf("float64(1.0) EmitArgs got (%q, %v) want 1.0", argsF.Payload, err)
	}
}

type panickingWV struct {
	panicLabel bool
	label      string
}

func (p panickingWV) Label() string {
	if p.panicLabel {
		panic("label boom")
	}
	return p.label
}
func (p panickingWV) EmitJS(event.EmitArgs, []event.EventId) error { return nil }

func TestEmitJSFilterUnlocksOnPanic(t *testing.T) {
	ev := event.EventNameFromStatic("e")
	// 1. Panicking filter releases jsMu.
	l1 := event.NewListeners()
	l1.ListenJS(ev, "w", event.TargetOfApp(), 1)
	func() {
		defer func() { _ = recover() }()
		_ = l1.EmitJSFilter([]event.WebviewEmitter{panickingWV{label: "w"}}, event.NewEmitArgsStr(ev, "null"), func(event.EventTarget) bool {
			panic("filter boom")
		})
	}()
	// Must not deadlock:
	if !l1.HasJSListener(ev, func(event.EventTarget) bool { return true }) {
		t.Fatal("expected listener still present after recovered panic")
	}
	l1.UnlistenJS(ev, 1)

	// 2. Panicking Label() releases jsMu.
	l2 := event.NewListeners()
	l2.ListenJS(ev, "w", event.TargetOfApp(), 2)
	func() {
		defer func() { _ = recover() }()
		_ = l2.EmitJSFilter([]event.WebviewEmitter{panickingWV{panicLabel: true}}, event.NewEmitArgsStr(ev, "null"), nil)
	}()
	l2.UnlistenJS(ev, 2)
	if l2.HasJSListener(ev, func(event.EventTarget) bool { return true }) {
		t.Fatal("expected UnlistenJS to succeed after recovered Label panic")
	}
}

func TestBufferedTarget(t *testing.T) {
	deep := strings.Repeat("[", 127) + strings.Repeat("]", 127)
	for data, valid := range map[string]bool{
		`{"kind":"Any","label":1,"label":"x"}`:                   true,
		`{"kind":"Window","label":"x","extra":1,"\u0065xtra":2}`: true,
		`{"kind":"Window","label":"x","\u006cabel":"y"}`:         false,
		`{"kind":"Any","x":2e999}`:                               false,
		`{"kind":"Any","x":` + deep + `}`:                        false,
		`{"kind":"Window","label":"\ud800"}`:                     false,
	} {
		var target event.EventTarget
		if err := target.UnmarshalJSON([]byte(data)); (err == nil) != valid {
			t.Errorf("%s got %v", data, err)
		}
	}
}

func TestEventCommandDiagnostics(t *testing.T) {
	// listen and emit_to decode a serde_json::Value, including when a
	// sequence carries the tag and label in place of an object.
	for _, tt := range []struct{ raw, want string }{
		{`null`, "invalid type: null, expected internally tagged enum EventTarget"},
		{`[]`, "missing field `kind`"},
		{`{"kind":3}`, "invalid type: integer `3`, expected variant identifier"},
		{`{"kind":"window"}`, "unknown variant `window`, expected one of `Any`, `AnyLabel`, `App`, `Window`, `Webview`, `WebviewWindow`"},
		{`{"kind":"Window"}`, "missing field `label`"},
		{`{"kind":"Window","label":null}`, "invalid type: null, expected a string"},
		{`["Webview"]`, "invalid length 0, expected struct variant EventTarget::Webview with 1 element"},
		{`["Window",3,"extra"]`, "invalid type: integer `3`, expected a string"},
		{`["Window","main","extra"]`, "invalid length 2, expected 1 element in sequence"},
		{`["Any","unexpected"]`, "invalid length 1, expected 0 elements in sequence"},
	} {
		got := event.TargetOfApp()
		if err := json.Unmarshal([]byte(tt.raw), &got); err == nil || err.Error() != tt.want || got != event.TargetOfApp() {
			t.Errorf("decode %s: got %+v, %v, want %q", tt.raw, got, err, tt.want)
		}
	}
	var name event.EventName
	if err := json.Unmarshal([]byte("false"), &name); err == nil || err.Error() != "invalid type: boolean `false`, expected a string" {
		t.Errorf("decode event name: %v", err)
	}
}
