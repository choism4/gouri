package tauricmd

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/portcommand"
)

func TestPreparedCommandArguments(t *testing.T) {
	src := json.RawMessage(`{"a":1,"a":2,"nested":[true]}`)
	parsed, err := serdejson.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	obj := parsed.(*serdejson.Object)
	ctx := portcommand.WithArguments(context.Background(), "read", src, obj)
	payload := bytes.Clone(src)
	if NewRequest(ctx, "redirect", payload).arguments != nil || NewRequest(nil, "read", payload).arguments != nil {
		t.Fatal("different command consumed argument snapshot")
	}
	req := NewRequest(ctx, "read", payload)
	if req.arguments.Object(payload) != obj || NewRequest(ctx, "read", payload).arguments != nil {
		t.Fatal("incorrect request binding")
	}
	decode := func(want int) {
		t.Helper()
		var n int
		args := req.Args("renamed")
		if err := args.Decode("a", "", &n); err != nil || n != want {
			t.Fatalf("got %d, want %d, %v", n, want, err)
		}
		var v any
		if err := args.Decode("nested", "", &v); err != nil || v.([]any)[0] != true {
			t.Fatalf("nested %v, %v", v, err)
		}
		v.([]any)[0] = false
	}
	decode(2)
	decode(2)
	payload[bytes.IndexByte(payload, '2')] = '7'
	if req.arguments.Object(payload) != nil {
		t.Fatal("stale arguments after edit")
	}
	decode(7)
	req.Body = json.RawMessage(`{"a":`)
	args := req.Args("read")
	if args.err == nil {
		t.Fatal("bad replacement accepted")
	}
}

func TestOriginalBody(t *testing.T) {
	ctx := context.Background()
	payload := json.RawMessage(`[0,255]`)
	if r := NewRequest(ctx, "read", payload); r.Raw || !bytes.Equal(r.Body, payload) {
		t.Fatal("ordinary JSON array became a raw request")
	}
	body := []byte{0, 255}
	ctx = portcommand.WithRawRequest(ctx, "read", payload, body)
	body[1] = 0
	r := NewRequest(ctx, "read", bytes.Clone(payload))
	if !r.Raw || !bytes.Equal(r.Body, []byte{0, 255}) {
		t.Fatalf("request %#v", r)
	}
	if _, ok := RequestFromContext(ctx); ok {
		t.Fatal("request injected before binding")
	}
	actual, ok := RequestFromContext(r.Context(ctx))
	if !ok || !actual.Raw || !bytes.Equal(r.Body, actual.Body) {
		t.Fatal("missing original request")
	}
	r.Body[0] = 1
	if NewRequest(ctx, "read", payload).Body[0] != 0 {
		t.Fatal("handler changed original request")
	}
	if NewRequest(ctx, "other", payload).Raw || NewRequest(ctx, "read", json.RawMessage(`[1,2]`)).Raw {
		t.Fatal("raw body leaked into a different command or redirected arguments")
	}
	args := r.Args("read")
	var optional *string
	if err := args.Decode("value", "", &optional); err == nil || !strings.Contains(err.Error(), "used a bytes payload") {
		t.Fatalf("unexpected Option: %v", err)
	}
	ctx = portcommand.WithRawRequest(ctx, "empty", json.RawMessage(`[]`), nil)
	if r := NewRequest(ctx, "empty", json.RawMessage(`[]`)); !r.Raw || len(r.Body) != 0 {
		t.Fatal("lost empty binary request")
	}
}
