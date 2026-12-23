// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package ipc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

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
