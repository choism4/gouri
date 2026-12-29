//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
)

func TestPluginBuilderLifecycle(t *testing.T) {
	for _, name := range []string{"core", "tauri", "", "a|b"} {
		if _, err := NewPluginBuilder(name).TryBuild(); err == nil {
			t.Fatal("accepted", name)
		}
	}
	broken := NewPluginBuilder("notes")
	broken.Bind("read", nil)
	if _, err := broken.TryBuild(); err == nil {
		t.Fatal("accepted nil command")
	}
	var events []string
	track := func(name string) { events = append(events, name) }
	makePlugin := func(id string, fail bool) TauriPlugin {
		b := NewPluginBuilder("notes").
			Setup(func(h AppHandle, c json.RawMessage) error {
				track("setup-" + id + "-" + string(c))
				if fail {
					return errors.New("bad config")
				}
				return nil
			}).
			OnDrop(func(h AppHandle) { track("drop-" + id) }).
			JSInitScript("first").JSInitScriptOnAllFrames("last")
		plugin := b.Build()
		if _, err := b.TryBuild(); err == nil {
			t.Fatal("builder reused after Build")
		}
		return plugin
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	handle := appHandle{app.Handle()}
	first := makePlugin("first", false)
	native := first.Port.(*tauri.Plugin)
	if s := native.InitializationScript; s == nil || s.Script != "last" || s.ForMainFrameOnly {
		t.Fatal(s)
	}
	if err = RegisterPlugin(handle, first); err != nil {
		t.Fatal(err)
	}
	if err = RegisterPlugin(handle, makePlugin("bad", true)); err == nil || !strings.Contains(err.Error(), "bad config") {
		t.Fatal(err)
	}
	if err = RegisterPlugin(handle, makePlugin("last", false)); err != nil {
		t.Fatal(err)
	}
	if !RemovePlugin(handle, "notes") || RemovePlugin(handle, "notes") {
		t.Fatal("wrong removal result")
	}
	want := []string{"setup-first-null", "setup-bad-null", "drop-bad", "setup-last-null", "drop-first", "drop-last"}
	if !slices.Equal(events, want) {
		t.Fatalf("got %q, want %q", events, want)
	}
}

func TestPluginBuilderCommandContext(t *testing.T) {
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	pending, err := rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), "editor")
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()
	view, err := tauri.AdapterPairForTest(app, pending)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewPluginBuilder("notes")
	builder.Bind("reject", func(ctx context.Context, payload json.RawMessage) (any, error) {
		v, err := WebviewFromContext(ctx)
		if err != nil {
			return nil, err
		}
		h, err := AppHandleFromContext(ctx)
		if err != nil {
			return nil, err
		}
		scope, ok := ipc.CommandScopeFromContext(ctx)
		if !ok || len(scope.Allow) != 1 || string(scope.Allow[0]) != `"drafts"` {
			return nil, errors.New("wrong command scope")
		}
		if h != (appHandle{app.Handle()}) || v.Label() != "editor" || v.WindowLabel() != "main" {
			return nil, errors.New("wrong caller")
		}
		if _, ok := ipc.HeaderFromContext(ctx, "Tauri-Invoke-Key"); ok {
			return nil, errors.New("unexpected internal header")
		}
		if note, _ := ipc.HeaderFromContext(ctx, "X-Note"); note != "test" {
			return nil, errors.New("missing header")
		}
		return nil, tauricmd.Reject(map[string]any{"request": payload, "code": 41})
	})
	builder.BindAsync("bytes", func(ctx context.Context, payload json.RawMessage) (any, error) {
		r := tauricmd.NewRequest(ctx, "bytes", payload)
		if !r.Raw {
			return nil, errors.New("missing raw body")
		}
		return ipc.NewRawBinary(r.Body, ""), nil
	})
	builder.BindAsync("broken", func(context.Context, json.RawMessage) (any, error) { panic("should not escape") })
	if err := RegisterPlugin(app.Handle(), builder.Build()); err != nil {
		t.Fatal(err)
	}
	manager := tauri.AdapterManagerForTest(app)
	ctx := ipc.RuntimeGuard{}.Context(context.Background(), ipc.PageCall{Window: "main", Webview: "editor", ExactLabels: true})
	ctx = ipc.WithCommandScope(ctx, &ipc.CommandScope{Allow: []json.RawMessage{json.RawMessage(`"drafts"`)}})
	invoke := func(cmd string, current bool, body port.InvokeBody) port.InvokeResponse {
		t.Helper()
		ch := make(chan port.InvokeResponse, 1)
		resolver := port.NewInvokeResolver(view, func(_ port.Webview, _ string, r port.InvokeResponse, _, _ port.CallbackFn) { ch <- r }, cmd, 1, 2)
		msg := port.NewInvokeMessage(view, cmd, body, http.Header{"X-Note": {"test"}, "Tauri-Invoke-Key": {"hidden"}})
		if !manager.ExtendAPI("notes", port.Invoke{Context: ctx, DocumentCurrent: func() bool { return current }, Message: msg, Resolver: resolver}) {
			t.Fatal("missing", cmd)
		}
		select {
		case result := <-ch:
			return result
		case <-time.After(2 * time.Second):
			t.Fatal("unanswered", cmd)
		}
		return port.InvokeResponse{}
	}
	raw := port.NewInvokeBodyRaw([]byte{0, 1, 255})
	if got := invoke("bytes", true, raw); got.IsErr || got.Ok.Kind != port.InvokeResponseBodyRaw || !slices.Equal(got.Ok.Raw, raw.Raw) {
		t.Fatalf("bytes %+v", got)
	}
	payload := port.InvokeBody{JSON: json.RawMessage(`{"id":9}`)}
	if got := invoke("reject", true, payload); !got.IsErr || string(got.Err.Value) != `{"code":41,"request":{"id":9}}` {
		t.Fatalf("reject %s", got.Err.Value)
	}
	if got := invoke("bytes", false, raw); !got.IsErr {
		t.Fatal("stale request reached handler")
	}
	if got := invoke("broken", true, payload); !got.IsErr || got.Err.Error() != "Command handler panicked" {
		t.Fatalf("panic %s", got.Err.Value)
	}
}
