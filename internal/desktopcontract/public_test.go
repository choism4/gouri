// Package desktopcontract_test exercises public entry points. Native construction
// is reserved for the guarded desktop jobs.
package desktopcontract_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/plugin"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/runtime"
)

var _ func(...runtime.AppOption) (core.App, error) = runtime.NewApp

type appContract interface {
	core.App
	plugin.FullWindowController
	plugin.WindowGeometryController
	plugin.WindowTitleController
	plugin.CursorPositionController
	plugin.WindowStateController
	plugin.WindowMetricsController
	plugin.WindowOuterPositionController
	plugin.WindowThemeController
	plugin.WindowChromeController
	plugin.WindowLifecycleController
	plugin.WindowFlagsController
	// window_state.WindowDecorationsController is intentionally omitted:
	// no desktop App (darwin, linux, windows) implements IsWindowDecorated or
	// SetWindowDecorated today, so window_state does not save or restore the frame.
	AppIdentifier() string
	core.MainThreadDispatcher
	core.MonitorProvider
	core.NativeWindowController
	core.WindowLifecycleHookSetter
	EmitTo(string, string, any) error
}
type windowContract interface {
	core.Window
	core.WindowReloader
	core.NativeWindowProvider
}

type service struct{}

func (service) WindowLabel(ctx context.Context) string { return ipc.WindowLabelFromContext(ctx) }

// Freeze the literal public wire format independently of any adapter codec.
func TestInvokeTrace(t *testing.T) {
	r := ipc.NewRouter()
	r.SetPolicy(&ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{Windows: []string{"tools"}, AllowedOrigins: []string{"gouri://localhost"}, AllowedCommands: []string{"windowLabel", "echo", "fail", "empty", "unknown", "panic"}}}})
	r.Bind("panic", func(context.Context, json.RawMessage) (any, error) { panic("fixture") })
	if err := r.BindStruct(&service{}); err != nil {
		t.Fatal(err)
	}
	r.Bind("echo", func(_ context.Context, args json.RawMessage) (any, error) { return args, nil })
	r.Bind("fail", func(context.Context, json.RawMessage) (any, error) { return nil, errors.New("cancelled") })
	r.Bind("empty", func(context.Context, json.RawMessage) (any, error) { return []string(nil), nil })
	ctx := ipc.WithNativeWindowLabel(context.Background(), "tools")
	ctx = ipc.WithOrigin(ctx, "gouri://localhost")
	for _, tc := range []struct{ name, input, want string }{
		{"panic", `{"id":"06","cmd":"panic"}`, `{"id":"06","ok":false,"data":null,"error":"ERR_HANDLER_PANIC: command \"panic\" panicked: fixture"}`},
		{"empty command", `{"id":"07","cmd":""}`, `{"id":"07","ok":false,"data":null,"error":"ERR_UNKNOWN_COMMAND: command name must not be empty"}`},
		{"raw", `{"id":"01","cmd":"echo","args":{"v":9007199254740993}}`, `{"id":"01","ok":true,"data":{"v":9007199254740993}}`},
		{"binding", `{"id":"02","cmd":"windowLabel","windowLabel":"main"}`, `{"id":"02","ok":true,"data":"tools"}`},
		{"nil slice", `{"id":"03","cmd":"empty"}`, `{"id":"03","ok":true,"data":[]}`},
		{"error", `{"id":"04","cmd":"fail"}`, `{"id":"04","ok":false,"data":null,"error":"cancelled"}`},
		{"missing", `{"id":"05","cmd":"unknown"}`, `{"id":"05","ok":false,"data":null,"error":"ERR_UNKNOWN_COMMAND: unknown command \"unknown\""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := r.HandleRaw(ctx, []byte(tc.input))
			checkJSON(t, resp, tc.want)
			js, err := ipc.FormatResolveJS(resp)
			if err != nil || js != "window.__GOURI_INTERNALS__.resolve("+tc.want+");" {
				t.Fatalf("resolve = %q, %v", js, err)
			}
		})
	}
	if got := r.HandleRaw(ctx, []byte("{")); got.Error != "ERR_INVALID_JSON: unexpected end of JSON input" {
		t.Fatal(got)
	}
	r.Bind("echo", func(context.Context, json.RawMessage) (any, error) { return "second", nil })
	raw := []byte(`{"id":"8","cmd":"echo"}`)
	checkJSON(t, r.HandleRaw(ctx, raw), `{"id":"8","ok":true,"data":"second"}`)
	r.Unbind("echo")
	checkJSON(t, r.HandleRaw(ctx, raw), `{"id":"8","ok":false,"data":null,"error":"ERR_UNKNOWN_COMMAND: unknown command \"echo\""}`)
}
func TestPublicMessages(t *testing.T) {
	checkJSON(t, core.InvokeRequest{ID: "1", Cmd: "read"}, `{"id":"1","cmd":"read"}`)
	checkJSON(t, core.InvokeRequest{ID: "2", Cmd: "read", Args: json.RawMessage("null")}, `{"id":"2","cmd":"read","args":null}`)
	checkJSON(t, core.EventMessage{Event: "ready"}, `{"event":"ready"}`)
	checkJSON(t, core.EventMessage{Event: "ready", Payload: []int{1}}, `{"event":"ready","payload":[1]}`)
	for _, tc := range []struct {
		payload any
		want    string
	}{
		{nil, `window.dispatchEvent(new CustomEvent("gouri://ready", { detail: null }));`},
		{[]string(nil), `window.dispatchEvent(new CustomEvent("gouri://ready", { detail: [] }));`},
		{"x\u2028y", `window.dispatchEvent(new CustomEvent("gouri://ready", { detail: "x\u2028y" }));`},
	} {
		js, err := ipc.FormatEmitJS("ready", tc.payload)
		if err != nil || js != tc.want {
			t.Errorf("emit = %q, %v", js, err)
		}
	}
}
func checkJSON(t *testing.T, v any, want string) {
	t.Helper()
	got, err := json.Marshal(v)
	if err != nil || string(got) != want {
		t.Fatalf("wire = %s, %v, want %s", got, err, want)
	}
}

func TestDesktopValue(t *testing.T) {
	guitest.Require(t)
	app, err := runtime.NewApp()
	// During step 2 there is no tagged app value. As soon as the adapter
	// returns one, exercise the same plugin assertions on both builds.
	if portBuild && app == nil && err != nil && err.Error() == "runtime: gouri_port requires the Tauri application and tauriruntimewry adapter" {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := app.(appContract); !ok {
		t.Fatalf("incomplete runtime %T", app)
	}
	checkPlatform(t, app)
}

func TestNavigationWire(t *testing.T) {
	if runtime.NavigationLinkClicked != "link_clicked" {
		t.Fatal(runtime.NavigationLinkClicked)
	}
}
