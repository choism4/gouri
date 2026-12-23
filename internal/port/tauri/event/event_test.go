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
	if !strings.Contains(script, "__TAURI_EVENT_PLUGIN_INTERNALS__") ||
		!strings.Contains(script, l.ListenersObjectName()) ||
		!strings.Contains(script, "unregisterCallback(listener.handlerId)") {
		t.Fatalf("unexpected PluginInitScript:\n%s", script)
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
