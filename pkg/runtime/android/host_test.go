package android

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

type backend struct{}

func (backend) Ping(_ context.Context, args struct {
	Msg string `json:"msg"`
}) string {
	return "pong: " + args.Msg
}

// TestInvokeRoundTrip drives the full wire protocol the Kotlin host speaks:
// ready (with bridge script) -> invoke -> eval(resolve) -> ping/pong ->
// lifecycle/destroy ends Run.
func TestInvokeRoundTrip(t *testing.T) {
	hostInR, hostInW := io.Pipe()   // test -> core stdin
	coreOutR, coreOutW := io.Pipe() // core stdout -> test

	lifecycle := make(chan string, 4)
	host := NewHost(
		WithIO(hostInR, coreOutW),
		WithLifecycleHandler(func(event string) { lifecycle <- event }),
	)
	if err := host.BindStruct(backend{}); err != nil {
		t.Fatalf("BindStruct: %v", err)
	}
	host.Bind("boom", func(context.Context, json.RawMessage) (any, error) {
		return nil, errBoom
	})

	runErr := make(chan error, 1)
	go func() { runErr <- host.Run() }()

	reader := bufio.NewReader(coreOutR)
	readMsg := func() outbound {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("reading core output: %v", err)
		}
		var msg outbound
		if err := json.Unmarshal(line, &msg); err != nil {
			t.Fatalf("decoding core output %q: %v", line, err)
		}
		return msg
	}
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(hostInW, s+"\n"); err != nil {
			t.Fatalf("writing host input: %v", err)
		}
	}

	ready := readMsg()
	if ready.Type != "ready" || len(ready.InitScripts) == 0 {
		t.Fatalf("first message = %+v, want ready with init scripts", ready)
	}
	if !strings.Contains(ready.InitScripts[0], "__GOURI_INTERNALS__") {
		t.Fatal("ready initScripts[0] does not contain the bridge script")
	}

	// Exactly the payload bridge.js postMessages, wrapped by the host.
	send(`{"type":"invoke","payload":{"id":"req_1","cmd":"ping","windowLabel":"main","args":{"msg":"hello"}}}`)
	eval := readMsg()
	if eval.Type != "eval" || !strings.Contains(eval.JS, `"pong: hello"`) || !strings.Contains(eval.JS, "req_1") {
		t.Fatalf("invoke reply = %+v, want eval resolving req_1 with pong", eval)
	}

	// Unknown command resolves as an error, it does not kill the loop.
	send(`{"type":"invoke","payload":{"id":"req_2","cmd":"nope","windowLabel":"main"}}`)
	eval = readMsg()
	if eval.Type != "eval" || !strings.Contains(eval.JS, "ERR_UNKNOWN_COMMAND") {
		t.Fatalf("unknown-cmd reply = %+v, want ERR_UNKNOWN_COMMAND resolve", eval)
	}

	// Handler error propagates.
	send(`{"type":"invoke","payload":{"id":"req_3","cmd":"boom","windowLabel":"main"}}`)
	eval = readMsg()
	if eval.Type != "eval" || !strings.Contains(eval.JS, "boom") {
		t.Fatalf("handler-error reply = %+v, want error resolve", eval)
	}

	// Emit and window Eval share the eval channel. io.Pipe is unbuffered,
	// so writes from the test goroutine must race the read below.
	go func() { _ = host.Emit("tick", map[string]any{"n": 1}) }()
	eval = readMsg()
	if eval.Type != "eval" || !strings.Contains(eval.JS, "gouri://tick") {
		t.Fatalf("emit = %+v, want eval dispatching gouri://tick", eval)
	}

	win, err := host.CreateWindow(core.WindowOptions{Label: "main"})
	if err != nil {
		t.Fatalf("CreateWindow: %v", err)
	}
	if _, err := host.CreateWindow(core.WindowOptions{Label: "other"}); err == nil {
		t.Fatal("second window with different label: want error, got nil")
	}
	go func() { _ = win.Eval("1+1") }()
	eval = readMsg()
	if eval.Type != "eval" || eval.JS != "1+1" {
		t.Fatalf("window eval = %+v", eval)
	}

	send(`{"type":"ping"}`)
	if msg := readMsg(); msg.Type != "pong" {
		t.Fatalf("ping reply = %+v, want pong", msg)
	}

	send(`{"type":"lifecycle","event":"pause"}`)
	send(`{"type":"lifecycle","event":"destroy"}`)
	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after lifecycle/destroy")
	}
	if got := <-lifecycle; got != "pause" {
		t.Fatalf("lifecycle[0] = %q, want pause", got)
	}
	if got := <-lifecycle; got != "destroy" {
		t.Fatalf("lifecycle[1] = %q, want destroy", got)
	}
}

// TestRunEndsOnEOF: if the host process dies, stdin closes and Run returns.
func TestRunEndsOnEOF(t *testing.T) {
	var out strings.Builder
	host := NewHost(WithIO(strings.NewReader(""), &out))
	done := make(chan error, 1)
	go func() { done <- host.Run() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run on EOF: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return on EOF")
	}
	if !strings.Contains(out.String(), `"type":"ready"`) {
		t.Fatalf("output missing ready: %q", out.String())
	}
}

var errBoom = &boomError{}

type boomError struct{}

func (*boomError) Error() string { return "boom" }
