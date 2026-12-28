package tauricmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/ipc"
)

type commandDocument struct {
	ipc.ChannelSender
	err error
}

func (d *commandDocument) CheckWebviewWindow() error { return d.err }

func TestRequireWebviewWindow(t *testing.T) {
	guard := ipc.RuntimeGuard{Origins: []string{"tauri://localhost"}}
	ctx := func(view string) context.Context {
		return guard.Context(context.Background(), ipc.PageCall{Origin: "tauri://localhost", Window: "main", Webview: view, ExactLabels: true})
	}
	if err := RequireWebviewWindow(ctx("main")); err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"child", ""} {
		if err := RequireWebviewWindow(ctx(view)); err == nil || err.Error() != "current webview is not a WebviewWindow" {
			t.Errorf("view %q got %v", view, err)
		}
	}
	d := &commandDocument{err: errors.New("sibling view")}
	primary := ipc.WithChannelSender(ctx("main"), d)
	if err := RequireWebviewWindow(primary); err != d.err {
		t.Fatal(err)
	}
	d.err = nil
	if err := RequireWebviewWindow(primary); err != nil {
		t.Fatal(err)
	}
}

func TestPreparedCommandArguments(t *testing.T) {
	src := json.RawMessage(`{"a":1,"a":2,"nested":[true]}`)
	parsed, err := serdejson.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	obj := parsed.(*serdejson.Object)
	ctx := portcommand.WithArguments(context.Background(), "read", src, obj, serdejson.Features{})
	payload := bytes.Clone(src)
	if NewRequest(ctx, "redirect", payload).arguments != nil || NewRequest(nil, "read", payload).arguments != nil {
		t.Fatal("different command consumed argument snapshot")
	}
	req := NewRequest(ctx, "read", payload)
	if req.arguments.Object(payload, serdejson.Features{}) != obj || NewRequest(ctx, "read", payload).arguments != nil {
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
	if req.arguments.Object(payload, serdejson.Features{}) != nil {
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

func TestRequestObjectOrder(t *testing.T) {
	payload := json.RawMessage(`{"z":0,"a":{"c":1,"b":2}}`)
	ctx := context.Background()
	req := NewRequest(ctx, "read", payload)
	for _, tc := range []struct {
		preserve    bool
		body, value string
	}{
		{false, `{"a":{"b":2,"c":1},"z":0}`, `{"a":null,"z":{"a":{"b":2,"c":1},"z":0}}`},
		{true, string(payload), `{"z":{"z":0,"a":{"c":1,"b":2}},"a":null}`},
	} {
		r, ok := RequestFromContext(req.WithPreserveOrder(tc.preserve).Context(ctx))
		if !ok || string(r.Body) != tc.body {
			t.Fatalf("got %s, want %s", r.Body, tc.body)
		}
		var obj ipc.TauriObject
		obj.Field("z", json.RawMessage(r.Body))
		obj.Field("a", nil)
		raw, err := r.JSONValue(obj)
		if err != nil || string(raw) != tc.value {
			t.Fatalf("got %s, %v, want %s", raw, err, tc.value)
		}
	}
	if !bytes.Equal(req.Body, payload) {
		t.Fatal("request mutated")
	}
}

func TestRequestNumbers(t *testing.T) {
	payload := json.RawMessage(`{"value":0.9999999999999999,"items":[1e19],"text":"e+19"}`)
	obj, err := serdejson.ParseCommand(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, prepared := range []bool{false, true} {
		for _, roundtrip := range []bool{false, true} {
			for _, ryu := range []bool{false, true} {
				ctx := context.Background()
				if prepared {
					ctx = portcommand.WithArguments(ctx, "read", payload, obj.(*serdejson.Object), serdejson.Features{})
				}
				req := NewRequest(ctx, "read", payload).WithFloatRoundtrip(roundtrip)
				want, number, exp := 1.0, "1.0", "1e+19"
				if roundtrip {
					want, number = 0.9999999999999999, "0.9999999999999999"
				}
				if ryu {
					req = req.WithRyu()
					exp = "1e19"
				}
				a := req.Args("read")
				var f float64
				if err := a.Decode("value", "", &f); err != nil || f != want {
					t.Errorf("prepared %t roundtrip %t: got %v %v", prepared, roundtrip, f, err)
				}
				var items []int32
				err := a.Decode("items", "i32", &items)
				if err == nil || !strings.Contains(err.Error(), "floating point \x60"+exp+"\x60, expected i32") {
					t.Errorf("%s: %v", exp, err)
				}
				var i int32
				if err := a.Decode("text", "i32", &i); err == nil || !strings.Contains(err.Error(), `"e+19"`) {
					t.Errorf("string error: %v", err)
				}
				body, ok := RequestFromContext(req.Context(ctx))
				if !ok || string(body.Body) != `{"items":[`+exp+`],"text":"e+19","value":`+number+`}` {
					t.Errorf("wrong request body %s", body.Body)
				}
				b, err := req.JSONValue([]any{0.9999999999999999, 1e19, "e+19"})
				if err != nil || string(b) != `[0.9999999999999999,`+exp+`,"e+19"]` {
					t.Errorf("response %s %v", b, err)
				}
			}
		}
	}
}

type precisionPair struct {
	Key   string
	Value int8
}

func (p *precisionPair) UnmarshalJSON(data []byte) error { return Unmarshal(data, p) }
func (p *precisionPair) UnmarshalTauriValue(data Value) error {
	return DecodeTupleValue(data, Field{Dest: &p.Key}, Field{Dest: &p.Value})
}

func TestPrecisionRequestVisitor(t *testing.T) {
	source := json.RawMessage(`{"input":2.3,"pair":["a",256],"whole":18446744073709551615,"value":0.000001,"large":1e999,"zero":-0}`)
	f := serdejson.Features{}.WithPrecision(true, "1.0.154")
	tree, err := f.Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	obj := tree.(*serdejson.Object)
	ctx := portcommand.WithArguments(context.Background(), "read", source, obj, f)
	req := NewRequest(ctx, "read", source).WithArbitraryPrecision(true, "1.0.154")
	if req.prepared(source) != obj || req.WithArbitraryPrecision(true, "1.0.155").prepared(source) != nil || req.WithArbitraryPrecision(false, "").prepared(source) != nil {
		t.Fatal("argument reuse ignored the selected parser")
	}
	a := req.Args("read")
	for _, tc := range []struct {
		field, hint string
		out         any
		want        string
	}{
		{"input", "", new(int32), "invalid number"},
		{"input", "", new(string), "invalid type: number, expected a string"},
		{"input", "", new(bool), "invalid type: number, expected a boolean"},
		{"pair", "", new(precisionPair), "invalid number"},
		{"zero", "NonZeroU32", new(uint32), "invalid value: integer `0`, expected a nonzero u32"},
	} {
		if err := a.Decode(tc.field, tc.hint, tc.out); err == nil || !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %s", tc.field, err, tc.want)
		}
	}
	var whole uint64
	if err := a.Decode("whole", "", &whole); err != nil || whole != ^uint64(0) {
		t.Fatalf("%d %v", whole, err)
	}
	var raw json.RawMessage
	if err := a.Decode("value", "", &raw); err != nil || string(raw) != "1e-6" {
		t.Fatalf("stored value %s %v", raw, err)
	}
	if err := a.Decode("large", "", &raw); err != nil || string(raw) != "1e+999" {
		t.Fatalf("large %s %v", raw, err)
	}
	bound, _ := RequestFromContext(req.Context(ctx))
	if !bytes.Contains(bound.Body, []byte(`"value":0.000001`)) {
		t.Fatalf("request %s", bound.Body)
	}
	got, err := req.JSONValue(json.RawMessage(`{"k":1e999,"b":2.300}`))
	if err != nil || string(got) != `{"b":2.300,"k":1e+999}` {
		t.Fatalf("JSONValue %s %v", got, err)
	}
	var pair precisionPair
	if err := json.Unmarshal([]byte(`["b",3]`), &pair); err != nil || pair.Key != "b" || pair.Value != 3 {
		t.Fatalf("outside IPC: %#v %v", pair, err)
	}
}

func TestPrecisionEnumContentBeforeTag(t *testing.T) {
	e := Enum{Name: "Edit", Tag: "kind", Content: "data"}
	f := serdejson.Features{PreserveOrder: true}.WithPrecision(true, "1.0.157")
	for _, tc := range []struct{ input, want string }{
		{`{"kind":"n","data":2.3}`, "invalid number"},
		{`{"data":2.3,"kind":"n"}`, "invalid type: floating point `2.3`, expected i16"},
		{`{"data":18446744073709551616,"kind":"n"}`, "invalid type: integer `18446744073709551616` as u128, expected any value"},
		{`{"data":0.000001,"kind":"n"}`, "invalid type: map, expected i16"},
	} {
		v, err := f.ParseValue([]byte(tc.input))
		if err != nil {
			t.Fatal(err)
		}
		variant, err := e.DecodeValue(Value{Value: v}, Variant{Name: "n"})
		if err == nil {
			err = variant.Newtype(Field{Dest: new(int16)})
		}
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: got %v, want %s", tc.input, err, tc.want)
		}
	}
}
