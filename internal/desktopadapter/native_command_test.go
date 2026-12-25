package desktopadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// The port carries out plugin:window|destroy itself, without the router. What the router would say still counts, over
// both bridges: "two must both allow, every deny counts" (docs/security-model.md).
func TestTheRouterIsAskedAboutACommandOfThePort(t *testing.T) {
	const cmd = "plugin:window|destroy"
	rule := func(allow, deny []string) *ipc.IPCPolicy {
		return &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: allow, DeniedCommands: deny}}}
	}
	window := []string{"plugin:window|*"}
	checked := 0
	for _, c := range []struct {
		name            string
		runtime, router *ipc.IPCPolicy
		checker         ipc.CapabilityChecker
		runs            bool
	}{
		{"the router denies it, the runtime allows all", ipc.AllowAll(), rule(window, []string{cmd}), nil, false},
		{"the router denies it, the runtime has a rule", rule(window, nil), rule(window, []string{cmd}), nil, false},
		{"the router does not name it", ipc.AllowAll(), rule([]string{"greet"}, nil), nil, false},
		{"the router denies it alone", nil, rule(window, []string{cmd}), nil, false},
		{"the runtime denies it", rule(window, []string{cmd}), ipc.AllowAll(), nil, false},
		{"both allow it", rule(window, nil), rule(window, nil), nil, true},
		{"the runtime allows it, the router has no policy", ipc.AllowAll(), nil, nil, true},
		{"the router allows it, the runtime has no policy", nil, rule(window, nil), nil, true},
		{"the checker allows it", ipc.AllowAll(), nil, func(ctx context.Context, name string) error {
			checked++
			if name != cmd || ipc.NativeWindowLabelFromContext(ctx) != "main" {
				t.Errorf("the checker got %q of window %q", name, ipc.NativeWindowLabelFromContext(ctx))
			}
			return nil
		}, true},
		{"the checker refuses it", ipc.AllowAll(), nil, func(context.Context, string) error { return errors.New("not now") }, false},
		{"the checker panics", ipc.AllowAll(), nil, func(context.Context, string) error { panic("x") }, false},
	} {
		router := ipc.NewRouter()
		if c.router != nil {
			router.SetPolicy(c.router)
		}
		router.SetCapabilityChecker(c.checker)
		raw := func(ctx context.Context, raw []byte) (string, error) {
			return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
		}
		for kind, o := range map[string]d.BindingOptions{"WithDirectIPCHandler": {Direct: router.Handle}, "WithRouter": {Router: raw}} {
			for _, bridge := range []string{"__TAURI_INTERNALS__", "__GOURI__"} {
				t.Run(c.name+"/"+kind+"/"+bridge, func(t *testing.T) {
					checked = 0
					ran, answer := callNative(t, c.runtime, o, cmd, bridge == "__GOURI__")
					if ran != c.runs {
						t.Errorf("ran = %v, want %v: %s", ran, c.runs, answer)
					}
					if !c.runs && c.name != "the checker panics" && !strings.Contains(answer, ipc.ErrCodePermissionDenied) {
						t.Errorf("the page reads %s", answer)
					}
					if c.name == "the checker allows it" && checked != 1 {
						t.Errorf("the checker was asked %d times", checked)
					}
				})
			}
		}
	}
}

// callNative sends cmd from the application's own page. A stand-in for the plugin "window" of the port says if it ran.
func callNative(t *testing.T, policy *ipc.IPCPolicy, o d.BindingOptions, cmd string, own bool) (ran bool, answer string) {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app, err := d.ConvertConfig(core.Config{App: core.AppConfig{UseTauriOrigin: true}}, d.Settings{})
	check(err)
	authority, err := d.BuildRuntimeAuthority(policy, runtime.GOOS)
	check(err)
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(&tauri.Plugin{Name: "window", ExtendAPI: func(i port.Invoke) bool {
		ran = true
		_ = i.Resolver.ResolveAny(nil)
		return true
	}})
	check(err)
	b, err = d.ConnectIPC(d.IPCOptions{Policy: policy, Direct: o.Direct, Router: o.Router})(b, c, app)
	check(err)
	b, err = d.NewBindings(o).Connect(b, c, app)
	check(err)
	a, err := b.Build(c)
	check(err)
	defer a.Close()

	origin := d.TauriOrigin(runtime.GOOS, false)
	dir := t.TempDir()
	attrs := rt.NewWebviewAttributes(tauriutils.WebviewUrl{Kind: tauriutils.WebviewUrlCustomProtocol, Value: origin + "/"})
	attrs.DataDirectory = &dir
	pending, err := rt.NewPendingWebview(attrs, "view")
	check(err)
	defer pending.Close()
	w, err := tauri.AdapterPairForTest(a, pending)
	check(err)
	page, err := url.Parse(origin + "/page")
	check(err)
	headers := http.NewHeaderMap()
	if own {
		headers.Insert(http.MustParseHeaderName("X-Gouri-Contract"), http.MustHeaderValue("1"))
	}
	key := tauri.AdapterManagerForTest(a).InvokeKey()
	checked, denial := (port.Protocol{Authority: c.Authority, InvokeKey: key, Policy: c.DocumentPolicy}).Authorize(w, port.InvokeRequest{
		Command: cmd, Callback: 1, Error: 2, URL: page, Headers: headers, Body: port.ProtocolBody{Data: []byte("{}")}, InvokeKey: key, Context: context.Background(),
		Sender: rt.CommittedSender{Label: "view", URL: page.String(), MainFrame: true, IsCurrent: func() bool { return true }},
	})
	if denial != "" {
		return ran, denial
	}
	got := make(chan port.ProtocolReply, 1)
	w.Dispatch(checked, func(r port.ProtocolReply) { got <- r })
	r := <-got
	data, _ := json.Marshal(string(r.Body.Data))
	return ran, string(data)
}
