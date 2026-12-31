package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func TestHandleTypedCommands(t *testing.T) {
	type greetArgs struct {
		Name string `json:"name"`
	}

	r := NewRouter()
	Handle(r, "greet", func(_ context.Context, a greetArgs) (string, error) {
		if a.Name == "" {
			return "", errors.New("empty name")
		}
		return "hello, " + a.Name, nil
	})
	HandleValue(r, "ping", func(_ context.Context, a struct {
		Msg string `json:"msg"`
	}) string {
		return "pong: " + a.Msg
	})
	HandleNoArgs(r, "version", func(_ context.Context) (string, error) {
		return "1.0.0", nil
	})
	HandleNoArgsValue(r, "ready", func(_ context.Context) bool {
		return true
	})

	called := false
	HandleVoid(r, "save", func(_ context.Context, a greetArgs) error {
		called = a.Name == "ok"
		return nil
	})
	actionCalled := false
	HandleAction(r, "reset", func(_ context.Context) error {
		actionCalled = true
		return nil
	})

	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: "greet", Args: json.RawMessage(`{"name":"Gouri"}`)})
	if resp.Error != "" || resp.Data != "hello, Gouri" {
		t.Fatalf("greet failed: %+v", resp)
	}

	// Single-element array fallback
	resp = r.Handle(context.Background(), core.InvokeRequest{ID: "2", Cmd: "ping", Args: json.RawMessage(`[{"msg":"hi"}]`)})
	if resp.Error != "" || resp.Data != "pong: hi" {
		t.Fatalf("ping array fallback failed: %+v", resp)
	}

	// NoArgs accepts empty, null, {}, []
	for _, raw := range []string{"", "null", "{}", "[]"} {
		resp = r.Handle(context.Background(), core.InvokeRequest{ID: "3", Cmd: "version", Args: json.RawMessage(raw)})
		if resp.Error != "" || resp.Data != "1.0.0" {
			t.Fatalf("version with %q failed: %+v", raw, resp)
		}
	}

	// NoArgs rejects extra arguments
	resp = r.Handle(context.Background(), core.InvokeRequest{ID: "4", Cmd: "ready", Args: json.RawMessage(`{"x":1}`)})
	if !strings.Contains(resp.Error, ErrCodeInvalidArgs) {
		t.Fatalf("expected invalid args error, got: %+v", resp)
	}

	resp = r.Handle(context.Background(), core.InvokeRequest{ID: "5", Cmd: "save", Args: json.RawMessage(`{"name":"ok"}`)})
	if resp.Error != "" || !called {
		t.Fatalf("save failed: resp=%+v called=%v", resp, called)
	}

	resp = r.Handle(context.Background(), core.InvokeRequest{ID: "6", Cmd: "reset"})
	if resp.Error != "" || !actionCalled {
		t.Fatalf("reset failed: resp=%+v actionCalled=%v", resp, actionCalled)
	}
}

func TestHandleRawMessageAndScalarUnwrap(t *testing.T) {
	r := NewRouter()
	HandleValue(r, "echoRaw", func(_ context.Context, raw json.RawMessage) string {
		return string(raw)
	})
	HandleValue(r, "double", func(_ context.Context, n int) int {
		return n * 2
	})

	resp := r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: "echoRaw", Args: json.RawMessage(`{"k":1}`)})
	if resp.Error != "" || resp.Data != `{"k":1}` {
		t.Fatalf("echoRaw failed: %+v", resp)
	}

	resp = r.Handle(context.Background(), core.InvokeRequest{ID: "2", Cmd: "double", Args: json.RawMessage(`{"n":21}`)})
	if resp.Error != "" || resp.Data != 42 {
		t.Fatalf("double unwrap failed: %+v", resp)
	}
}
