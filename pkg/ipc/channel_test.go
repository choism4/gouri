package ipc_test

import (
	"context"
	"encoding/json"
	"errors"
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
	if !strings.Contains(js, `window["__gouri_cb_17"]`) {
		t.Fatalf("expected callback lookup in JS: %s", js)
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
