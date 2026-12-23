// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// Copyright (c) 2021 Chip Reed
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests ported from tauri 2.12.7, src/ipc/format_callback.rs plus threshold,
// escaping, line-separator, lone-surrogate, and unmodified-crate fixture replay tests.

package ipc_test

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

func TestSerializeJSUpstream(t *testing.T) {
	ser := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out, err := ipc.SerializeJSWith(string(b), ipc.SerializeOptions{}, func(s string) string { return s })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := ser(nil); got != "null" {
		t.Fatalf("nil = %q", got)
	}
	if got := ser(5); got != "5" {
		t.Fatalf("5 = %q", got)
	}

	rawStr := strings.Repeat("T", ipc.MinJSONParseLen)
	if got := ser(rawStr); got != `"`+rawStr+`"` {
		t.Fatalf("string of MinJSONParseLen should stay literal")
	}

	type jsonObj struct {
		Value string `json:"value"`
	}
	if got := ser(jsonObj{Value: rawStr}); got != `JSON.parse('{"value":"`+rawStr+`"}')` {
		t.Fatalf("object > MinJSONParseLen mismatch (len=%d)", len(got))
	}
	if got := ser(jsonObj{Value: `"` + rawStr + `"`}); got != `JSON.parse('{"value":"\\"`+rawStr+`\\""}')` {
		t.Fatalf("quoted object mismatch")
	}

	dangerous := `{"test":"don\\🚀🐱‍👤\\'t forget to escape me!🚀🐱‍👤","te🚀🐱‍👤st2":"don't forget to escape me!","test3":"\\🚀🐱‍👤\\\\'''\\\\🚀🐱‍👤\\\\🚀🐱‍👤\\'''''"}`
	want := `JSON.parse('{"test":"don\\\\🚀🐱‍👤\\\\\'t forget to escape me!🚀🐱‍👤","te🚀🐱‍👤st2":"don\'t forget to escape me!","test3":"\\\\🚀🐱‍👤\\\\\\\\\'\'\'\\\\\\\\🚀🐱‍👤\\\\\\\\🚀🐱‍👤\\\\\'\'\'\'\'"}')`
	if got := ipc.EscapeJSONParse(dangerous, ipc.SerializeOptions{}); got != want {
		t.Fatalf("dangerous mismatch:\n got: %s\nwant: %s", got, want)
	}
	// Freeze reviver option.
	if got := ipc.EscapeJSONParse(`{"a":1}`, ipc.SerializeOptions{Freeze: true}); got != `JSON.parse('{"a":1}',(_,v)=>Object.freeze(v))` {
		t.Fatalf("freeze mismatch: %s", got)
	}
}

func TestFormatResultAndRaw(t *testing.T) {
	okJS, err := ipc.FormatResult(true, "hello\u2028\u2029<>&", "", ipc.CallbackFn(7), ipc.CallbackFn(8))
	if err != nil {
		t.Fatal(err)
	}
	wantOK := "window.__TAURI_INTERNALS__.runCallback(7, \"hello\u2028\u2029<>&\")"
	if okJS != wantOK {
		t.Fatalf("FormatResult ok:\n got: %q\nwant: %q", okJS, wantOK)
	}
	errJS, err := ipc.FormatResult(false, "", 42, ipc.CallbackFn(7), ipc.CallbackFn(8))
	if err != nil || errJS != "window.__TAURI_INTERNALS__.runCallback(8, 42)" {
		t.Fatalf("FormatResult err: %q %v", errJS, err)
	}
	rawOK, err := ipc.FormatResultRaw(true, `{"a":1}`, `{"e":2}`, ipc.CallbackFn(1), ipc.CallbackFn(2))
	if err != nil || rawOK != `window.__TAURI_INTERNALS__.runCallback(1, {"a":1})` {
		t.Fatalf("FormatResultRaw ok: %q %v", rawOK, err)
	}
	rawErr, err := ipc.FormatResultRaw(false, `{"a":1}`, `{"e":2}`, ipc.CallbackFn(1), ipc.CallbackFn(2))
	if err != nil || rawErr != `window.__TAURI_INTERNALS__.runCallback(2, {"e":2})` {
		t.Fatalf("FormatResultRaw err: %q %v", rawErr, err)
	}
	if _, err := ipc.FormatRaw(ipc.CallbackFn(1), "{bad}"); err == nil {
		t.Fatalf("expected error on invalid JSON")
	}
}

func TestFormatCallbackMatchesUpstreamFixture(t *testing.T) {
	const expectedRows = 413
	f, err := os.Open("testdata/format_callback.jsonl.gz")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gz.Close()

	type row struct {
		Kind   string `json:"kind"`
		ID     uint32 `json:"id"`
		Freeze bool   `json:"freeze"`
		In     string `json:"in"`
		OK     bool   `json:"ok"`
		Out    string `json:"out"`
	}
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	n := 0
	for sc.Scan() {
		var r row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
		switch r.Kind {
		case "format_raw":
			got, err := ipc.FormatRaw(ipc.CallbackFn(r.ID), r.In)
			if r.OK {
				if err != nil {
					t.Fatalf("row %d format_raw(%d, len=%d) unexpected err: %v", n, r.ID, len(r.In), err)
				}
				if got != r.Out {
					t.Fatalf("row %d format_raw(%d, %.60q) mismatch:\n got: %.120q\nwant: %.120q", n, r.ID, r.In, got, r.Out)
				}
			} else if err == nil {
				t.Fatalf("row %d format_raw(%d, %q) expected error, got %q", n, r.ID, r.In, got)
			}
		case "escape":
			got := ipc.EscapeJSONParse(r.In, ipc.SerializeOptions{Freeze: r.Freeze})
			if got != r.Out {
				t.Fatalf("row %d escape(freeze=%v, %.60q) mismatch:\n got: %.120q\nwant: %.120q", n, r.Freeze, r.In, got, r.Out)
			}
		case "format_str":
			got, err := ipc.Format(ipc.CallbackFn(r.ID), r.In)
			if err != nil {
				t.Fatalf("row %d format(%d, %q) err: %v", n, r.ID, r.In, err)
			}
			if got != r.Out {
				t.Fatalf("row %d format(%d, %q) mismatch:\n got: %q\nwant: %q", n, r.ID, r.In, got, r.Out)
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
		t.Fatalf("format_callback rows: got %d, want %d", n, expectedRows)
	}
}
