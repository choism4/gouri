// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package ipc

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type fakeWebview struct {
	label       string
	registered  atomic.Bool
	mu          sync.Mutex
	evals       []string
	evalErr     error
	queue       *ChannelDataIpcQueue
	interceptor ChannelInterceptorFn
	state       any
}

func newFakeWebview(label string, queue *ChannelDataIpcQueue) *fakeWebview {
	fw := &fakeWebview{label: label, queue: queue}
	fw.registered.Store(true)
	return fw
}

func (f *fakeWebview) Label() string      { return f.label }
func (f *fakeWebview) IsRegistered() bool { return f.registered.Load() }
func (f *fakeWebview) ChannelQueue() *ChannelDataIpcQueue {
	return f.queue
}
func (f *fakeWebview) ChannelInterceptor() ChannelInterceptorFn { return f.interceptor }
func (f *fakeWebview) StateManager() any                        { return f.state }
func (f *fakeWebview) Eval(js string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.evalErr != nil {
		return f.evalErr
	}
	f.evals = append(f.evals, js)
	return nil
}
func (f *fakeWebview) getEvals() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.evals))
	copy(out, f.evals)
	return out
}

func readJSONLGz(t *testing.T, name string, wantRows int) []map[string]json.RawMessage {
	t.Helper()
	p := filepath.Join("testdata", name)
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open fixture %s: %v", p, err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip %s: %v", p, err)
	}
	defer gz.Close()

	var rows []map[string]json.RawMessage
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("fixture %s line %d: %v", name, len(rows)+1, err)
		}
		rows = append(rows, m)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", name, err)
	}
	if len(rows) != wantRows {
		t.Fatalf("fixture %s row count = %d, want %d", name, len(rows), wantRows)
	}
	return rows
}

func mustStr(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("expected string, got %s: %v", raw, err)
	}
	return s
}

func TestIPCModFixture(t *testing.T) {
	rows := readJSONLGz(t, "ipc_mod.jsonl.gz", 8)
	for i, row := range rows {
		c := mustStr(t, row["case"])
		switch c {
		case "default_body":
			rb, err := DefaultInvokeBody().ToResponseBody()
			if err != nil {
				t.Fatalf("row %d: %v", i, err)
			}
			want := mustStr(t, row["json"])
			if rb.Kind != InvokeResponseBodyJSON || rb.JSON != want {
				t.Fatalf("default_body got %+v want %q", rb, want)
			}
		case "raw_body":
			var want []byte
			_ = json.Unmarshal(row["bytes"], &want)
			rb, err := NewInvokeBodyRaw(want).ToResponseBody()
			if err != nil {
				t.Fatalf("row %d: %v", i, err)
			}
			if rb.Kind != InvokeResponseBodyRaw || !reflect.DeepEqual(rb.Raw, want) {
				t.Fatalf("raw_body got %+v want %v", rb, want)
			}
		case "deser_json_vec_u16":
			var got []uint16
			if err := NewInvokeResponseBodyJSON("[1, 123, 1231]").DeserializeInto(&got); err != nil {
				t.Fatalf("deser_json_vec_u16: %v", err)
			}
			var want []uint16
			_ = json.Unmarshal(row["ok"], &want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v want %v", got, want)
			}
		case "deser_json_string_as_vec_u16_err":
			var got []uint16
			err := NewInvokeResponseBodyJSON(`"string value"`).DeserializeInto(&got)
			if err == nil {
				t.Fatalf("expected error")
			}
		case "deser_raw_vec_u8":
			var got []byte
			if err := NewInvokeResponseBodyRaw([]byte{1, 2, 3, 4, 5, 6, 1}).DeserializeInto(&got); err != nil {
				t.Fatalf("deser_raw_vec_u8: %v", err)
			}
			var want []byte
			_ = json.Unmarshal(row["ok"], &want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v want %v", got, want)
			}
		case "deser_raw_string_err":
			var got string
			if err := NewInvokeResponseBodyRaw([]byte{1, 2, 3}).DeserializeInto(&got); err == nil {
				t.Fatalf("expected error")
			}
		case "invoke_errors":
			ie1 := InvokeErrorFromError(errors.New("boom"))
			ie2 := InvokeErrorFromAnyhow(errors.New("any boom"))
			ie3 := InvokeErrorFromValue(map[string]any{"code": 42, "msg": "nope"})
			if ie1.Error() != mustStr(t, row["from_error"]) {
				t.Fatalf("from_error got %q want %s", ie1.Error(), row["from_error"])
			}
			if ie2.Error() != mustStr(t, row["from_anyhow"]) {
				t.Fatalf("from_anyhow got %q want %s", ie2.Error(), row["from_anyhow"])
			}
			if string(ie3.Value) != string(row["from_value"]) {
				t.Fatalf("from_value got %s want %s", ie3.Value, row["from_value"])
			}
		case "resolver_once":
			fw := newFakeWebview("main", NewChannelDataIpcQueue())
			var calls []string
			res := NewInvokeResolver(fw, func(_ Webview, cmd string, resp InvokeResponse, okCB, errCB CallbackFn) {
				tag := ""
				if resp.IsErr {
					tag = "err:" + string(resp.Err.Value)
				} else if resp.Ok.Kind == InvokeResponseBodyJSON {
					tag = "ok:" + resp.Ok.JSON
				} else {
					tag = fmt.Sprintf("raw:%d", len(resp.Ok.Raw))
				}
				calls = append(calls, fmt.Sprintf("%s|%s|%d|%d", cmd, tag, okCB, errCB))
			}, "ping", 10, 11)
			clone := res.Clone()
			if err := res.ResolveAny("pong"); err != nil {
				t.Fatalf("first resolve failed: %v", err)
			}
			if err := clone.Reject("late"); !errors.Is(err, ErrResolverConsumed) {
				t.Fatalf("second answer err = %v, want ErrResolverConsumed", err)
			}
			var wantCalls []string
			_ = json.Unmarshal(row["calls"], &wantCalls)
			if !reflect.DeepEqual(calls, wantCalls) {
				t.Fatalf("calls got %v want %v", calls, wantCalls)
			}
		default:
			t.Fatalf("unknown case %q", c)
		}
	}
}

func TestIPCCommandFixture(t *testing.T) {
	rows := readJSONLGz(t, "ipc_command.jsonl.gz", 496)
	fw := newFakeWebview("main", NewChannelDataIpcQueue())

	payloads := map[string]InvokeBody{
		"raw":                 NewInvokeBodyRaw([]byte{1, 2, 3}),
		"json_null":           NewInvokeBodyJSON(json.RawMessage(`null`)),
		"json_bool":           NewInvokeBodyJSON(json.RawMessage(`true`)),
		"json_num":            NewInvokeBodyJSON(json.RawMessage(`42`)),
		"json_str":            NewInvokeBodyJSON(json.RawMessage(`"hello"`)),
		"json_arr":            NewInvokeBodyJSON(json.RawMessage(`[1,2]`)),
		"json_empty_obj":      NewInvokeBodyJSON(json.RawMessage(`{}`)),
		"json_with_null":      NewInvokeBodyJSON(json.RawMessage(`{"x":null}`)),
		"json_with_val":       NewInvokeBodyJSON(json.RawMessage(`{"x":7}`)),
		"json_with_empty_key": NewInvokeBodyJSON(json.RawMessage(`{"":9}`)),
	}
	vals := map[string]string{
		"null": `null`, "true": `true`, "false": `false`, "zero": `0`, "neg1": `-1`,
		"i8_min_m1": `-129`, "i8_min": `-128`, "i8_max": `127`, "i8_max_p1": `128`,
		"u8_max": `255`, "u8_max_p1": `256`,
		"i16_min_m1": `-32769`, "i16_min": `-32768`, "i16_max": `32767`, "i16_max_p1": `32768`,
		"u16_max": `65535`, "u16_max_p1": `65536`,
		"i32_min_m1": `-2147483649`, "i32_min": `-2147483648`, "i32_max": `2147483647`, "i32_max_p1": `2147483648`,
		"u32_max": `4294967295`, "u32_max_p1": `4294967296`,
		"i64_min": `-9223372036854775808`, "i64_max": `9223372036854775807`,
		"u64_max": `18446744073709551615`,
		"f_1_5":   `1.5`, "str_empty": `""`, "str_a": `"a"`, "str_ab": `"ab"`,
		"str_emoji": `"😀"`, "arr_u8": `[0,127,255]`, "arr_bad": `[0,256]`, "obj": `{"a":1}`,
	}

	var diffs int
	for i, row := range rows {
		c := mustStr(t, row["case"])
		switch c {
		case "key_payload":
			pname := mustStr(t, row["payload"])
			kname := mustStr(t, row["key"])
			key := ""
			if kname == "x" {
				key = "x"
			}
			msg := NewInvokeMessage(fw, "my_cmd", payloads[pname], nil)
			item := CommandItem{Name: "my_cmd", Key: key, Message: &msg}
			_, reqErr := item.DeserializeI32()
			var wantReqErr *string
			_ = json.Unmarshal(row["req_err"], &wantReqErr)
			if (reqErr == nil) != (wantReqErr == nil) {
				t.Errorf("row %d key_payload(%s,%s) reqErr=%v want=%v", i, pname, kname, reqErr, wantReqErr)
				diffs++
			} else if reqErr != nil && reqErr.Error() != *wantReqErr {
				t.Errorf("row %d key_payload(%s,%s) reqErr=%q want=%q", i, pname, kname, reqErr.Error(), *wantReqErr)
				diffs++
			}

			optRaw, optHas, optErr := item.DeserializeOption()
			var wantOptErr *string
			_ = json.Unmarshal(row["opt_err"], &wantOptErr)
			if optErr != nil {
				gotWrapped := formatInvalidArgs("my_cmd", key, optErr)
				if wantOptErr == nil || gotWrapped != *wantOptErr {
					t.Errorf("row %d key_payload(%s,%s) optErr=%q want=%v", i, pname, kname, gotWrapped, wantOptErr)
					diffs++
				}
			} else if wantOptErr != nil {
				t.Errorf("row %d key_payload(%s,%s) optErr=nil want=%q", i, pname, kname, *wantOptErr)
				diffs++
			} else {
				var wantOptOK *int32
				_ = json.Unmarshal(row["opt_ok"], &wantOptOK)
				if optHas != (wantOptOK != nil) {
					t.Errorf("row %d key_payload(%s,%s) optHas=%v want=%v", i, pname, kname, optHas, wantOptOK != nil)
					diffs++
				}
				if optHas {
					var got int32
					_ = json.Unmarshal(optRaw, &got)
					if got != *wantOptOK {
						t.Errorf("row %d key_payload(%s,%s) opt=%d want=%d", i, pname, kname, got, *wantOptOK)
						diffs++
					}
				}
			}
		case "typed":
			tname := mustStr(t, row["type"])
			vname := mustStr(t, row["val"])
			msg := NewInvokeMessage(fw, "typed", NewInvokeBodyJSON(json.RawMessage(`{"v":`+vals[vname]+`}`)), nil)
			item := CommandItem{Name: "typed", Key: "v", Message: &msg}
			var ie *InvokeError
			switch tname {
			case "bool":
				_, ie = item.DeserializeBool()
			case "i8":
				_, ie = item.DeserializeI8()
			case "i16":
				_, ie = item.DeserializeI16()
			case "i32":
				_, ie = item.DeserializeI32()
			case "i64":
				_, ie = item.DeserializeI64()
			case "u8":
				_, ie = item.DeserializeU8()
			case "u16":
				_, ie = item.DeserializeU16()
			case "u32":
				_, ie = item.DeserializeU32()
			case "u64":
				_, ie = item.DeserializeU64()
			case "f32":
				_, ie = item.DeserializeF32()
			case "f64":
				_, ie = item.DeserializeF64()
			case "char":
				_, ie = item.DeserializeChar()
			case "string":
				_, ie = item.DeserializeString()
			case "unit":
				ie = item.DeserializeUnit()
			default:
				t.Fatalf("unknown type %q", tname)
			}
			var wantOK bool
			_ = json.Unmarshal(row["ok"], &wantOK)
			var wantErr *string
			_ = json.Unmarshal(row["err"], &wantErr)
			if (ie == nil) != wantOK {
				t.Errorf("row %d typed(%s,%s) ok=%v want=%v (err=%v wantErr=%v)", i, tname, vname, ie == nil, wantOK, ie, wantErr)
				diffs++
			} else if ie != nil && wantErr != nil && ie.Error() != *wantErr {
				t.Errorf("row %d typed(%s,%s)\n  got:  %q\n  want: %q", i, tname, vname, ie.Error(), *wantErr)
				diffs++
			}
		default:
			t.Fatalf("unknown case %q", c)
		}
	}
	if diffs > 0 {
		t.Fatalf("%d command fixture differences", diffs)
	}
}

func TestIPCChannelFixture(t *testing.T) {
	rows := readJSONLGz(t, "ipc_channel.jsonl.gz", 33)
	makeJSONLen := func(n int) InvokeResponseBody {
		return NewInvokeResponseBodyJSON(`"` + strings.Repeat("a", n-2) + `"`)
	}
	repeatByte := func(b byte, n int) InvokeResponseBody {
		buf := make([]byte, n)
		for i := range buf {
			buf[i] = b
		}
		return NewInvokeResponseBodyRaw(buf)
	}

	for i, row := range rows {
		c := mustStr(t, row["case"])
		switch c {
		case "parse_id":
			in := mustStr(t, row["input"])
			var wantOK bool
			_ = json.Unmarshal(row["from_str_ok"], &wantOK)
			_, err := ParseJavaScriptChannelID(in)
			if (err == nil) != wantOK {
				t.Fatalf("row %d parse_id(%q) ok=%v want=%v", i, in, err == nil, wantOK)
			}
			var wantErr *string
			_ = json.Unmarshal(row["from_str_err"], &wantErr)
			if err != nil && (wantErr == nil || err.Error() != *wantErr) {
				t.Fatalf("row %d parse_id(%q) err=%q want=%v", i, in, err.Error(), wantErr)
			}
			var wantSerdeOK bool
			_ = json.Unmarshal(row["serde_ok"], &wantSerdeOK)
			var id JavaScriptChannelID
			encoded, _ := json.Marshal(in)
			sErr := json.Unmarshal(encoded, &id)
			if (sErr == nil) != wantSerdeOK {
				t.Fatalf("row %d parse_id(%q) serde ok=%v want=%v (err=%v)", i, in, sErr == nil, wantSerdeOK, sErr)
			}
			var wantSerdeErr *string
			_ = json.Unmarshal(row["serde_err"], &wantSerdeErr)
			if sErr != nil && (wantSerdeErr == nil || sErr.Error() != *wantSerdeErr) {
				t.Fatalf("row %d parse_id(%q) serde err=%q want=%v", i, in, sErr.Error(), wantSerdeErr)
			}
		case "serialize_channel":
			ch := NewChannel(func(InvokeResponseBody) error { return nil })
			b, err := json.Marshal(ch)
			if err != nil {
				t.Fatalf("marshal channel: %v", err)
			}
			want := fmt.Sprintf(`"__CHANNEL__:%d"`, ch.ID())
			if string(b) != want {
				t.Fatalf("marshal channel got %s want %s", b, want)
			}
		case "channel_on":
			name := mustStr(t, row["name"])
			fw := newFakeWebview("main", NewChannelDataIpcQueue())
			var icCount int
			var payloads []InvokeResponseBody
			switch name {
			case "json_thresholds":
				payloads = []InvokeResponseBody{makeJSONLen(2), makeJSONLen(8191), makeJSONLen(8192), makeJSONLen(8193)}
			case "raw_thresholds":
				payloads = []InvokeResponseBody{
					NewInvokeResponseBodyRaw(nil),
					NewInvokeResponseBodyRaw([]byte{0, 1, 255}),
					repeatByte(7, 1023),
					repeatByte(8, 1024),
					repeatByte(9, 1025),
				}
			case "closed_webview_large":
				fw.registered.Store(false)
				payloads = []InvokeResponseBody{makeJSONLen(10), makeJSONLen(8192), repeatByte(1, 1024)}
			case "interceptor_alternating":
				fw.interceptor = func(_ Webview, _ CallbackFn, idx int, _ InvokeResponseBody) bool {
					icCount++
					return idx%2 == 0
				}
				payloads = []InvokeResponseBody{makeJSONLen(5), makeJSONLen(6), makeJSONLen(7)}
			default:
				t.Fatalf("unknown channel_on %q", name)
			}
			id, _ := ParseJavaScriptChannelID("__CHANNEL__:77")
			ch := id.ChannelOn(fw)
			for _, p := range payloads {
				if err := ch.Send(p); err != nil {
					t.Fatalf("send %s: %v", name, err)
				}
			}
			ch.Close()
			var wantEvals []string
			_ = json.Unmarshal(row["evals"], &wantEvals)
			if !reflect.DeepEqual(fw.getEvals(), wantEvals) {
				t.Fatalf("channel_on %s evals mismatch:\ngot:  %v\nwant: %v", name, fw.getEvals(), wantEvals)
			}
			var wantIC int
			_ = json.Unmarshal(row["intercept_count"], &wantIC)
			if icCount != wantIC {
				t.Fatalf("channel_on %s intercept_count=%d want %d", name, icCount, wantIC)
			}
		case "from_callback_fn":
			fw := newFakeWebview("main", NewChannelDataIpcQueue())
			ch := ChannelFromCallbackFn(fw, 55)
			_ = ch.Send(makeJSONLen(10))
			_ = ch.Send(makeJSONLen(8191))
			_ = ch.Send(makeJSONLen(8192))
			_ = ch.Send(NewInvokeResponseBodyRaw([]byte{1, 2, 255}))
			_ = ch.Send(repeatByte(5, 1023))
			_ = ch.Send(repeatByte(6, 1024))
			ch.Close()
			var wantEvals []string
			_ = json.Unmarshal(row["evals"], &wantEvals)
			if !reflect.DeepEqual(fw.getEvals(), wantEvals) {
				t.Fatalf("from_callback_fn mismatch:\ngot:  %v\nwant: %v", fw.getEvals(), wantEvals)
			}
		case "fetch_header":
			name := mustStr(t, row["name"])
			hdr := make(http.Header)
			switch name {
			case "missing_header":
			case "non_numeric":
				hdr.Set(ChannelIDHeaderName, "abc")
			case "non_ascii_to_str":
				hdr.Set(ChannelIDHeaderName, "0\x80")
			case "plus_zero":
				hdr.Set(ChannelIDHeaderName, "+0")
			case "zero":
				hdr.Set(ChannelIDHeaderName, "0")
			case "negative":
				hdr.Set(ChannelIDHeaderName, "-1")
			case "overflow":
				hdr.Set(ChannelIDHeaderName, "4294967296")
			case "tab_invalid":
				hdr.Set(ChannelIDHeaderName, "0\t")
			case "space_invalid":
				hdr.Set(ChannelIDHeaderName, " 0")
			default:
				t.Fatalf("unknown fetch_header %q", name)
			}
			var wantID *uint32
			_ = json.Unmarshal(row["parsed_id"], &wantID)
			fw := newFakeWebview("main", NewChannelDataIpcQueue())
			_, err := Fetch(fw, hdr, fw.queue)
			if wantID == nil {
				if err == nil || err.Error() != "missing channel id header" {
					t.Fatalf("fetch_header %s got err=%v want missing channel id header", name, err)
				}
			} else {
				if err == nil || err.Error() != "data not found" {
					t.Fatalf("fetch_header %s got err=%v want data not found", name, err)
				}
			}
		default:
			t.Fatalf("unknown case %q", c)
		}
	}
}

func TestIPCCapabilityBuilderFixture(t *testing.T) {
	rows := readJSONLGz(t, "ipc_capability_builder.jsonl.gz", 4)
	for _, row := range rows {
		name := mustStr(t, row["case"])
		var b *CapabilityBuilder
		var err error
		switch name {
		case "empty":
			b = NewCapabilityBuilder("empty-cap")
		case "remote_local_false":
			b = NewCapabilityBuilder("remote-cap").
				Remote("https://example.com/*").
				Remote("https://sub.example.com").
				Local(false)
		case "windows_webviews":
			b = NewCapabilityBuilder("win-cap").
				Window("main").
				Windows([]string{"a", "b"}).
				Webview("wv1").
				Webviews([]string{"wv2", "wv3"})
		case "permissions_and_platforms":
			b = NewCapabilityBuilder("full-cap")
			if b, err = b.Permission("core:default"); err != nil {
				t.Fatal(err)
			}
			if b, err = b.PermissionScoped(
				"fs:allow-read",
				[]any{map[string]any{"path": "$HOME/*"}, 123},
				[]any{map[string]any{"path": "$HOME/.ssh/*"}},
			); err != nil {
				t.Fatal(err)
			}
			if b, err = b.PermissionScoped("empty-scope", nil, nil); err != nil {
				t.Fatal(err)
			}
			b = b.Platform(acl.TargetMacOS).Platforms([]acl.Target{acl.TargetWindows, acl.TargetLinux})
		default:
			t.Fatalf("unknown case %q", name)
		}
		cf, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, err := json.Marshal(cf.Capability)
		if err != nil {
			t.Fatal(err)
		}
		var gotObj, wantObj any
		_ = json.Unmarshal(gotBytes, &gotObj)
		_ = json.Unmarshal(row["capability"], &wantObj)
		if !reflect.DeepEqual(gotObj, wantObj) {
			t.Fatalf("capability %s mismatch:\ngot:  %s\nwant: %s", name, gotBytes, row["capability"])
		}
	}
}

func TestChannelConcurrencyCloseAndTeardown(t *testing.T) {
	// 1. Concurrent sends across 16 goroutines, double Close, plain copy sharing closed flag, Clone after Close.
	fw := newFakeWebview("main", NewChannelDataIpcQueue())
	id, _ := ParseJavaScriptChannelID("__CHANNEL__:99")
	root := id.ChannelOn(fw)
	copyOfRoot := root // plain copy shares closed flag!

	const workers = 16
	const perWorker = 50
	var wg sync.WaitGroup
	wg.Add(workers)
	for g := 0; g < workers; g++ {
		cl := root.Clone()
		if cl.IsZero() {
			t.Fatal("clone on live channel returned zero handle")
		}
		go func(c Channel, gid int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := c.Send(NewInvokeResponseBodyJSON(fmt.Sprintf("%d", gid*1000+i))); err != nil {
					t.Errorf("send failed: %v", err)
				}
			}
			c.Close()
			c.Close() // double close is a no-op
			if err := c.Send(NewInvokeResponseBodyJSON("0")); !errors.Is(err, ErrChannelClosed) {
				t.Errorf("send after close = %v, want ErrChannelClosed", err)
			}
		}(cl, g)
	}
	wg.Wait()

	// Closing both plain copies decrements refCount exactly once and emits the single end message.
	var closeWG sync.WaitGroup
	closeWG.Add(2)
	go func() { defer closeWG.Done(); root.Close() }()
	go func() { defer closeWG.Done(); copyOfRoot.Close() }()
	closeWG.Wait()

	if !root.Clone().IsZero() {
		t.Fatal("clone after final Close must return zero Channel")
	}
	if err := root.Send(NewInvokeResponseBodyJSON("1")); !errors.Is(err, ErrChannelClosed) {
		t.Fatalf("send on closed root = %v, want ErrChannelClosed", err)
	}

	evals := fw.getEvals()
	wantTotal := workers*perWorker + 1
	if len(evals) != wantTotal {
		t.Fatalf("eval count = %d, want %d", len(evals), wantTotal)
	}
	seen := make([]bool, workers*perWorker)
	for _, ev := range evals[:wantTotal-1] {
		idxPos := strings.Index(ev, "index: ")
		if idxPos < 0 {
			t.Fatalf("missing index in %q", ev)
		}
		var idx int
		if _, err := fmt.Sscanf(ev[idxPos:], "index: %d }", &idx); err != nil {
			t.Fatalf("parse index in %q: %v", ev, err)
		}
		if idx < 0 || idx >= len(seen) || seen[idx] {
			t.Fatalf("duplicate or out-of-range index %d", idx)
		}
		seen[idx] = true
	}
	wantEnd := fmt.Sprintf("window.__TAURI_INTERNALS__.runCallback(99, { end: true, index: %d })", workers*perWorker)
	if evals[wantTotal-1] != wantEnd {
		t.Fatalf("last eval = %q, want %q", evals[wantTotal-1], wantEnd)
	}

	// 2. Webview teardown & label reuse (ported from channel.rs tests).
	q := NewChannelDataIpcQueue()
	oldWV := newFakeWebview("main", q)
	oldCh := id.ChannelOn(oldWV)
	large := NewInvokeResponseBodyRaw(make([]byte, MaxRawDirectExecuteThreshold))
	if err := oldCh.Send(large); err != nil {
		t.Fatal(err)
	}
	if q.Len("main") != 1 {
		t.Fatalf("len=%d want 1", q.Len("main"))
	}
	oldWV.registered.Store(false)
	q.RemoveWebviewEntries("main")
	if q.Len("main") != 0 {
		t.Fatalf("len after purge=%d want 0", q.Len("main"))
	}
	_ = oldCh.Send(large)
	if q.Len("main") != 0 {
		t.Fatalf("closed webview queued entry: len=%d", q.Len("main"))
	}
	newWV := newFakeWebview("main", q)
	newCh := id.ChannelOn(newWV)
	_ = oldCh.Send(large)
	if q.Len("main") != 0 {
		t.Fatalf("old channel leaked into reused label: len=%d", q.Len("main"))
	}
	_ = newCh.Send(large)
	if q.Len("main") != 1 {
		t.Fatalf("new channel did not queue: len=%d", q.Len("main"))
	}
	oldCh.Close()
	newCh.Close()
}

func TestChannelQueueUpstreamTests(t *testing.T) {
	// queue_entries_are_scoped_to_the_owning_webview
	q := NewChannelDataIpcQueue()
	id := q.Insert("main", NewInvokeResponseBodyJSON("{}"))
	if _, ok := q.Remove("settings", id); ok {
		t.Fatal("foreign webview fetched entry")
	}
	if _, ok := q.Remove("main", id); !ok {
		t.Fatal("owner failed to fetch entry")
	}
	if _, ok := q.Remove("main", id); ok {
		t.Fatal("entry fetched twice")
	}

	// ids_are_scoped_per_webview
	a := q.Insert("a", NewInvokeResponseBodyJSON("1"))
	b := q.Insert("b", NewInvokeResponseBodyJSON("2"))
	if a != b {
		t.Fatalf("expected same initial id per webview: a=%d b=%d", a, b)
	}
	if _, ok := q.Remove("b", a); !ok {
		t.Fatal("b failed to remove")
	}
	if _, ok := q.Remove("a", a); !ok {
		t.Fatal("a failed to remove")
	}

	// purge_removes_only_the_closed_webview_entries
	a2 := q.Insert("a", NewInvokeResponseBodyJSON("1"))
	b2 := q.Insert("b", NewInvokeResponseBodyJSON("2"))
	q.RemoveWebviewEntries("a")
	if _, ok := q.Remove("a", a2); ok {
		t.Fatal("a entry survived purge")
	}
	if _, ok := q.Remove("b", b2); !ok {
		t.Fatal("b entry was purged")
	}

	// insert_is_skipped_for_dead_webviews
	q2 := NewChannelDataIpcQueue()
	if _, ok := q2.InsertIf("a", NewInvokeResponseBodyJSON("1"), func() bool { return false }); ok {
		t.Fatal("inserted for dead webview")
	}
	if q2.TotalWebviews() != 0 {
		t.Fatalf("dead webview created map entry: %d", q2.TotalWebviews())
	}

	// Wrapping uint32 id skips live occupied entry.
	q3 := NewChannelDataIpcQueue()
	q3.queues["w"] = &webviewChannelDataQueue{
		nextID:  math.MaxUint32,
		entries: map[uint32]InvokeResponseBody{math.MaxUint32: NewInvokeResponseBodyJSON("hold")},
	}
	gotID, ok := q3.InsertIf("w", NewInvokeResponseBodyJSON("new"), func() bool { return true })
	if !ok || gotID != 0 {
		t.Fatalf("wraparound got (%d,%v) want (0,true)", gotID, ok)
	}
}

func TestInvokeResolverConcurrencyAndReentry(t *testing.T) {
	fw := newFakeWebview("main", NewChannelDataIpcQueue())
	var callCount atomic.Int32
	var res InvokeResolver
	var reenterErr error
	res = NewInvokeResolver(fw, func(_ Webview, _ string, _ InvokeResponse, _, _ CallbackFn) {
		callCount.Add(1)
		reenterErr = res.Reject("reenter")
	}, "cmd", 1, 2)

	var wg sync.WaitGroup
	var okCount atomic.Int32
	for i := 0; i < 16; i++ {
		cl := res.Clone()
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := cl.ResolveAny("ok"); err == nil {
				okCount.Add(1)
			} else if !errors.Is(err, ErrResolverConsumed) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if callCount.Load() != 1 || okCount.Load() != 1 {
		t.Fatalf("callCount=%d okCount=%d want 1/1", callCount.Load(), okCount.Load())
	}
	if !errors.Is(reenterErr, ErrResolverConsumed) {
		t.Fatalf("reenterErr=%v want ErrResolverConsumed", reenterErr)
	}

	// Unanswered resolver sends nothing.
	var neverCalled bool
	_ = NewInvokeResolver(fw, func(_ Webview, _ string, _ InvokeResponse, _, _ CallbackFn) {
		neverCalled = true
	}, "abandoned", 1, 2)
	if neverCalled {
		t.Fatal("abandoned resolver fired responder")
	}

	// RespondAsync completes through ReturnTask.
	done := make(chan string, 1)
	ar := NewInvokeResolver(fw, func(_ Webview, cmd string, resp InvokeResponse, _, _ CallbackFn) {
		done <- cmd + ":" + resp.Ok.JSON
	}, "async_cmd", 3, 4)
	ar.RespondAsync(func() (IpcResponse, *InvokeError) {
		return NewResponse(NewInvokeResponseBodyJSON("42")), nil
	})
	if got := <-done; got != "async_cmd:42" {
		t.Fatalf("RespondAsync got %q want async_cmd:42", got)
	}
}

func TestCapabilityBuilderErrorsAndRaw(t *testing.T) {
	b := NewCapabilityBuilder("cap")
	if _, err := b.Permission("tauri-plugin-bad"); err == nil {
		t.Fatal("expected invalid permission error")
	}
	if _, err := b.PermissionScoped("bad identifier", []any{1}, nil); err == nil {
		t.Fatal("expected invalid scoped permission error")
	}
	if _, err := b.PermissionScoped("core:default", []any{make(chan int)}, nil); err == nil {
		t.Fatal("expected scope serialization error")
	}
	cf, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(cf.Capability.Permissions) != 0 {
		t.Fatalf("failed calls mutated builder: %+v", cf.Capability.Permissions)
	}
	rawCF, err := RawRuntimeCapability(`{"identifier":"raw-cap","permissions":["core:default"]}`).Build()
	if err != nil || rawCF.Capability.Identifier != "raw-cap" {
		t.Fatalf("RawRuntimeCapability got (%+v, %v)", rawCF, err)
	}
	if _, err := RawRuntimeCapability(`{not json`).Build(); err == nil {
		t.Fatal("expected invalid capability error")
	}
}

func TestCommandAdditionalHelpers(t *testing.T) {
	fw := newFakeWebview("main", NewChannelDataIpcQueue())
	fw.state = "state-obj"
	msg := NewInvokeMessage(fw, "extra", NewInvokeBodyJSON(json.RawMessage(`{"b":[1,255],"s":"hi","m":{"k":1}}`)), http.Header{"X-A": {"1"}})
	cloned := msg.Clone()
	if cloned.Command() != "extra" || cloned.State() != "state-obj" || cloned.StateRef() != "state-obj" || cloned.Headers().Get("X-A") != "1" {
		t.Fatalf("unexpected cloned message: %+v", cloned)
	}
	if req, err := RequestFromCommand(CommandItem{Name: "extra", Message: &msg}); err != nil || req.Headers().Get("X-A") != "1" || req.Body().Kind != InvokeBodyJSON {
		t.Fatalf("RequestFromCommand got (%+v, %v)", req, err)
	}
	if cloned.Webview() == nil || cloned.WebviewRef() == nil {
		t.Fatal("expected non-nil webview from message")
	}
	if body, err := NewInvokeResponseBodyJSON("1").Body(); err != nil || body.JSON != "1" {
		t.Fatalf("InvokeResponseBody.Body got (%+v, %v)", body, err)
	}
	if rawAny, ie := (CommandItem{Name: "extra", Key: "s", Message: &msg}).DeserializeAny(); ie != nil || string(rawAny) != `"hi"` {
		t.Fatalf("DeserializeAny got (%s, %v)", rawAny, ie)
	}
	chMsg := NewInvokeMessage(fw, "ch_cmd", NewInvokeBodyJSON(json.RawMessage(`{"cb":"__CHANNEL__:5"}`)), nil)
	chFromCmd, chErr := ChannelFromCommand(CommandItem{Name: "ch_cmd", Key: "cb", Message: &chMsg})
	if chErr != nil || chFromCmd.ID() != 5 {
		t.Fatalf("ChannelFromCommand got (%+v, %v)", chFromCmd, chErr)
	}
	chFromCmd.Close()
	// Exercise Respond, Resolve, InvokeError, RespondAsyncSerialized.
	var lastResp string
	makeR := func(cmd string) InvokeResolver {
		return NewInvokeResolver(fw, func(_ Webview, c string, r InvokeResponse, _, _ CallbackFn) {
			if r.IsErr {
				lastResp = c + ":err:" + r.Err.Error()
			} else {
				lastResp = c + ":ok:" + r.Ok.JSON
			}
		}, cmd, 1, 2)
	}
	if err := makeR("r1").Respond(NewResponse(NewInvokeResponseBodyJSON("1")), nil); err != nil || lastResp != "r1:ok:1" {
		t.Fatalf("Respond got (%q, %v)", lastResp, err)
	}
	if err := makeR("r2").Resolve(NewResponse(NewInvokeResponseBodyJSON("2"))); err != nil || lastResp != "r2:ok:2" {
		t.Fatalf("Resolve got (%q, %v)", lastResp, err)
	}
	if err := makeR("r3").InvokeError(InvokeErrorFromString("boom")); err != nil || lastResp != "r3:err:boom" {
		t.Fatalf("InvokeError got (%q, %v)", lastResp, err)
	}
	serDone := make(chan string, 1)
	NewInvokeResolver(fw, func(_ Webview, c string, r InvokeResponse, _, _ CallbackFn) {
		serDone <- c + ":" + r.Ok.JSON
	}, "r4", 1, 2).RespondAsyncSerialized(func() (InvokeResponseBody, *InvokeError) {
		return NewInvokeResponseBodyJSON("9"), nil
	})
	if got := <-serDone; got != "r4:9" {
		t.Fatalf("RespondAsyncSerialized got %q want r4:9", got)
	}
	bItem := CommandItem{Name: "extra", Key: "b", Message: &msg}
	if bs, ie := bItem.DeserializeBytes(); ie != nil || !reflect.DeepEqual(bs, []byte{1, 255}) {
		t.Fatalf("DeserializeBytes got (%v, %v)", bs, ie)
	}
	if seq, ie := bItem.DeserializeSeq(); ie != nil || len(seq) != 2 {
		t.Fatalf("DeserializeSeq got (%v, %v)", seq, ie)
	}
	mItem := CommandItem{Name: "extra", Key: "m", Message: &msg}
	if mp, ie := mItem.DeserializeMap(); ie != nil || len(mp) != 1 {
		t.Fatalf("DeserializeMap got (%v, %v)", mp, ie)
	}
	var obj struct {
		K int `json:"k"`
	}
	if ie := CommandArgFromJSON(mItem, &obj); ie != nil || obj.K != 1 {
		t.Fatalf("CommandArgFromJSON got (%+v, %v)", obj, ie)
	}
	if ie := (CommandItem{Name: "extra", Key: "missing", Message: &msg}).DeserializeIgnoredAny(); ie == nil {
		t.Fatal("DeserializeIgnoredAny must fail on missing key")
	}
	if got := string(NewInvokeBodyRaw([]byte{0, 255}).IntoJSON()); got != "[0,255]" {
		t.Fatalf("IntoJSON got %s want [0,255]", got)
	}
	if _, err := (InvokeBody{Kind: InvokeBodyJSON, JSON: json.RawMessage("{bad")}).ToResponseBody(); err == nil {
		t.Fatal("expected JSON error on invalid InvokeBody")
	}
}

func TestResolveJSONBothTransports(t *testing.T) {
	w := newFakeWebview("main", NewChannelDataIpcQueue())
	req := InvokeRequest{Command: "test", Callback: 1, Error: 2}
	for _, scheme := range []bool{false, true} {
		for _, text := range []string{"", `{"msg":"ok","value":2.00}`} {
			var reply ProtocolReply
			var r InvokeResolver
			var reentry error
			receive := func(result ProtocolReply) {
				reply = result
				reentry = r.Reject("later")
			}
			if scheme {
				r = NewProtocolResolver(w, req, receive)
			} else {
				r = NewInvokeResolver(w, func(view Webview, cmd string, result InvokeResponse, success, failure CallbackFn) {
					if view != w || cmd != "test" || success != 1 || failure != 2 || result.Ok.Kind != InvokeResponseBodyJSON || result.IsErr {
						t.Fatal("unexpected callback")
					}
					receive(ProtocolReply{Body: ProtocolBody{Data: []byte(result.Ok.JSON)}})
				}, req.Command, 1, 2)
			}
			data := []byte(text)
			if err := r.Clone().ResolveJSON(data); err != nil {
				t.Fatal(err)
			}
			clear(data)
			if text == "" {
				text = "null"
			}
			if reply.IsErr || reply.Body.Raw || string(reply.Body.Data) != text || !errors.Is(reentry, ErrResolverConsumed) {
				t.Errorf("scheme %v: %#v, reentry %v", scheme, reply, reentry)
			}
			if err := r.ResolveJSON(nil); !errors.Is(err, ErrResolverConsumed) {
				t.Fatalf("second reply: %v", err)
			}
		}
	}
	if err := (InvokeResolver{}).ResolveJSON(nil); !errors.Is(err, ErrResolverConsumed) {
		t.Errorf("zero resolver: %v", err)
	}
}

func TestProtocolResolverRaces(t *testing.T) {
	w := newFakeWebview("main", NewChannelDataIpcQueue())
	var calls, ok atomic.Int32
	r := NewProtocolResolver(w, InvokeRequest{Command: "echo"}, func(reply ProtocolReply) {
		calls.Add(1)
		data := string(reply.Body.Data)
		switch {
		case reply.IsErr:
			if data != `"err"` {
				t.Errorf("error %s", data)
			}
		case reply.Body.Raw:
			if data != "raw" {
				t.Errorf("raw %s", data)
			}
		default:
			if data != `"bytes"` && data != `"json"` {
				t.Errorf("json %s", data)
			}
		}
	})
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			c := r.Clone()
			var err error
			switch i % 4 {
			case 0:
				err = c.ResolveJSON([]byte(`"bytes"`))
			case 1:
				err = c.ResolveAny("json")
			case 2:
				err = c.Resolve(NewInvokeResponseBodyRaw([]byte("raw")))
			case 3:
				err = c.Reject("err")
			}
			if err == nil {
				ok.Add(1)
			} else if !errors.Is(err, ErrResolverConsumed) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || ok.Load() != 1 {
		t.Fatalf("calls %d accepted %d", calls.Load(), ok.Load())
	}
}

func BenchmarkProtocolJSONResponse(b *testing.B) {
	w := newFakeWebview("main", NewChannelDataIpcQueue())
	for _, n := range []int{16, 65536, 1048576} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			data := []byte(`"` + strings.Repeat("a", n) + `"`)
			var got []byte
			reply := func(r ProtocolReply) { got = r.Body.Data }
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				resolver := NewProtocolResolver(w, InvokeRequest{Command: "echo"}, reply)
				if err := resolver.ResolveJSON(data); err != nil {
					b.Fatal(err)
				}
			}
			if len(got) != len(data) {
				b.Fatal("reply missing")
			}
		})
	}
}

func TestCommandMissingElement(t *testing.T) {
	type Single struct{ Field string }
	type Pair struct {
		A string
		B string
	}
	for _, tc := range []struct {
		values []any
		dst    any
		want   string
	}{
		{[]any{}, new(Single), "invalid length 0, expected struct Single with 1 element"},
		{[]any{"x"}, new(Pair), "invalid length 1, expected struct Pair with 2 elements"},
		{[]any{false}, new(Pair), "invalid type: boolean `false`, expected a string"},
	} {
		if err := DecodeValue(tc.values, tc.dst); err == nil || err.Error() != tc.want {
			t.Errorf("got %v; want %v", err, tc.want)
		}
	}
}
