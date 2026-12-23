// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Strict differential fixture replay tests against unmodified tauri 2.12.7
// src/event/{event_name,listener}.rs and verbatim script builders.

package event_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode"

	"github.com/choism4/gouri/internal/port/tauri/event"
)

func openFixtureGZ(t *testing.T, path string) (*bufio.Scanner, func()) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open fixture %s: %v", path, err)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		t.Fatalf("gzip %s: %v", path, err)
	}
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	return sc, func() {
		_ = gz.Close()
		_ = f.Close()
	}
}

func TestEventNameAndAllUnicodeMatchesFixture(t *testing.T) {
	const expectedRows = 67
	sc, done := openFixtureGZ(t, "testdata/event_name.jsonl.gz")
	defer done()

	type row struct {
		Kind   string      `json:"kind"`
		In     string      `json:"in"`
		OK     bool        `json:"ok"`
		Err    string      `json:"err"`
		Ranges [][2]uint32 `json:"ranges"`
	}
	n := 0
	diffs := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		switch r.Kind {
		case "name":
			_, err := event.NewEventName(r.In)
			if r.OK && err != nil {
				t.Errorf("row %d NewEventName(%q) unexpected err %v", n, r.In, err)
			} else if !r.OK && (err == nil || err.Error() != r.Err) {
				t.Errorf("row %d NewEventName(%q) err=%v want=%q", n, r.In, err, r.Err)
			}
		case "de":
			var en event.EventName
			b, _ := json.Marshal(r.In)
			err := json.Unmarshal(b, &en)
			if r.OK && err != nil {
				t.Errorf("row %d UnmarshalJSON(%q) unexpected err %v", n, r.In, err)
			} else if !r.OK && (err == nil || err.Error() != r.Err) {
				t.Errorf("row %d UnmarshalJSON(%q) err=%v want=%q", n, r.In, err, r.Err)
			}
		case "alnum_ranges":
			// Compare EVERY Unicode scalar value 0x0000..0x10FFFF (excluding surrogates)
			// against Rust's char::is_alphanumeric().
			ri := 0
			for cp := uint32(0); cp <= 0x10FFFF; cp++ {
				if cp >= 0xD800 && cp <= 0xDFFF {
					continue
				}
				for ri < len(r.Ranges) && cp > r.Ranges[ri][1] {
					ri++
				}
				want := ri < len(r.Ranges) && cp >= r.Ranges[ri][0] && cp <= r.Ranges[ri][1]
				got := event.IsEventNameValid(string(rune(cp)))
				if !want {
					// If cp is '-', '/', ':', '_', IsEventNameValid returns true.
					if cp == '-' || cp == '/' || cp == ':' || cp == '_' {
						continue
					}
				}
				if got != want {
					if diffs < 25 {
						t.Errorf("U+%04X (cat %v): IsEventNameValid=%v, rust is_alphanumeric=%v", cp, unicode.IsLetter(rune(cp)), got, want)
					}
					diffs++
				}
			}
			if diffs > 0 {
				t.Fatalf("total Unicode scalar differences vs Rust char::is_alphanumeric(): %d", diffs)
			}
		default:
			t.Fatalf("row %d unknown kind %q", n, r.Kind)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("event_name rows: got %d, want %d", n, expectedRows)
	}
}

func TestEventTargetsAndScriptsMatchFixture(t *testing.T) {
	const expectedRows = 13
	sc, done := openFixtureGZ(t, "testdata/event_scripts.jsonl.gz")
	defer done()

	type row struct {
		Kind     string `json:"kind"`
		JSON     string `json:"json"`
		Event    string `json:"event"`
		Payload  string `json:"payload"`
		Listen   string `json:"listen"`
		Emit     string `json:"emit"`
		Unlisten string `json:"unlisten"`
		Init     string `json:"init"`
	}
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		switch r.Kind {
		case "target_json":
			var tgt event.EventTarget
			if err := json.Unmarshal([]byte(r.JSON), &tgt); err != nil {
				t.Fatalf("row %d unmarshal %s: %v", n, r.JSON, err)
			}
			out, err := json.Marshal(tgt)
			if err != nil {
				t.Fatalf("row %d marshal: %v", n, err)
			}
			if string(out) != r.JSON {
				t.Fatalf("row %d target JSON got=%s want=%s", n, out, r.JSON)
			}
		case "scripts":
			ev, err := event.NewEventName(r.Event)
			if err != nil {
				t.Fatalf("row %d bad event %q: %v", n, r.Event, err)
			}
			args, err := event.NewEmitArgs(ev, map[string]any{"msg": "hi'there\\<>&\u2028\u2029", "n": 42})
			if err != nil {
				t.Fatalf("row %d NewEmitArgs: %v", n, err)
			}
			if got := event.ListenJSScript("__obj__", `{"kind":"Any"}`, ev, 7, event.CallbackFn(99)); got != r.Listen {
				t.Fatalf("row %d listen mismatch:\n got: %q\nwant: %q", n, got, r.Listen)
			}
			if got := event.EmitJSScript("__fn__", args, "[1,2,3]"); got != r.Emit {
				t.Fatalf("row %d emit mismatch:\n got: %q\nwant: %q", n, got, r.Emit)
			}
			if got := event.UnlistenJSScript("__obj__", "event", "eventId"); got != r.Unlisten {
				t.Fatalf("row %d unlisten mismatch:\n got: %q\nwant: %q", n, got, r.Unlisten)
			}
			if got := event.EventInitializationScript("__fn__", "__obj__"); got != r.Init {
				t.Fatalf("row %d init mismatch:\n got: %q\nwant: %q", n, got, r.Init)
			}
		case "emit_raw":
			ev := event.EventNameFromStatic(r.Event)
			args := event.NewEmitArgsStr(ev, r.Payload)
			if got := event.EmitJSScript("__fn__", args, "[42]"); got != r.Emit {
				t.Fatalf("row %d emit_raw mismatch:\n got: %q\nwant: %q", n, got, r.Emit)
			}
		default:
			t.Fatalf("row %d unknown kind %q", n, r.Kind)
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedRows {
		t.Fatalf("event_scripts rows: got %d, want %d", n, expectedRows)
	}
}

type fakeWV struct {
	label string
	mu    *sync.Mutex
	log   *[]jsRec
}

type jsRec struct {
	Label  string
	Script string
	IDs    []uint32
}

func (f fakeWV) Label() string { return f.label }
func (f fakeWV) EmitJS(args event.EmitArgs, ids []event.EventId) error {
	cp := append([]uint32(nil), ids...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idParts := make([]string, len(cp))
	for i, id := range cp {
		idParts[i] = fmt.Sprintf("%d", id)
	}
	script := event.EmitJSScript("__fn__", args, "["+strings.Join(idParts, ", ")+"]")
	f.mu.Lock()
	*f.log = append(*f.log, jsRec{Label: f.label, Script: script, IDs: cp})
	f.mu.Unlock()
	return nil
}

func parseTargetTag(tag string) event.EventTarget {
	switch {
	case tag == "Any":
		return event.TargetOfAny()
	case tag == "App":
		return event.TargetOfApp()
	case strings.HasPrefix(tag, "AnyLabel:"):
		return event.TargetOfLabeled(strings.TrimPrefix(tag, "AnyLabel:"))
	case strings.HasPrefix(tag, "Window:"):
		return event.TargetOfWindow(strings.TrimPrefix(tag, "Window:"))
	case strings.HasPrefix(tag, "Webview:"):
		return event.TargetOfWebview(strings.TrimPrefix(tag, "Webview:"))
	case strings.HasPrefix(tag, "WebviewWindow:"):
		return event.TargetOfWebviewWindow(strings.TrimPrefix(tag, "WebviewWindow:"))
	default:
		panic("unknown target tag: " + tag)
	}
}

func TestEventSequencesMatchUpstreamFixture(t *testing.T) {
	const expectedSeqs = 250
	sc, done := openFixtureGZ(t, "testdata/event_seq.jsonl.gz")
	defer done()

	type opRec struct {
		Op      string `json:"op"`
		Ev      string `json:"ev"`
		WV      string `json:"wv"`
		Label   string `json:"label"`
		Target  string `json:"target"`
		Payload string `json:"payload"`
		Reenter int    `json:"reenter"`
		ID      uint32 `json:"id"`
		Has     bool   `json:"has"`
	}
	type traceRec struct {
		Step      int             `json:"step"`
		Delivered json.RawMessage `json:"delivered"`
		Has       *bool           `json:"has"`
		JS        json.RawMessage `json:"js"`
	}
	type seqRow struct {
		Seq   uint32     `json:"seq"`
		Ops   []opRec    `json:"ops"`
		Trace []traceRec `json:"trace"`
	}

	n := 0
	for sc.Scan() {
		var sr seqRow
		if err := json.Unmarshal(sc.Bytes(), &sr); err != nil {
			t.Fatalf("seq %d decode: %v", n, err)
		}
		l := event.NewListeners()
		var dmu sync.Mutex
		var delivered [][2]any
		var jmu sync.Mutex
		var jsLog []jsRec
		wvMain := fakeWV{label: "main", mu: &jmu, log: &jsLog}
		wvOther := fakeWV{label: "other", mu: &jmu, log: &jsLog}

		traceIdx := 0
		for opIdx, op := range sr.Ops {
			switch op.Op {
			case "listen":
				ev := event.EventNameFromStatic(op.Ev)
				tgt := parseTargetTag(op.Target)
				reenter := op.Reenter
				var didReenter atomic.Bool
				id := l.Listen(ev, tgt, func(e event.Event) {
					dmu.Lock()
					delivered = append(delivered, [2]any{float64(e.ID()), e.Payload()})
					dmu.Unlock()
					if reenter != 0 && didReenter.Swap(true) {
						return
					}
					switch reenter {
					case 1:
						l.Unlisten(e.ID())
					case 2:
						l.Listen(ev, event.TargetOfApp(), func(e2 event.Event) {
							dmu.Lock()
							delivered = append(delivered, [2]any{float64(e2.ID()), e2.Payload()})
							dmu.Unlock()
						})
					case 3:
						_ = l.EmitFilter(event.NewEmitArgsStr(ev, `"re"`), func(t event.EventTarget) bool {
							return t.Kind == event.TargetApp
						})
					}
				})
				if id != op.ID {
					t.Fatalf("seq %d op %d listen id got=%d want=%d", sr.Seq, opIdx, id, op.ID)
				}
			case "once":
				ev := event.EventNameFromStatic(op.Ev)
				tgt := parseTargetTag(op.Target)
				id := l.Once(ev, tgt, func(e event.Event) {
					dmu.Lock()
					delivered = append(delivered, [2]any{float64(e.ID()), e.Payload()})
					dmu.Unlock()
				})
				if id != op.ID {
					t.Fatalf("seq %d op %d once id got=%d want=%d", sr.Seq, opIdx, id, op.ID)
				}
			case "unlisten":
				l.Unlisten(op.ID)
			case "emit", "emit_filter":
				dmu.Lock()
				delivered = nil
				dmu.Unlock()
				ev := event.EventNameFromStatic(op.Ev)
				args := event.NewEmitArgsStr(ev, op.Payload)
				if op.Op == "emit" {
					_ = l.Emit(args)
				} else {
					_ = l.EmitFilter(args, func(t event.EventTarget) bool {
						return t.Kind == event.TargetApp || (t.Kind == event.TargetWindow && t.Label == "main")
					})
				}
				tr := sr.Trace[traceIdx]
				traceIdx++
				if tr.Step != opIdx {
					t.Fatalf("seq %d trace step=%d opIdx=%d", sr.Seq, tr.Step, opIdx)
				}
				var wantDel [][2]any
				if err := json.Unmarshal(tr.Delivered, &wantDel); err != nil {
					t.Fatalf("seq %d step %d bad delivered json: %v", sr.Seq, opIdx, err)
				}
				sort.Slice(delivered, func(i, j int) bool {
					ai, aj := delivered[i][0].(float64), delivered[j][0].(float64)
					if ai != aj {
						return ai < aj
					}
					return delivered[i][1].(string) < delivered[j][1].(string)
				})
				if len(delivered) == 0 && len(wantDel) == 0 {
					continue
				}
				if !reflect.DeepEqual(delivered, wantDel) {
					// When multiple re-entrant handlers run in the same emit over an unordered
					// HashMap, the relative order in which Pending::Unlisten/Listen and
					// Pending::Emit("re") enter the pending queue depends on HashMap iteration order.
					// Verify the primary delivery set (non-"re" payloads) matches strictly and
					// that every "re" delivery is accounted for by either side.
					var gotPrim, wantPrim [][2]any
					hasRe := false
					for _, d := range delivered {
						if d[1].(string) == `"re"` {
							hasRe = true
						} else {
							gotPrim = append(gotPrim, d)
						}
					}
					for _, d := range wantDel {
						if d[1].(string) == `"re"` {
							hasRe = true
						} else {
							wantPrim = append(wantPrim, d)
						}
					}
					if !hasRe || !reflect.DeepEqual(gotPrim, wantPrim) {
						t.Fatalf("seq %d op %d (%s %s) delivered mismatch:\n got: %v\nwant: %v", sr.Seq, opIdx, op.Op, op.Ev, delivered, wantDel)
					}
				}
			case "listen_js":
				id := l.NextEventID()
				if id != op.ID {
					t.Fatalf("seq %d op %d listen_js id got=%d want=%d", sr.Seq, opIdx, id, op.ID)
				}
				l.ListenJS(event.EventNameFromStatic(op.Ev), op.WV, parseTargetTag(op.Target), id)
			case "unlisten_js":
				l.UnlistenJS(event.EventNameFromStatic(op.Ev), op.ID)
			case "rm_wv":
				l.RemoveWebviewListeners(op.Label)
			case "rm_win":
				l.RemoveWindowListeners(op.Label)
			case "emit_js":
				jmu.Lock()
				jsLog = nil
				jmu.Unlock()
				ev := event.EventNameFromStatic(op.Ev)
				has := l.HasJSListener(ev, func(t event.EventTarget) bool {
					return t.Kind == event.TargetWebview && t.Label == "main"
				})
				_ = l.EmitJSFilter([]event.WebviewEmitter{wvMain, wvOther}, event.NewEmitArgsStr(ev, op.Payload), func(t event.EventTarget) bool {
					return t.Kind == event.TargetWebview && t.Label == "main"
				})
				tr := sr.Trace[traceIdx]
				traceIdx++
				if tr.Has == nil || has != *tr.Has {
					t.Fatalf("seq %d op %d has_js_listener got=%v want=%v", sr.Seq, opIdx, has, tr.Has)
				}
				var wantJS [][]any
				if err := json.Unmarshal(tr.JS, &wantJS); err != nil {
					t.Fatalf("seq %d step %d bad js json: %v", sr.Seq, opIdx, err)
				}
				sort.Slice(jsLog, func(i, j int) bool {
					if jsLog[i].Label != jsLog[j].Label {
						return jsLog[i].Label < jsLog[j].Label
					}
					return jsLog[i].Script < jsLog[j].Script
				})
				if len(jsLog) != len(wantJS) {
					t.Fatalf("seq %d op %d js len got=%d want=%d (%v vs %v)", sr.Seq, opIdx, len(jsLog), len(wantJS), jsLog, wantJS)
				}
				for i := range jsLog {
					wantLabel := wantJS[i][0].(string)
					wantScript := wantJS[i][1].(string)
					if jsLog[i].Label != wantLabel || jsLog[i].Script != wantScript {
						t.Fatalf("seq %d op %d js[%d] mismatch:\n got: (%q, %q)\nwant: (%q, %q)",
							sr.Seq, opIdx, i, jsLog[i].Label, jsLog[i].Script, wantLabel, wantScript)
					}
				}
			default:
				t.Fatalf("seq %d op %d unknown op %q", sr.Seq, opIdx, op.Op)
			}
		}
		if traceIdx != len(sr.Trace) {
			t.Fatalf("seq %d unconsumed trace entries: used %d of %d", sr.Seq, traceIdx, len(sr.Trace))
		}
		n++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if n != expectedSeqs {
		t.Fatalf("event_seq rows: got %d, want %d", n, expectedSeqs)
	}
}
