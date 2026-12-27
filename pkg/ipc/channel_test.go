package ipc_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestParseChannelID(t *testing.T) {
	id, err := ipc.ParseChannelID("__CHANNEL__:42")
	if err != nil || id != 42 {
		t.Fatalf("ParseChannelID(__CHANNEL__:42) = (%d, %v), want (42, nil)", id, err)
	}

	id, err = ipc.ParseChannelID("  __CHANNEL__:1  ")
	if err != nil || id != 1 {
		t.Fatalf("ParseChannelID trimmed = (%d, %v), want (1, nil)", id, err)
	}

	invalid := []string{"", "42", "__CHANNEL__:", "__CHANNEL__:0", "__CHANNEL__:-1", "__CHANNEL__:abc", "CHANNEL:1"}
	for _, tok := range invalid {
		if got, err := ipc.ParseChannelID(tok); err == nil {
			t.Fatalf("ParseChannelID(%q) succeeded with %d, want error", tok, got)
		}
	}
}

func TestChannelJSONAndSend(t *testing.T) {
	type chunk struct {
		Seq   int      `json:"seq"`
		Items []string `json:"items"`
		Note  string   `json:"note"`
	}

	var args struct {
		OnEvent *ipc.Channel[chunk] `json:"onEvent"`
	}
	if err := json.Unmarshal([]byte(`{"onEvent":"__CHANNEL__:17"}`), &args); err != nil {
		t.Fatalf("unmarshal string channel: %v", err)
	}
	if args.OnEvent == nil || args.OnEvent.ID() != 17 || args.OnEvent.Token() != "__CHANNEL__:17" {
		t.Fatalf("unexpected channel: %+v", args.OnEvent)
	}

	encoded, err := json.Marshal(args.OnEvent)
	if err != nil || string(encoded) != `"__CHANNEL__:17"` {
		t.Fatalf("marshal channel = (%s, %v), want \"__CHANNEL__:17\"", string(encoded), err)
	}

	// Also supports numeric callback IDs.
	var numCh ipc.Channel[chunk]
	if err := json.Unmarshal([]byte(`99`), &numCh); err != nil || numCh.ID() != 99 {
		t.Fatalf("unmarshal numeric channel = (%d, %v), want (99, nil)", numCh.ID(), err)
	}

	// Rejects null and zero.
	var bad ipc.Channel[chunk]
	if err := json.Unmarshal([]byte(`null`), &bad); err == nil {
		t.Fatal("expected error unmarshaling null channel")
	}
	if err := json.Unmarshal([]byte(`0`), &bad); err == nil {
		t.Fatal("expected error unmarshaling 0 channel")
	}

	// Send without sender fails cleanly.
	if err := args.OnEvent.Send(chunk{Seq: 1}); err == nil {
		t.Fatal("expected error sending to unbound channel")
	}

	var sent []string
	args.OnEvent.Bind(ipc.ChannelSenderFunc(func(js string) error {
		sent = append(sent, js)
		return nil
	}))

	if err := args.OnEvent.Send(chunk{Seq: 1, Items: nil, Note: "a\u2028b\u2029c"}); err != nil {
		t.Fatalf("Send() error: %v", err)
	}
	if len(sent) != 1 {
		t.Fatalf("expected 1 eval call, got %d", len(sent))
	}
	js := sent[0]
	if !strings.Contains(js, `runCallback(17,{message:`) || !strings.Contains(js, `,index:0}`) {
		t.Fatalf("expected Tauri {message, index} envelope via runCallback: %s", js)
	}
	if !strings.Contains(js, `"items":[]`) {
		t.Fatalf("expected nil slice normalized to []: %s", js)
	}
	if strings.ContainsRune(js, '\u2028') || strings.ContainsRune(js, '\u2029') {
		t.Fatalf("expected U+2028/U+2029 escaped in JS: %s", js)
	}

	// Propagates sender error.
	wantErr := errors.New("window closed")
	args.OnEvent.Bind(ipc.ChannelSenderFunc(func(string) error { return wantErr }))
	if err := args.OnEvent.Send(chunk{Seq: 2}); !errors.Is(err, wantErr) {
		t.Fatalf("Send() err = %v, want %v", err, wantErr)
	}
}

func TestChannelViaRouter(t *testing.T) {
	r := ipc.NewRouter()
	var captured []string
	r.Bind("stream", func(_ context.Context, raw json.RawMessage) (any, error) {
		var req struct {
			Ch ipc.Channel[map[string]int] `json:"ch"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		req.Ch.Bind(ipc.ChannelSenderFunc(func(js string) error {
			captured = append(captured, js)
			return nil
		}))
		for i := 1; i <= 3; i++ {
			if err := req.Ch.Send(map[string]int{"chunk": i}); err != nil {
				return nil, err
			}
		}
		return "done", nil
	})

	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "1",
		Cmd:  "stream",
		Args: json.RawMessage(`{"ch":"__CHANNEL__:5"}`),
	})
	if !resp.OK || resp.Data != "done" {
		t.Fatalf("unexpected resp: %+v", resp)
	}
	if len(captured) != 3 {
		t.Fatalf("expected 3 streamed chunks, got %d", len(captured))
	}
	if !strings.Contains(captured[2], `{"chunk":3}`) {
		t.Fatalf("unexpected last chunk JS: %s", captured[2])
	}
}

// Regression: channel messages were delivered as bare payloads to
// window["__gouri_cb_<id>"], which @tauri-apps/api's Channel (expecting
// {message, index} via __TAURI_INTERNALS__.runCallback and {end, index} on
// drop) silently ignored.
func TestChannelUsesTauriOrderedWireFormat(t *testing.T) {
	var sent []string
	ch := ipc.NewChannel[int](5, ipc.ChannelSenderFunc(func(js string) error {
		sent = append(sent, js)
		return nil
	}))
	for i := 0; i < 3; i++ {
		if err := ch.Send(i * 10); err != nil {
			t.Fatalf("Send: %v", err)
		}
	}
	if err := ch.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := ch.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := ch.Send(99); err == nil {
		t.Fatal("Send after Close succeeded")
	}
	want := []string{"{message:0,index:0}", "{message:10,index:1}", "{message:20,index:2}", "{end:true,index:3}"}
	if len(sent) != len(want) {
		t.Fatalf("sent %d scripts, want %d: %q", len(sent), len(want), sent)
	}
	for i, w := range want {
		if !strings.Contains(sent[i], "window.__TAURI_INTERNALS__") || !strings.Contains(sent[i], "runCallback(5,"+w+")") {
			t.Fatalf("script %d = %s, want runCallback(5,%s)", i, sent[i], w)
		}
	}
	bin, err := ipc.FormatChannelBinaryMessageJS(5, 4, []byte{1, 2})
	if err != nil || !strings.Contains(bin, ",index:4}") || !strings.Contains(bin, `"AQI="`) {
		t.Fatalf("binary message = %s, %v", bin, err)
	}
}

func TestChannelEmitterAndSendChannelHelpers(t *testing.T) {
	var scripts []string
	sender := ipc.ChannelSenderFunc(func(js string) error {
		scripts = append(scripts, js)
		return nil
	})

	// SendChannel, SendChannelRaw, and SendChannelBinary.
	if err := ipc.SendChannel(nil, 7, "x"); err == nil {
		t.Fatal("expected error for nil sender")
	}
	if err := ipc.SendChannel(sender, 0, "x"); err == nil {
		t.Fatal("expected error for zero channel ID")
	}
	if err := ipc.SendChannel(sender, 7, map[string]any{"step": 1, "tags": ([]string)(nil)}); err != nil {
		t.Fatalf("SendChannel: %v", err)
	}
	if err := ipc.SendChannelRaw(sender, 7, []byte(`{"raw":true,"note":"a`+"\u2028"+`b"}`)); err != nil {
		t.Fatalf("SendChannelRaw: %v", err)
	}
	if err := ipc.SendChannelBinary(sender, 7, []byte{9, 8, 7}); err != nil {
		t.Fatalf("SendChannelBinary: %v", err)
	}
	if len(scripts) != 3 {
		t.Fatalf("expected 3 SendChannel scripts, got %d", len(scripts))
	}
	if !strings.Contains(scripts[0], `"tags":[]`) {
		t.Fatalf("expected nil slice normalized in SendChannel: %s", scripts[0])
	}
	if !strings.Contains(scripts[1], `{"raw":true,"note":"a\u2028b"}`) {
		t.Fatalf("expected raw JSON pass-through with U+2028 escaped: %s", scripts[1])
	}
	if !strings.Contains(scripts[2], `"CQgH"`) {
		t.Fatalf("expected base64 binary payload: %s", scripts[2])
	}

	// ChannelEmitter ordered streaming + SendRaw + SendBinary + Close cleanup.
	scripts = nil
	em, err := ipc.ParseChannelEmitter(sender, "__CHANNEL__:42")
	if err != nil {
		t.Fatalf("ParseChannelEmitter: %v", err)
	}
	if em.ID() != 42 || em.Token() != "__CHANNEL__:42" {
		t.Fatalf("unexpected emitter metadata: id=%d token=%q", em.ID(), em.Token())
	}
	if err := em.Send(map[string]int{"n": 1}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := em.SendRaw([]byte(`{"n":2}`)); err != nil {
		t.Fatalf("SendRaw: %v", err)
	}
	if err := em.SendBinary([]byte{1, 2}); err != nil {
		t.Fatalf("SendBinary: %v", err)
	}
	if err := em.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := em.Close(); err != nil {
		t.Fatalf("second Close should be no-op: %v", err)
	}
	if err := em.Send("after-close"); err == nil {
		t.Fatal("expected error on Send after Close")
	}
	if err := em.SendBinary([]byte{3}); err == nil {
		t.Fatal("expected error on SendBinary after Close")
	}

	if len(scripts) != 4 {
		t.Fatalf("expected 4 ordered scripts, got %d: %q", len(scripts), scripts)
	}
	wantSub := []string{
		`runCallback(42,{message:{"n":1},index:0})`,
		`runCallback(42,{message:{"n":2},index:1})`,
		`,index:2})`,
		`runCallback(42,{end:true,index:3})`,
	}
	for i, sub := range wantSub {
		if !strings.Contains(scripts[i], sub) {
			t.Fatalf("script[%d] = %s, want substring %s", i, scripts[i], sub)
		}
	}
}

func TestTauriChannelAllowsCallbackZero(t *testing.T) {
	var scripts []string
	sender := ipc.ChannelSenderFunc(func(js string) error { scripts = append(scripts, js); return nil })
	ch := ipc.NewTauriChannel[string](0, sender)
	if b, err := json.Marshal(ch); err != nil || string(b) != `"__CHANNEL__:0"` {
		t.Fatalf("%s %v", b, err)
	}
	formatted, err := ch.FormatJS("text")
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send("text"); err != nil {
		t.Fatal(err)
	}
	if err := ch.Close(); err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 2 || scripts[0] != formatted || !strings.Contains(formatted, `runCallback(0,{message:"text",index:0})`) || !strings.Contains(scripts[1], "runCallback(0,{end:true,index:1})") {
		t.Fatal(scripts)
	}
	if err := ipc.NewChannel[string](0, sender).Send("text"); err == nil {
		t.Fatal("native zero-value channel sent a message")
	}
}

func TestTauriChannelCollections(t *testing.T) {
	var scripts []string
	sender := ipc.ChannelSenderFunc(func(js string) error { scripts = append(scripts, js); return nil })
	ch := ipc.NewTauriChannel[any](7, sender)
	var empty map[bool]float64
	for i, tt := range []struct {
		value any
		want  string
	}{
		{&empty, `message:{},index:0`},
		{(*map[bool]float64)(nil), `message:null,index:1`},
		{map[bool]float64{true: math.NaN(), false: 1.5}, `message:{"false":1.5,"true":null},index:2`},
	} {
		formatted, err := ch.FormatJS(tt.value)
		if err != nil || !strings.Contains(formatted, tt.want) {
			t.Fatal(formatted, err)
		}
		if err := ch.Send(tt.value); err != nil || scripts[i] != formatted {
			t.Fatal(err, scripts)
		}
	}
	legacy := ipc.NewChannel[any](7, sender)
	if err := legacy.Send(empty); err == nil {
		t.Fatal("legacy channel accepted boolean map keys")
	}
}

func TestChannelRawBinaryFallback(t *testing.T) {
	var sent string
	ch := ipc.NewTauriChannel[any](8, ipc.ChannelSenderFunc(func(js string) error { sent = js; return nil }))
	b := ipc.NewRawBinary([]byte{0, 127, 255}, "")
	script, err := ch.FormatJS(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(&b); err != nil {
		t.Fatal(err)
	}
	want, err := ipc.FormatChannelBinaryMessageJS(8, 0, b.Data)
	if err != nil || sent != want || script != want {
		t.Fatalf("binary channel %q, %v", sent, err)
	}
}
