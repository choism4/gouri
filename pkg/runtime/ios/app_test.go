package ios

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
)

type fakeHost struct {
	evals []string
	urls  []string
}

func (h *fakeHost) EvalJS(js string) error   { h.evals = append(h.evals, js); return nil }
func (h *fakeHost) LoadURL(url string) error { h.urls = append(h.urls, url); return nil }

type backend struct{}

func (backend) Ping(_ context.Context, args struct {
	Msg string `json:"msg"`
}) string {
	return "pong: " + args.Msg
}

func TestHandleInvokeRoundTrip(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.BindStruct(backend{}); err != nil {
		t.Fatal(err)
	}
	js, err := app.HandleInvoke(context.Background(),
		[]byte(`{"id":"req_1","cmd":"ping","windowLabel":"main","args":{"msg":"hello"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(js, "window.__GOURI_INTERNALS__.resolve(") {
		t.Fatalf("unexpected resolve JS: %s", js)
	}
	if !strings.Contains(js, `"id":"req_1"`) || !strings.Contains(js, `"ok":true`) ||
		!strings.Contains(js, `"pong: hello"`) {
		t.Fatalf("resolve JS missing round-trip payload: %s", js)
	}
}

func TestHandleInvokeUnknownCommand(t *testing.T) {
	app, _ := NewApp()
	out, err := app.HandleInvokeJSON(context.Background(),
		[]byte(`{"id":"req_2","cmd":"nope","args":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	var resp core.InvokeResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.OK || resp.ID != "req_2" || !strings.Contains(resp.Error, "ERR_UNKNOWN_COMMAND") {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestEmitRequiresHost(t *testing.T) {
	app, _ := NewApp()
	if err := app.Emit("ready", nil); !errors.Is(err, ErrNoHost) {
		t.Fatalf("Emit without host: got %v, want ErrNoHost", err)
	}
	host := &fakeHost{}
	app2, _ := NewApp(WithHost(host))
	if err := app2.Emit("ready", map[string]any{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if len(host.evals) != 1 || !strings.Contains(host.evals[0], "gouri://ready") {
		t.Fatalf("unexpected evals: %v", host.evals)
	}
}

func TestSingleWindowAndInitScript(t *testing.T) {
	app, _ := NewApp()
	win, err := app.CreateWindow(core.WindowOptions{Label: "main", Title: "T"})
	if err != nil {
		t.Fatal(err)
	}
	if win.ID() != "main" {
		t.Fatalf("window ID = %q", win.ID())
	}
	if _, err := app.CreateWindow(core.WindowOptions{Label: "second"}); !errors.Is(err, ErrSingleWindow) {
		t.Fatalf("second window: got %v, want ErrSingleWindow", err)
	}
	script := app.InitScript()
	for _, want := range []string{"__GOURI_WINDOW_LABEL__", "__GOURI__", "directIPC = false"} {
		if !strings.Contains(script, want) {
			t.Fatalf("InitScript missing %q", want)
		}
	}
	if err := win.Eval("1+1"); !errors.Is(err, ErrNoHost) {
		t.Fatalf("Eval without host: got %v, want ErrNoHost", err)
	}
}

func TestRunBlocksUntilQuit(t *testing.T) {
	app, _ := NewApp()
	done := make(chan error, 1)
	go func() { done <- app.Run() }()
	select {
	case err := <-done:
		t.Fatalf("Run returned early: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	app.Quit()
	app.Quit() // idempotent
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after Quit")
	}
}
