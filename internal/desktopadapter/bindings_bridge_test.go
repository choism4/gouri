package desktopadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestPluginBridgePrecedenceACLAndFallback(t *testing.T) {
	app, err := d.ConvertConfig(core.Config{App: core.AppConfig{UseTauriOrigin: true}}, d.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	router := ipc.NewRouter()
	var routerCalls atomic.Int32
	portcommand.Plugin{To: router}.Bind("plugin:translated|ping", func(_ context.Context, _ json.RawMessage) (any, error) {
		routerCalls.Add(1)
		return "from-router", nil
	})
	router.Bind("plugin:translated|own", func(context.Context, json.RawMessage) (any, error) { return "from-application", nil })
	router.Bind("plugin:custom|ping", func(_ context.Context, _ json.RawMessage) (any, error) {
		routerCalls.Add(1)
		return "custom-ok", nil
	})
	router.Bind("plugin:custom|not_found", func(_ context.Context, _ json.RawMessage) (any, error) {
		routerCalls.Add(1)
		return nil, errors.New(ipc.ErrCodeNotFound + ": missing item")
	})
	router.Bind("plugin:denied|secret", func(_ context.Context, _ json.RawMessage) (any, error) {
		routerCalls.Add(1)
		return "should-never-run", nil
	})
	policy := &ipc.IPCPolicy{
		DefaultDeny: true,
		Rules: []ipc.CapabilityRule{{
			Local:   true,
			Windows: []string{"main"},
			AllowedCommands: []string{
				"plugin:translated|ping",
				"plugin:translated|other",
				"plugin:translated|own",
				"plugin:custom|ping",
				"plugin:custom|not_found",
				"plugin:nobody|ping",
				"absent",
			},
		}},
	}
	authority, err := d.BuildRuntimeAuthority(policy, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	fake := &runtimetest.Fake{}
	b := tauri.AdapterBuilderForTest(fake)
	var managerCalls atomic.Int32
	b, err = b.Plugin(&tauri.Plugin{
		Name: "translated",
		ExtendAPI: func(i port.Invoke) bool {
			managerCalls.Add(1)
			_ = i.Resolver.ResolveAny("from-manager")
			return true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err = d.ConnectIPC(d.IPCOptions{Policy: policy})(b, c, app)
	if err != nil {
		t.Fatal(err)
	}
	plain := false
	bindings := d.NewBindings(d.BindingOptions{
		Router: func(ctx context.Context, raw []byte) (string, error) {
			if plain { // as applications wrote it before v0.4
				return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
			}
			return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, raw))
		},
	})
	b, err = bindings.Connect(b, c, app)
	if err != nil {
		t.Fatal(err)
	}
	a, err := b.Build(c)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	dir := t.TempDir()
	origin := "tauri://localhost"
	if runtime.GOOS == "windows" {
		origin = "http://tauri.localhost"
	}
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: origin + "/"})
	attrs.DataDirectory = &dir
	pending, err := rt.NewPendingWebview(attrs, "view")
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Close()
	w, err := tauri.AdapterPairForTest(a, pending)
	if err != nil {
		t.Fatal(err)
	}

	key := tauri.AdapterManagerForTest(a).InvokeKey()
	u, _ := url.Parse(origin + "/page")
	proto := port.Protocol{
		Authority: c.Authority,
		InvokeKey: key,
		Policy:    c.DocumentPolicy,
	}
	headers := http.NewHeaderMap()
	call := func(cmd string) (isErr bool, body string) {
		t.Helper()
		req := port.InvokeRequest{
			Command:   cmd,
			Callback:  1,
			Error:     2,
			URL:       u,
			Headers:   headers,
			Body:      port.ProtocolBody{Data: []byte("{}")},
			Sender:    rt.CommittedSender{Label: "view", URL: origin + "/page", MainFrame: true, IsCurrent: func() bool { return true }},
			InvokeKey: key,
			Context:   context.Background(),
		}
		checked, denial := proto.Authorize(w, req)
		if denial != "" {
			return true, denial
		}
		got := make(chan port.ProtocolReply, 1)
		if !w.Dispatch(checked, func(r port.ProtocolReply) { got <- r }) {
			t.Fatalf("Dispatch returned false for %s", cmd)
		}
		rep := answered(t, a, got)
		return rep.IsErr, string(rep.Body.Data)
	}

	// 1. Refused by ACL never reaches router or manager.
	beforeR, beforeM := routerCalls.Load(), managerCalls.Load()
	isErr, body := call("plugin:denied|secret")
	if !isErr || (!strings.Contains(body, "not allowed") && !strings.Contains(body, "not in allowlist")) || routerCalls.Load() != beforeR || managerCalls.Load() != beforeM {
		t.Fatalf("denied: isErr=%v body=%q routerDelta=%d mgrDelta=%d", isErr, body, routerCalls.Load()-beforeR, managerCalls.Load()-beforeM)
	}

	// 2. Translated plugin registered in manager wins over the command of a plugin of pkg/plugin, but not over a handler
	// that the application has bound itself.
	beforeR, beforeM = routerCalls.Load(), managerCalls.Load()
	isErr, body = call("plugin:translated|ping")
	if isErr || body != `"from-manager"` || managerCalls.Load() != beforeM+1 || routerCalls.Load() != beforeR {
		t.Fatalf("translated|ping: isErr=%v body=%q mgrDelta=%d routerDelta=%d", isErr, body, managerCalls.Load()-beforeM, routerCalls.Load()-beforeR)
	}

	if isErr, body = call("plugin:translated|own"); isErr || body != `"from-application"` || managerCalls.Load() != beforeM+1 {
		t.Fatalf("translated|own: isErr=%v body=%q mgrDelta=%d", isErr, body, managerCalls.Load()-beforeM)
	}

	// 3. Unknown plugin in manager reaches app router and returns its reply.
	beforeR = routerCalls.Load()
	isErr, body = call("plugin:custom|ping")
	if isErr || body != `"custom-ok"` || routerCalls.Load() != beforeR+1 {
		t.Fatalf("custom|ping: isErr=%v body=%q routerDelta=%d", isErr, body, routerCalls.Load()-beforeR)
	}

	if isErr, body = call("absent"); !isErr || body != `"Command absent not found"` {
		t.Errorf("unknown Tauri command: isErr=%v body=%q", isErr, body)
	}

	// 4. Plugin unknown to both manager and router returns upstream "plugin <name> not found".
	isErr, body = call("plugin:nobody|ping")
	if !isErr || body != `"plugin nobody not found"` {
		t.Fatalf("nobody|ping: isErr=%v body=%q", isErr, body)
	}

	// 5. Real ERR_NOT_FOUND from a router plugin handler is NOT rewritten.
	isErr, body = call("plugin:custom|not_found")
	if !isErr || !strings.Contains(body, ipc.ErrCodeNotFound) || strings.Contains(body, "plugin custom not found") {
		t.Fatalf("custom|not_found: isErr=%v body=%q", isErr, body)
	}

	// 6. window.__GOURI__ says that it wants the contract of pkg/plugin, so the router comes first. What the router
	// does not know goes to the manager.
	headers.Insert(http.MustParseHeaderName("X-Gouri-Contract"), http.MustHeaderValue("1"))
	if isErr, body = call("absent"); !isErr || !strings.Contains(body, ipc.ErrCodeUnknownCommand) {
		t.Errorf("unknown Gouri command: isErr=%v body=%q", isErr, body)
	}
	for _, plain = range []bool{false, true} {
		for cmd, want := range map[string]string{
			"plugin:translated|ping":  `"from-router"`,
			"plugin:translated|own":   `"from-application"`,
			"plugin:translated|other": `"from-manager"`,
			"plugin:custom|ping":      `"custom-ok"`,
		} {
			if isErr, body = call(cmd); isErr || body != want {
				t.Errorf("%s over the bridge of Gouri: isErr=%v body=%q", cmd, isErr, body)
			}
		}
	}
	if isErr, body = call("plugin:nobody|ping"); !isErr || !strings.Contains(body, ipc.ErrCodeUnknownCommand) {
		t.Errorf("nobody|ping over the bridge of Gouri: isErr=%v body=%q", isErr, body)
	}
}
