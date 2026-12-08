package ipc_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestRouterLifecycleAndDispatch(t *testing.T) {
	r := ipc.NewRouter()

	// Empty command and nil handler should be ignored safely.
	r.Bind("", func(context.Context, json.RawMessage) (any, error) { return nil, nil })
	r.Bind("noop", nil)
	if r.Has("") || r.Has("noop") {
		t.Fatal("expected empty command or nil handler not to be registered")
	}

	r.Bind("zebra", func(_ context.Context, _ json.RawMessage) (any, error) {
		return "z", nil
	})
	r.Bind("alpha", func(_ context.Context, payload json.RawMessage) (any, error) {
		return map[string]string{"raw": string(payload)}, nil
	})
	r.Bind("fail", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, errors.New("boom")
	})
	r.Bind("panicCmd", func(_ context.Context, _ json.RawMessage) (any, error) {
		panic("unexpected crash")
	})

	cmds := r.Commands()
	wantCmds := []string{"alpha", "fail", "panicCmd", "zebra"}
	if strings.Join(cmds, ",") != strings.Join(wantCmds, ",") {
		t.Fatalf("Commands() = %v, want %v", cmds, wantCmds)
	}

	t.Run("successful dispatch", func(t *testing.T) {
		resp := r.Handle(nil, core.InvokeRequest{
			ID:   "req_1",
			Cmd:  "alpha",
			Args: json.RawMessage(`{"k":"v"}`),
		})
		if !resp.OK || resp.ID != "req_1" || resp.Error != "" {
			t.Fatalf("unexpected response: %+v", resp)
		}
		m, ok := resp.Data.(map[string]string)
		if !ok || m["raw"] != `{"k":"v"}` {
			t.Fatalf("unexpected data: %#v", resp.Data)
		}
	})

	t.Run("error propagation", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req_2", Cmd: "fail"})
		if resp.OK || resp.ID != "req_2" || resp.Error != "boom" {
			t.Fatalf("unexpected error response: %+v", resp)
		}
	})

	t.Run("panic recovery", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req_3", Cmd: "panicCmd"})
		if resp.OK || resp.ID != "req_3" || !strings.HasPrefix(resp.Error, ipc.ErrCodeHandlerPanic+":") {
			t.Fatalf("expected ERR_HANDLER_PANIC response, got: %+v", resp)
		}
	})

	t.Run("unknown and empty command", func(t *testing.T) {
		resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req_4", Cmd: "missing"})
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodeUnknownCommand+":") {
			t.Fatalf("expected ERR_UNKNOWN_COMMAND, got: %+v", resp)
		}

		respEmpty := r.Handle(context.Background(), core.InvokeRequest{ID: "req_5", Cmd: ""})
		if respEmpty.OK || !strings.HasPrefix(respEmpty.Error, ipc.ErrCodeUnknownCommand+":") {
			t.Fatalf("expected ERR_UNKNOWN_COMMAND for empty cmd, got: %+v", respEmpty)
		}
	})

	t.Run("unbind removes command", func(t *testing.T) {
		r.Unbind("zebra")
		if r.Has("zebra") {
			t.Fatal("expected zebra to be unbound")
		}
		resp := r.Handle(context.Background(), core.InvokeRequest{ID: "req_6", Cmd: "zebra"})
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodeUnknownCommand+":") {
			t.Fatalf("expected ERR_UNKNOWN_COMMAND after Unbind, got: %+v", resp)
		}
	})
}

func TestRouterHandleRaw(t *testing.T) {
	r := ipc.NewRouter()
	r.Bind("echo", func(_ context.Context, payload json.RawMessage) (any, error) {
		var v any
		if err := json.Unmarshal(payload, &v); err != nil {
			return nil, err
		}
		return v, nil
	})

	t.Run("valid raw JSON", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"req_10","cmd":"echo","args":{"ok":true}}`))
		if !resp.OK || resp.ID != "req_10" {
			t.Fatalf("unexpected response: %+v", resp)
		}
	})

	t.Run("empty payload", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte("   \n\t "))
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodeInvalidJSON+":") {
			t.Fatalf("expected ERR_INVALID_JSON for empty payload, got: %+v", resp)
		}
	})

	t.Run("malformed JSON", func(t *testing.T) {
		resp := r.HandleRaw(context.Background(), []byte(`{"id":"req_11","cmd":`))
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodeInvalidJSON+":") {
			t.Fatalf("expected ERR_INVALID_JSON for malformed JSON, got: %+v", resp)
		}
	})
}

func TestRouterConcurrentAccess(t *testing.T) {
	r := ipc.NewRouter()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cmd := fmt.Sprintf("cmd_%d", idx%8)
			r.Bind(cmd, func(_ context.Context, _ json.RawMessage) (any, error) {
				return idx, nil
			})
			_ = r.Has(cmd)
			_ = r.Commands()
			resp := r.Handle(context.Background(), core.InvokeRequest{ID: "id", Cmd: cmd})
			if !resp.OK && !strings.HasPrefix(resp.Error, ipc.ErrCodeUnknownCommand+":") {
				t.Errorf("unexpected error during concurrent access: %+v", resp)
			}
			if idx%5 == 0 {
				r.Unbind(cmd)
			}
		}(i)
	}
	wg.Wait()
}

func TestFormatJS(t *testing.T) {
	t.Run("FormatResolveJS escapes special characters and line terminators", func(t *testing.T) {
		resp := core.NewInvokeResponse("req_1", map[string]string{
			"text": "line1\nline2\u2028sep1\u2029sep2'\"</script>",
		})
		js, err := ipc.FormatResolveJS(resp)
		if err != nil {
			t.Fatalf("FormatResolveJS error: %v", err)
		}
		if !strings.HasPrefix(js, "window.__GOURI_INTERNALS__.resolve(") || !strings.HasSuffix(js, ");") {
			t.Fatalf("unexpected FormatResolveJS wrapper: %s", js)
		}
		if strings.Contains(js, "\u2028") || strings.Contains(js, "\u2029") {
			t.Fatalf("unescaped U+2028 or U+2029 in JS output: %s", js)
		}
		if strings.Contains(js, "\n") {
			t.Fatalf("unescaped newline in JS output: %s", js)
		}
	})

	t.Run("FormatResolveJS rejects unmarshalable data", func(t *testing.T) {
		resp := core.NewInvokeResponse("req_bad", math.NaN())
		if _, err := ipc.FormatResolveJS(resp); err == nil {
			t.Fatal("expected error marshaling NaN")
		}
	})

	t.Run("FormatEmitJS escapes event name and payload", func(t *testing.T) {
		js, err := ipc.FormatEmitJS(`window:quote"test`, map[string]string{
			"msg": "hi\n\u2028\u2029",
		})
		if err != nil {
			t.Fatalf("FormatEmitJS error: %v", err)
		}
		if !strings.HasPrefix(js, "window.dispatchEvent(new CustomEvent(") {
			t.Fatalf("unexpected FormatEmitJS output: %s", js)
		}
		if !strings.Contains(js, `gouri://window:quote\"test`) {
			t.Fatalf("expected properly escaped event name in %s", js)
		}
		if strings.Contains(js, "\u2028") || strings.Contains(js, "\u2029") || strings.Contains(js, "\n") {
			t.Fatalf("unescaped separator or newline in FormatEmitJS: %s", js)
		}
	})

	t.Run("FormatEmitJS handles nil payload and rejects empty event", func(t *testing.T) {
		js, err := ipc.FormatEmitJS("ready", nil)
		if err != nil {
			t.Fatalf("FormatEmitJS(ready, nil) error: %v", err)
		}
		want := `window.dispatchEvent(new CustomEvent("gouri://ready", { detail: null }));`
		if js != want {
			t.Fatalf("got %q, want %q", js, want)
		}

		if _, err := ipc.FormatEmitJS("   ", nil); err == nil {
			t.Fatal("expected error for blank event name")
		}
	})

	t.Run("FormatResolveJS preserves explicit data:null for nil and json.RawMessage(null)", func(t *testing.T) {
		r := ipc.NewRouter()
		r.Bind("return_nil", func(_ context.Context, _ json.RawMessage) (any, error) {
			return nil, nil
		})
		r.Bind("return_raw_null", func(_ context.Context, _ json.RawMessage) (any, error) {
			return json.RawMessage("null"), nil
		})

		for _, tc := range []struct {
			id  string
			cmd string
		}{
			{id: "req_nil", cmd: "return_nil"},
			{id: "req_raw_null", cmd: "return_raw_null"},
		} {
			resp := r.Handle(context.Background(), core.InvokeRequest{ID: tc.id, Cmd: tc.cmd})
			if !resp.OK {
				t.Fatalf("Handle(%s) unexpected error: %s", tc.cmd, resp.Error)
			}
			js, err := ipc.FormatResolveJS(resp)
			if err != nil {
				t.Fatalf("FormatResolveJS(%s) error: %v", tc.cmd, err)
			}
			if !strings.Contains(js, `"data":null`) {
				t.Fatalf("FormatResolveJS(%s) = %s, want \"data\":null", tc.cmd, js)
			}
		}
	})

	t.Run("SetFallback dispatches unknown commands while registered handlers take precedence", func(t *testing.T) {
		r := ipc.NewRouter()
		r.Bind("native_cmd", func(_ context.Context, _ json.RawMessage) (any, error) {
			return "native", nil
		})
		r.SetFallback(func(ctx context.Context, cmd string, args json.RawMessage) (any, error) {
			if cmd == "boom" {
				panic("fallback panic")
			}
			return map[string]any{
				"cmd":    cmd,
				"window": ipc.WindowLabelFromContext(ctx),
				"args":   string(args),
			}, nil
		})

		resp := r.Handle(context.Background(), core.InvokeRequest{ID: "1", Cmd: "native_cmd"})
		if !resp.OK || resp.Data != "native" {
			t.Fatalf("expected native handler precedence, got %+v", resp)
		}

		resp = r.Handle(ipc.WithWindowLabel(context.Background(), "main"), core.InvokeRequest{
			ID:   "2",
			Cmd:  "domain_cmd",
			Args: json.RawMessage(`{"x":1}`),
		})
		if !resp.OK {
			t.Fatalf("expected fallback success, got %+v", resp)
		}
		m, ok := resp.Data.(map[string]any)
		if !ok || m["cmd"] != "domain_cmd" || m["window"] != "main" {
			t.Fatalf("unexpected fallback data: %+v", resp.Data)
		}

		resp = r.Handle(context.Background(), core.InvokeRequest{ID: "3", Cmd: "boom"})
		if resp.OK || !strings.Contains(resp.Error, ipc.ErrCodeHandlerPanic) {
			t.Fatalf("expected recovered panic error, got %+v", resp)
		}

		r.SetFallback(nil)
		resp = r.Handle(context.Background(), core.InvokeRequest{ID: "4", Cmd: "domain_cmd"})
		if resp.OK || !strings.Contains(resp.Error, ipc.ErrCodeUnknownCommand) {
			t.Fatalf("expected unknown command after clearing fallback, got %+v", resp)
		}
	})
}
