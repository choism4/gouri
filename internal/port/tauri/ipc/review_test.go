// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type failedBody struct{}

func (failedBody) Body() (InvokeResponseBody, error) {
	return InvokeResponseBody{}, errors.New("bad body")
}

func resolverProbe() (InvokeResolver, chan InvokeResponse) {
	done := make(chan InvokeResponse, 2)
	return NewInvokeResolver(nil, func(_ Webview, _ string, r InvokeResponse, _, _ CallbackFn) { done <- r }, "cmd", 1, 2), done
}

type logProbe struct {
	slog.Handler
	seen chan string
}

func (p logProbe) Handle(_ context.Context, r slog.Record) error { p.seen <- r.Message; return nil }

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for callback")
	}
	var zero T
	return zero
}

func TestResolverFailures(t *testing.T) {
	e := InvokeErrorFromString("reason")
	for _, v := range []any{errors.New("reason"), e, &e} {
		r, ch := resolverProbe()
		if err := r.Reject(v); err != nil {
			t.Fatal(err)
		}
		if got := receive(t, ch); !got.IsErr || string(got.Err.Value) != `"reason"` {
			t.Fatal(got)
		}
	}
	if got := InvokeResponseFromResult(failedBody{}, nil); !got.IsErr || got.Err.Error() != "bad body" {
		t.Fatal(got)
	}
	r, ch := resolverProbe()
	r.RespondAsyncSerialized(func() (InvokeResponseBody, *InvokeError) { return InvokeResponseBody{}, &e })
	if got := receive(t, ch); !got.IsErr || got.Err.Error() != "reason" {
		t.Fatal(got)
	}
	if got := InvokeResponseFromError(InvokeError{}); string(got.Err.Value) != "null" {
		t.Fatal(got)
	}
	if b, err := (Response{}).Body(); err != nil || b.JSON != "null" {
		t.Fatal(b, err)
	}
}

func TestAsyncPanicLeavesPromisePending(t *testing.T) {
	old := slog.Default()
	defer slog.SetDefault(old)
	seen := make(chan string, 8)
	slog.SetDefault(slog.New(logProbe{slog.NewTextHandler(io.Discard, nil), seen}))
	for _, serialized := range []bool{false, true} {
		r, ch := resolverProbe()
		if serialized {
			r.RespondAsyncSerialized(func() (InvokeResponseBody, *InvokeError) { panic("panic") })
		} else {
			r.RespondAsync(func() (IpcResponse, *InvokeError) { panic("panic") })
		}
		if !strings.Contains(receive(t, seen), "panicked") {
			t.Fatal("missing panic log")
		}
		if len(ch) != 0 {
			t.Fatal("promise was settled")
		}
		if err := r.ResolveAny(1); err != nil {
			t.Fatal(err)
		}
		r.RespondAsync(func() (IpcResponse, *InvokeError) { return nil, nil })
		if !strings.Contains(receive(t, seen), "failed") {
			t.Fatal("missing consumed resolver log")
		}
	}
}
func TestCapabilitySnapshot(t *testing.T) {
	b := NewCapabilityBuilder("a").Remote("good").Window("main").Webview("one").Platform("linux")
	if _, err := b.PermissionScoped("p:allow-x", []any{map[string]any{"bytes": []byte{1, 2}}}, []any{"no"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PermissionScoped("p:allow-y", nil, []any{make(chan int)}); err == nil {
		t.Fatal("invalid deny scope")
	}
	f, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	b.Remote("other").Platform("windows")
	c := f.Capability
	if !c.Local || len(c.Remote.URLs) != 1 || len(*c.Platforms) != 1 || len(c.Permissions) != 1 {
		t.Fatal("built capability changed")
	}
	c.Windows[0] = "w"
	c.Webviews[0] = "v"
	c.Remote.URLs[0] = "changed"
	(*c.Platforms)[0] = "other"
	scope := c.Permissions[0].Scope
	(*scope.Allow)[0].Map["bytes"].List[0] = acl.NullValue()
	(*scope.Deny)[0] = acl.NullValue()
	g, _ := b.Build()
	x := g.Capability
	s := x.Permissions[0].Scope
	if x.Windows[0] != "main" || x.Webviews[0] != "one" || x.Remote.URLs[0] != "good" || (*x.Platforms)[0] != "linux" || (*s.Allow)[0].Map["bytes"].List[0].Kind != acl.ValueNumber || (*s.Deny)[0].String != "no" {
		t.Fatal("builder shares snapshot storage")
	}
}

func TestSendPinsLastHandle(t *testing.T) {
	for _, value := range []bool{false, true} {
		entered, finish, dropped := make(chan struct{}), make(chan struct{}), make(chan struct{})
		ch := newChannelWithID(91, func(b InvokeResponseBody) error { close(entered); <-finish; return nil }, func() { close(dropped) })
		result := make(chan error, 1)
		go func() {
			if value {
				result <- ch.SendValue("x")
			} else {
				result <- ch.Send(InvokeResponseBody{})
			}
		}()
		receive(t, entered)
		ch.Close()
		if err := ch.SendValue(true); !errors.Is(err, ErrChannelClosed) {
			t.Fatal(err)
		}
		select {
		case <-dropped:
			t.Fatal("dropped during send")
		default:
		}
		close(finish)
		if err := receive(t, result); err != nil {
			t.Fatal(err)
		}
		receive(t, dropped)
	}
}

func TestMobileChannelRegistration(t *testing.T) {
	var reg mobileChannelRegistry
	drop := make(chan struct{})
	ch := newChannelWithID(73, nil, func() { reg.lookup(73).Close(); close(drop) })
	reg.register(ch)
	ch.Close()
	retained := reg.lookup(73)
	replacement := newChannelWithID(73, nil, nil)
	reg.register(replacement)
	replacement.Close()
	select {
	case <-drop:
		t.Fatal("lost lookup reference")
	default:
	}
	retained.Close()
	receive(t, drop)
	reg.channels[73].Close()
}

func TestFetchIsolationAndDelivery(t *testing.T) {
	first := NewChannel(nil)
	second := NewChannel(nil)
	defer first.Close()
	defer second.Close()
	if first.ID() == second.ID() {
		t.Fatal("duplicate channel ID")
	}
	q := NewChannelDataIpcQueue()
	w := newFakeWebview("other", q)
	id := q.Insert("main", NewInvokeResponseBodyJSON("3"))
	h := http.Header{}
	h.Set(ChannelIDHeaderName, strconv.Itoa(int(id)))
	if _, err := Fetch(w, h, q); err == nil || q.Len("main") != 1 {
		t.Fatal("cross-webview fetch")
	}
	for _, s := range []string{"0\x00", "0\xff", "0\n"} {
		h.Set(ChannelIDHeaderName, s)
		if _, valid := channelHeader(h); valid {
			t.Fatal("invalid header bytes")
		}
		if _, err := Fetch(w, h, q); err == nil || err.Error() != "missing channel id header" {
			t.Fatal(err)
		}
	}
	w.registered.Store(false)
	large := NewInvokeResponseBodyRaw(make([]byte, MaxRawDirectExecuteThreshold))
	c := ChannelFromCallbackFn(w, 2)
	if err := c.Send(large); err != nil || q.Len("other") != 0 || len(w.getEvals()) != 0 {
		t.Fatal("dead webview received data")
	}
	c.Close()
	w.registered.Store(true)
	w.queue = nil
	for _, c := range []Channel{ChannelFromCallbackFn(w, 2), (JavaScriptChannelID{Callback: 3}).ChannelOn(w)} {
		if !errors.Is(c.Send(large), ErrMissingChannelQueue) {
			t.Fatal("nil queue")
		}
		c.Close()
	}
}

func arg(data string) CommandItem {
	m := NewInvokeMessage(nil, "test", NewInvokeBodyJSON([]byte(data)), nil)
	return CommandItem{Name: "test", Key: "a", Message: &m}
}

func TestCommandItemInteger128(t *testing.T) {
	for _, tt := range []struct {
		dst  any
		name string
	}{{new(serdejson.Int128), "i128"}, {new(serdejson.Uint128), "u128"}} {
		for _, body := range []string{`{}`, `{"a":0}`} {
			err := CommandArgFromJSON(arg(body), tt.dst)
			if err == nil || !strings.HasSuffix(err.Error(), tt.name+" is not supported") {
				t.Error(body, err)
			}
		}
	}
	var dst []serdejson.Int128
	if err := CommandArgFromJSON(arg(`{"a":[-1,18446744073709551615]}`), &dst); err != nil || len(dst) != 2 || dst[0].String() != "-1" || dst[1].String() != "18446744073709551615" {
		t.Fatal(dst, err)
	}
}

func TestCommandVisitors(t *testing.T) {
	type args struct {
		Path string  `json:"path"`
		N    int32   `json:"n"`
		Opt  *string `json:"opt"`
	}
	var a args
	for _, s := range []string{`{"path":"p","n":1,"PATH":"evil"}`, `["p",1,null]`, `{"path":"a","path":"p","n":1}`} {
		if err := CommandArgFromJSON(arg(`{"a":`+s+`}`), &a); err != nil || a.Path != "p" || a.N != 1 {
			t.Fatal(s, err)
		}
	}
	for _, s := range []string{`["p",1]`, `{}`, `null`, `{"PATH":"x","N":1}`, `{"path":null,"n":1}`, `{"path":"x"}`, `{"path":"x","n":-0}`} {
		if err := CommandArgFromJSON(arg(`{"a":`+s+`}`), &a); err == nil || a.Path != "p" {
			t.Fatal(s, err)
		}
	}
	var opt *int32 = new(int32)
	if e := CommandArgFromJSON(arg("{}"), &opt); e != nil || opt != nil {
		t.Fatal(e)
	}
	var channel struct {
		Ch JavaScriptChannelID `json:"ch"`
	}
	if e := CommandArgFromJSON(arg(`{"a":{}}`), &channel); e == nil {
		t.Fatal("missing channel")
	}
	if _, e := ChannelFromCommand(arg(`{"a":"bad"}`)); e == nil {
		t.Fatal("bad channel ID")
	}
	for s, dst := range map[string]any{`["x",null]`: new([]string), `null`: new([]string), `{"x":null}`: new(map[string]int32), `""`: new([]byte), `[256]`: new([]byte)} {
		if err := CommandArgFromJSON(arg(`{"a":`+s+`}`), dst); err == nil {
			t.Fatal(s)
		}
	}
	if _, e := arg(`{"a":[256]}`).DeserializeBytes(); e == nil {
		t.Fatal("outside u8")
	}
	for s, want := range map[string]string{"1.0": "1.0", "1e-7": "1e-7", "18446744073709551616": "1.8446744073709552e+19", `"\u0000"`: `\0`, `"\u200b"`: `\u{200b}`} {
		if _, e := arg(`{"a":` + s + `}`).DeserializeBool(); e == nil || !strings.Contains(e.Error(), want) {
			t.Fatal(s, e)
		}
	}
	c := arg(`{"a":1}`)
	clone := c.Message.Clone()
	clone.Payload().JSON[0] = '!'
	if c.Message.Payload().JSON[0] != '{' {
		t.Fatal("shared payload")
	}
	b, err := MarshalIpcResponse([]any{[]byte{1, 2, 255}, math.NaN(), []int(nil)})
	if err != nil || b.JSON != "[[1,2,255],null,[]]" {
		t.Fatal(b, err)
	}
}

func TestQueuedBytesAreOwned(t *testing.T) {
	for _, viaID := range []bool{false, true} {
		q := NewChannelDataIpcQueue()
		w := newFakeWebview("w", q)
		var c Channel
		if viaID {
			c = (JavaScriptChannelID{Callback: 3}).ChannelOn(w)
		} else {
			c = ChannelFromCallbackFn(w, 3)
		}
		b := NewInvokeResponseBodyRaw(make([]byte, MaxRawDirectExecuteThreshold))
		b.Raw[0] = 11
		if err := c.Send(b); err != nil {
			t.Fatal(err)
		}
		b.Raw[0] = 22
		if err := c.SendValue(b); err != nil {
			t.Fatal(err)
		}
		b.Raw[0] = 33
		q.Insert("w", b)
		b.Raw[0] = 44
		for id, want := range []byte{11, 22, 33} {
			got, ok := q.Remove("w", uint32(id))
			if !ok || len(got.Raw) == 0 || got.Raw[0] != want {
				t.Fatalf("viaID=%t payload %d changed", viaID, id)
			}
		}
		c.Close()
	}
}

type borrowedBody []byte

func (b borrowedBody) Body() (InvokeResponseBody, error) {
	return InvokeResponseBody{Kind: InvokeResponseBodyRaw, Raw: b}, nil
}

func TestResolverOwnsRawBytes(t *testing.T) {
	for _, response := range []IpcResponse{
		InvokeResponseBody{Kind: InvokeResponseBodyRaw, Raw: []byte{1}},
		NewResponse(NewInvokeResponseBodyRaw([]byte{1})),
		borrowedBody{1},
	} {
		r, done := resolverProbe()
		if err := r.Resolve(response); err != nil {
			t.Fatal(err)
		}
		got := <-done
		if got.IsErr || got.Ok.Kind != InvokeResponseBodyRaw || len(got.Ok.Raw) != 1 || got.Ok.Raw[0] != 1 {
			t.Fatalf("%T: %#v", response, got)
		}
		got.Ok.Raw[0]++
		again, err := response.Body()
		if err != nil || again.Raw[0] != 1 {
			t.Fatalf("%T shared application bytes with the responder", response)
		}
	}
}

func TestBodySnapshots(t *testing.T) {
	b := NewInvokeResponseBodyRaw([]byte{1})
	r := NewResponse(b)
	var saved InvokeResponseBody
	c := NewChannel(func(v InvokeResponseBody) error { saved = v; return nil })
	defer c.Close()
	if err := c.Send(b); err != nil {
		t.Fatal(err)
	}
	reply := InvokeResponseFromResult(b, nil)
	m := NewInvokeMessage(nil, "", InvokeBody{Kind: InvokeBodyRaw, Raw: b.Raw}, nil)
	b.Raw[0] = 2
	first, _ := r.Body()
	first.Raw[0] = 3
	second, _ := r.Body()
	if second.Raw[0] != 1 || saved.Raw[0] != 1 || reply.Ok.Raw[0] != 1 || m.Payload().Raw[0] != 1 {
		t.Fatal("shared response bytes")
	}
}

func TestResponseVisitors(t *testing.T) {
	type item struct {
		Path string  `json:"path"`
		N    int32   `json:"n"`
		Opt  *string `json:"opt"`
	}
	x := item{Path: "old"}
	for _, raw := range []string{`{}`, `{"Path":"p","n":1}`, `{"path":null,"n":1}`, `{"path":"p","n":1,"\u006e":2}`, `["p",1]`, `{"path":"p","n":2147483648}`} {
		if NewInvokeResponseBodyJSON(raw).DeserializeInto(&x) == nil || x.Path != "old" {
			t.Fatalf("accepted or partially wrote %s", raw)
		}
	}
	for _, raw := range []string{`{"path":"p","n":1,"extra":2e999,"extra":2}`, `["p",1,null]`} {
		x = item{}
		if err := NewInvokeResponseBodyJSON(raw).DeserializeInto(&x); err != nil || x.Path != "p" || x.N != 1 || x.Opt != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	var data []byte
	for _, raw := range []string{`"AQI="`, `null`, `[256]`, `[1,null]`} {
		if NewInvokeResponseBodyJSON(raw).DeserializeInto(&data) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, body := range []InvokeResponseBody{NewInvokeResponseBodyJSON("[1,255]"), NewInvokeResponseBodyRaw([]byte{1, 255})} {
		var wide []uint16
		if err := body.DeserializeInto(&wide); err != nil || len(wide) != 2 || wide[1] != 255 {
			t.Fatal("integer sequence", err)
		}
		if body.DeserializeInto(new([1]byte)) == nil {
			t.Fatal("truncated sequence")
		}
	}
	v, err := NewInvokeBodyJSON([]byte(`{"n":1,"n":1e0}`)).ToResponseBody()
	if err != nil || v.JSON != `{"n":1.0}` {
		t.Fatal(v.JSON, err)
	}
}

func TestNestedResponseSelection(t *testing.T) {
	type item struct {
		Path string `json:"path"`
		Next *item  `json:"next"`
	}
	type envelope struct {
		Items []*item `json:"items"`
	}
	for _, raw := range []string{`{"path":"x","other":2e999}`, `{"path":"x","other":"\ud800"}`, `{"path":"x","next":{"path":"y","other":2e999}}`} {
		var ptr *item
		var list []item
		var env envelope
		var byKey map[string]item
		for _, c := range []struct {
			text string
			dst  any
		}{
			{raw, &ptr}, {"[" + raw + "]", &list}, {`{"items":[` + raw + "]}", &env}, {`{"id":` + raw + "}", &byKey}, {"[[" + raw + "]]", &env},
		} {
			if err := NewInvokeResponseBodyJSON(c.text).DeserializeInto(c.dst); err != nil {
				t.Fatalf("%s: %v", c.text, err)
			}
		}
		if ptr.Path != "x" || list[0].Path != "x" || env.Items[0].Path != "x" || byKey["id"].Path != "x" {
			t.Fatal("lost nested path")
		}
	}
	for _, raw := range []string{`[{"path":"a","path":"b"}]`, `[{}]`, `[{"path":"x","other":1e}]`, `[{"path":"x","next":{"path":2e999}}]`} {
		if NewInvokeResponseBodyJSON(raw).DeserializeInto(new([]item)) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	var numbers []struct {
		N float64 `json:"n"`
	}
	if NewInvokeResponseBodyJSON(`[{"n":2e999}]`).DeserializeInto(&numbers) == nil {
		t.Fatal("accepted overflow in consumed number")
	}
}

func TestRecursivePointerResponse(t *testing.T) {
	type Loop *Loop
	var dst Loop
	if err := NewInvokeResponseBodyJSON("null").DeserializeInto(&dst); err != nil || dst != nil {
		t.Fatal(err)
	}
	if err := NewInvokeResponseBodyJSON("1").DeserializeInto(&dst); err == nil {
		t.Fatal("expected error")
	}
}

// TestANameInAnotherCaseIsNotMissing: upstream ignores it, but a handler in Go in front of the command reads it.
func TestANameInAnotherCaseIsNotMissing(t *testing.T) {
	for body, want := range map[string]string{`{"Label":"a"}`: "`Label`", `{"label":"a","other":1}`: "", `{"other":1}`: "", `{"label":"a","LABEL":"b"}`: "`LABEL`"} {
		msg := NewInvokeMessage(nil, "close", InvokeBody{JSON: json.RawMessage(body)}, nil)
		_, _, err := (CommandItem{Name: "close", Key: "label", Message: &msg}).DeserializeOption()
		if (err != nil) != (want != "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
}
