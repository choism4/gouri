package desktopadapter_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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
	"github.com/choism4/gouri/pkg/ipc/tauricmd"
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

// TestAFunctionBeforeTheRouterSeesTheCommand: the port must not carry out what the application's own function refuses,
// in whatever words. v0.5.0 gave it every command as well.
func TestAFunctionBeforeTheRouterSeesTheCommand(t *testing.T) {
	const cmd = "plugin:window|destroy"
	type function = func(ctx context.Context, r core.InvokeRequest, router *ipc.Router) core.InvokeResponse
	for name, c := range map[string]struct {
		f      function
		runs   bool
		answer string
	}{
		"passes it on": {func(ctx context.Context, r core.InvokeRequest, router *ipc.Router) core.InvokeResponse {
			return router.Handle(ctx, r)
		}, true, "null"},
		"passes it on with a limit of time": {func(ctx context.Context, r core.InvokeRequest, router *ipc.Router) core.InvokeResponse {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			return router.Handle(ctx, r)
		}, true, "null"},
		"refuses it": {func(_ context.Context, r core.InvokeRequest, _ *ipc.Router) core.InvokeResponse {
			return core.InvokeResponse{ID: r.ID, Error: "not in this window"}
		}, false, "not in this window"},
		"hides it": {func(_ context.Context, r core.InvokeRequest, _ *ipc.Router) core.InvokeResponse {
			return core.InvokeResponse{ID: r.ID, Error: "ERR_UNKNOWN_COMMAND: hidden"}
		}, false, "not found|hidden"},
		"refuses the answer": {func(ctx context.Context, r core.InvokeRequest, router *ipc.Router) core.InvokeResponse {
			_ = router.Handle(ctx, r)
			return core.InvokeResponse{ID: r.ID, Error: "too late"}
		}, false, "too late"},
		"panics": {func(context.Context, core.InvokeRequest, *ipc.Router) core.InvokeResponse { panic("x") }, false, "panicked"},
		"carries it out": {func(_ context.Context, r core.InvokeRequest, _ *ipc.Router) core.InvokeResponse {
			return core.InvokeResponse{ID: r.ID, OK: true, Data: "mine"}
		}, false, "mine"},
		"asks for another one": {func(ctx context.Context, r core.InvokeRequest, router *ipc.Router) core.InvokeResponse {
			r.Cmd = "plugin:window|close"
			return router.Handle(ctx, r)
		}, false, "not found|unknown command"},
	} {
		for _, own := range []bool{false, true} {
			router := ipc.NewRouter()
			router.SetPolicy(ipc.AllowAll())
			var seen []string
			direct := func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
				seen = append(seen, r.Cmd+" "+string(r.Args))
				return c.f(ctx, r, router)
			}
			raw := func(ctx context.Context, raw []byte) (string, error) {
				var r core.InvokeRequest
				if err := json.Unmarshal(raw, &r); err != nil {
					return "", err
				}
				return ipc.FormatResolveJS(direct(ctx, r))
			}
			for kind, o := range map[string]d.BindingOptions{"WithDirectIPCHandler": {Direct: direct}, "WithRouter": {Router: raw}} {
				// Without a policy of the runtime the router is first asked for its own, in the name of no command.
				for _, policy := range []*ipc.IPCPolicy{ipc.AllowAll(), nil} {
					seen = nil
					ran, answer := callNative(t, policy, o, cmd, own)
					said := false
					for _, words := range strings.Split(c.answer, "|") {
						said = said || strings.Contains(answer, words)
					}
					if ran != c.runs || policy != nil && !said {
						t.Errorf("a function that %s, %s, own bridge %v: ran = %v, want %v: %s", name, kind, own, ran, c.runs, answer)
					}
					if policy != nil && !slices.Equal(seen, []string{cmd + " {}"}) {
						t.Errorf("a function that %s, %s, own bridge %v, saw %q", name, kind, own, seen)
					}
				}
			}
		}
	}
}

// TestAFunctionBeforeTheRouterMayChangeTheArguments: the port gets those that the router got.
func TestAFunctionBeforeTheRouterMayChangeTheArguments(t *testing.T) {
	for _, change := range []bool{false, true} {
		for _, own := range []bool{false, true} {
			router := ipc.NewRouter()
			direct := func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
				if change {
					r.Args = json.RawMessage(`{"label":"changed"}`)
				}
				return router.Handle(ctx, r)
			}
			want := `{"label":"<main>"}`
			if change {
				want = `{"label":"changed"}`
			}
			raw := func(ctx context.Context, raw []byte) (string, error) {
				var r core.InvokeRequest
				if err := json.Unmarshal(raw, &r); err != nil {
					return "", err
				}
				return ipc.FormatResolveJS(direct(ctx, r))
			}
			for kind, o := range map[string]d.BindingOptions{"WithDirectIPCHandler": {Direct: direct}, "WithRouter": {Router: raw}} {
				got := ""
				page := nativePage{policy: ipc.AllowAll(), options: o, own: own, body: `{"label":"<main>"}`, port: func(i port.Invoke) bool {
					got = string(i.Message.Payload().JSON)
					if i.Message.Headers().Get("X-Token") != "1" {
						t.Errorf("changed %v, own bridge %v, %s: the port got the headers %v", change, own, kind, i.Message.Headers())
					}
					_ = i.Resolver.ResolveAny(nil)
					return true
				}}
				if answer := page.call(t, "plugin:window|destroy"); got != want {
					t.Errorf("changed %v, own bridge %v, %s: the port got %s, want %s: %s", change, own, kind, got, want, answer)
				}
			}
		}
	}
}

func TestCommandRejection(t *testing.T) {
	router := ipc.NewRouter()
	router.Bind("reject", func(context.Context, json.RawMessage) (any, error) {
		return nil, tauricmd.Reject(map[string]int{"code": 7})
	})
	router.Bind("text", func(context.Context, json.RawMessage) (any, error) {
		return nil, errors.New(`{"code":7}`)
	})
	for name, options := range map[string]d.BindingOptions{
		"direct": {Direct: router.DirectIPCHandler()},
		"captured": {Router: func(ctx context.Context, payload []byte) (string, error) {
			return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, payload))
		}},
	} {
		page := nativePage{policy: ipc.AllowAll(), options: options, body: "{}"}
		for cmd, want := range map[string]string{"reject": `{"code":7}`, "text": `"{\"code\":7}"`} {
			data, _ := json.Marshal(want)
			if got := page.call(t, cmd); got != string(data) {
				t.Errorf("%s %s got %s, want %s", name, cmd, got, data)
			}
		}
	}
}

func TestTauriRequestBinding(t *testing.T) {
	for _, tc := range []struct {
		name, body, json              string
		raw, own, registered, wantRaw bool
	}{
		{"direct", "\x00\xff", "", true, false, true, true},
		{"empty", "", "", true, false, true, true},
		{"array", "[0,255]", "[0,255]", false, false, true, false},
		{"ordinary", "\x00\xff", "[0,255]", true, false, false, true},
		{"gouri", "\x00\xff", "[0,255]", true, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := ipc.NewRouter()
			router.Bind("read", func(ctx context.Context, payload json.RawMessage) (any, error) {
				r := tauricmd.NewRequest(ctx, "read", payload)
				body := tc.body
				if !tc.wantRaw {
					body = tc.json
				}
				if r.Raw != tc.wantRaw || string(r.Body) != body || string(payload) != tc.json || (tc.json == "" && payload != nil) {
					t.Errorf("request %#v, args %q", r, payload)
				}
				return true, nil
			})
			o := d.BindingOptions{Direct: router.DirectIPCHandler(), Requests: []string{"another"}}
			if tc.registered {
				o.Requests = append(o.Requests, "read")
			}
			page := nativePage{policy: ipc.AllowAll(), options: o, body: tc.body, raw: tc.raw, own: tc.own}
			if got := page.call(t, "read"); got != `"true"` {
				t.Fatalf("reply %s", got)
			}
		})
	}
}

// TestThePortGetsTheBytes that the page sent, although the router reads them as JSON.
func TestThePortGetsTheBytes(t *testing.T) {
	router := ipc.NewRouter()
	raw := func(ctx context.Context, raw []byte) (string, error) {
		return ipc.FormatResolveJS(router.HandleRaw(ctx, raw))
	}
	for kind, o := range map[string]d.BindingOptions{"WithDirectIPCHandler": {Direct: router.Handle}, "WithRouter": {Router: raw}} {
		got := ""
		page := nativePage{policy: ipc.AllowAll(), options: o, body: "\x01\x02", raw: true, port: func(i port.Invoke) bool {
			got = string(i.Message.Payload().Raw)
			_ = i.Resolver.ResolveAny(nil)
			return true
		}}
		if answer := page.call(t, "plugin:window|destroy"); got != page.body {
			t.Errorf("%s: the port got %q: %s", kind, got, answer)
		}
	}
}

// TestNothingRunsForAPageThatHasGone while the application was asked.
func TestNothingRunsForAPageThatHasGone(t *testing.T) {
	for _, own := range []bool{false, true} {
		gone, ran := false, false
		router := ipc.NewRouter()
		page := nativePage{policy: ipc.AllowAll(), own: own, body: "{}", gone: &gone, port: func(i port.Invoke) bool {
			ran = true
			_ = i.Resolver.ResolveAny(nil)
			return true
		}, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			defer func() { gone = true }()
			return router.Handle(ctx, r)
		}}}
		if answer := page.call(t, "plugin:window|destroy"); ran || !strings.Contains(answer, "gone") {
			t.Errorf("own bridge %v: ran = %v: %s", own, ran, answer)
		}
	}
}

// TestTheSecondWayAsksToo: the engine broke off the first request when a navigation began, and the bridge repeats it as a
// message. The first way ends at the router, so its answer says nothing about a command of the port.
func TestTheSecondWayAsksToo(t *testing.T) {
	const cmd = "plugin:window|destroy"
	for _, hides := range []bool{false, true} {
		router, ran := ipc.NewRouter(), false
		page := nativePage{policy: ipc.AllowAll(), own: true, id: "q1", body: "{}", port: func(i port.Invoke) bool {
			ran = true
			_ = i.Resolver.ResolveAny(nil)
			return true
		}, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			if hides {
				return core.InvokeResponse{ID: r.ID, Error: "ERR_UNKNOWN_COMMAND: hidden"}
			}
			return router.Handle(ctx, r)
		}}, first: func(b *d.Bindings) {
			b.AnswerFirstWay("main", "q1", cmd, d.TauriOrigin(runtime.GOOS, false), ipc.ResponseEntry{Data: []byte("ERR_UNKNOWN_COMMAND: " + cmd)})
		}}
		if answer := page.call(t, cmd); ran == hides {
			t.Errorf("a function that hides it %v: ran = %v: %s", hides, ran, answer)
		}
	}
}

type user struct{} // a key that a function in front of the router uses

// TestTheCheckerIsAskedOnce, also about a command of which only the router knows that it is there.
func TestTheCheckerIsAskedOnce(t *testing.T) {
	for _, cmd := range []string{"plugin:window|destroy", "plugin:window|exists", "plugin:window|nobody", "plugin:mine|do", "greet"} {
		for _, own := range []bool{false, true} {
			router, asked, handled := ipc.NewRouter(), 0, 0
			router.SetCapabilityChecker(func(context.Context, string) error {
				if asked++; asked > 1 {
					return errors.New("the token was used already")
				}
				return nil
			})
			for _, name := range []string{"plugin:window|exists", "plugin:mine|do", "greet"} {
				router.Bind(name, func(ctx context.Context, _ json.RawMessage) (any, error) {
					handled++
					if ctx.Value(user{}) != "me" {
						return nil, errors.New("the value of the function is gone")
					}
					return "router", ctx.Err()
				})
			}
			page := nativePage{policy: ipc.AllowAll(), own: own, body: "{}", port: func(i port.Invoke) bool {
				if i.Message.Command() != "destroy" {
					return false
				}
				_ = i.Resolver.ResolveAny("port")
				return true
			}, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
				ctx, cancel := context.WithCancel(context.WithValue(ctx, user{}, "me"))
				defer cancel()
				return router.Handle(ctx, r)
			}}}
			answer, want, times := page.call(t, cmd), "router", 1
			switch {
			case cmd == "plugin:window|destroy":
				want, times = "port", 0
			case cmd == "plugin:window|nobody" && own:
				want, times = ipc.ErrCodeUnknownCommand, 0
			case cmd == "plugin:window|nobody":
				want, times = "Command nobody not found", 0
			}
			if asked != 1 || handled != times || !strings.Contains(answer, want) {
				t.Errorf("%s, own bridge %v: the checker was asked %d times, the handler %d: %s", cmd, own, asked, handled, answer)
			}
		}
	}
}

// The runtime cuts the name of a command at the second bar, and the policies see all of it. A pattern that allows the
// longer name must not run a command that is denied.
func TestALongerNameRunsNoCommandOfThePort(t *testing.T) {
	policy := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"},
		AllowedCommands: []string{"plugin:window|*"}, DeniedCommands: []string{"plugin:window|destroy"}}}}
	for _, cmd := range []string{"plugin:window|destroy|x", "plugin:window|destroy|", "plugin:window|destroy||", "plugin:window|start_dragging|x"} {
		for name, runtime := range map[string]*ipc.IPCPolicy{"all": ipc.AllowAll(), "rules": policy, "none": nil} {
			for _, own := range []bool{false, true} {
				router := ipc.NewRouter()
				router.SetPolicy(policy)
				if ran, answer := callNative(t, runtime, d.BindingOptions{Direct: router.Handle}, cmd, own); ran {
					t.Errorf("%q ran, runtime policy %s, own bridge %v: %s", cmd, name, own, answer)
				}
			}
		}
	}
}

// The transport of the port fetches the data of a channel with a command that no policy knows.
func TestTheRouterIsNotAskedAboutChannels(t *testing.T) {
	policy := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"greet"}}}}
	for _, runtime := range []*ipc.IPCPolicy{policy, nil} {
		router := ipc.NewRouter()
		router.SetPolicy(policy)
		_, answer := callNative(t, runtime, d.BindingOptions{Direct: router.Handle}, port.FetchChannelCommand, false)
		if !strings.Contains(answer, "data not found") { // the command ran, and there is no such data
			t.Errorf("the page reads %s", answer)
		}
	}
}

// v0.5.0 moved the window itself. If the runtime had a policy, that alone decided, so data-tauri-drag-region works in an
// application whose router knows its own commands only.
func TestDraggingAsksThePolicyOfTheRuntime(t *testing.T) {
	rule := func(deny ...string) *ipc.IPCPolicy {
		return &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"plugin:window|*"}, DeniedCommands: deny}}}
	}
	for _, cmd := range []string{"plugin:window|start_dragging", "plugin:window|toggle_maximize", "plugin:window|internal_toggle_maximize"} {
		for _, own := range []bool{false, true} {
			for _, c := range []struct {
				name    string
				runtime *ipc.IPCPolicy
				runs    bool
			}{{"allows all", ipc.AllowAll(), true}, {"has a rule", rule(), true}, {"denies it", rule(cmd), false}, {"is not there", nil, false}} {
				router := ipc.NewRouter()
				router.SetPolicy(&ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"greet"}}}})
				router.SetCapabilityChecker(func(_ context.Context, name string) error { return errors.New("only greet") })
				if ran, answer := callNative(t, c.runtime, d.BindingOptions{Direct: router.Handle}, cmd, own); ran != c.runs {
					t.Errorf("%s, own bridge %v, the policy of the runtime %s: ran = %v: %s", cmd, own, c.name, ran, answer)
				}
			}
		}
	}
}

// TestARefusalIsLogged once, whoever refuses a command of the port.
func TestARefusalIsLogged(t *testing.T) {
	const cmd = "plugin:window|destroy"
	var log strings.Builder
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(was)
	denies := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"*"}, DeniedCommands: []string{cmd}}}}
	for name, set := range map[string]func(*ipc.Router){
		"the policy of the router": func(r *ipc.Router) { r.SetPolicy(denies) },
		"the checker": func(r *ipc.Router) {
			r.SetCapabilityChecker(func(context.Context, string) error { return errors.New("no") })
		},
	} {
		for _, own := range []bool{false, true} {
			log.Reset()
			router := ipc.NewRouter()
			set(router)
			callNative(t, ipc.AllowAll(), d.BindingOptions{Direct: router.Handle}, cmd, own)
			if strings.Count(log.String(), "ipc_permission_denied") != 1 || !strings.Contains(log.String(), "cmd="+cmd) {
				t.Errorf("%s, own bridge %v: the log has %q", name, own, &log)
			}
		}
	}
}

// TestNoOtherCommandIsForDragging: the router and its checker decide about those that only sound like it, too.
func TestNoOtherCommandIsForDragging(t *testing.T) {
	for _, cmd := range []string{"close", "destroy", "maximize", "unmaximize", "minimize", "start_resize_dragging", "set_position"} {
		for _, own := range []bool{false, true} {
			router := ipc.NewRouter()
			router.SetCapabilityChecker(func(context.Context, string) error { return errors.New("only greet") })
			if ran, answer := callNative(t, ipc.AllowAll(), d.BindingOptions{Direct: router.Handle}, "plugin:window|"+cmd, own); ran {
				t.Errorf("%s ran, own bridge %v: %s", cmd, own, answer)
			}
		}
	}
}

// TestTheCheckerSeesTheScope of the policy for a command of the port.
func TestTheCheckerSeesTheScope(t *testing.T) {
	policy := &ipc.IPCPolicy{DefaultDeny: true, ScopedACL: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"plugin:window|destroy"},
		Scopes: []ipc.ScopedCommands{{Commands: []string{"plugin:window|destroy"}, Scope: ipc.CommandScope{Allow: []json.RawMessage{json.RawMessage(`"here"`)}}}}}}}
	for _, own := range []bool{false, true} {
		router := ipc.NewRouter()
		router.SetPolicy(policy)
		var scope *ipc.CommandScope
		router.SetCapabilityChecker(func(ctx context.Context, _ string) error {
			scope, _ = ipc.CommandScopeFromContext(ctx)
			return nil
		})
		ran, answer := callNative(t, ipc.AllowAll(), d.BindingOptions{Direct: router.Handle}, "plugin:window|destroy", own)
		if !ran || scope == nil || len(scope.Allow) != 1 {
			t.Errorf("own bridge %v: ran = %v, scope %+v: %s", own, ran, scope, answer)
		}
	}
}

// A checker can look at the headers of a request, over both bridges.
func TestTheCheckerSeesTheHeaders(t *testing.T) {
	for _, own := range []bool{false, true} {
		router := ipc.NewRouter()
		router.SetCapabilityChecker(func(ctx context.Context, _ string) error {
			if v, _ := ipc.HeaderFromContext(ctx, "X-Token"); v != "1" {
				return errors.New("no token")
			}
			return nil
		})
		if ran, answer := callNative(t, ipc.AllowAll(), d.BindingOptions{Direct: router.Handle}, "plugin:window|destroy", own); !ran {
			t.Errorf("own bridge %v: %s", own, answer)
		}
	}
}

// callNative sends cmd from the application's own page. A stand-in for the plugin "window" of the port says if it ran.
func callNative(t *testing.T, policy *ipc.IPCPolicy, o d.BindingOptions, cmd string, own bool) (ran bool, answer string) {
	t.Helper()
	answer = nativePage{policy: policy, options: o, own: own, body: "{}", port: func(i port.Invoke) bool {
		ran = true
		_ = i.Resolver.ResolveAny(nil)
		return true
	}}.call(t, cmd)
	return ran, answer
}

// nativePage calls a command of the port's plugin "window", which is port here.
type nativePage struct {
	installed bool // as when a program adds a translated plugin through WithTauriPlugins
	policy    *ipc.IPCPolicy
	options   d.BindingOptions
	own       bool // over window.__GOURI__
	body      string
	raw       bool   // the body is bytes
	gone      *bool  // the page has gone
	id        string // of a request of the bridge that came the first way as well
	first     func(*d.Bindings)
	port      func(port.Invoke) bool
	name      string                         // of the plugin of the port, "window" if empty
	meanwhile func(a *tauri.App, end func()) // after the request, instead of the wait for its answer. end ends the window
	aside     bool                           // the request comes on another thread, so the port has to wait for its own, and gone comes meanwhile
	wrapped   bool                           // the body has the arguments as text, as the bridge of Gouri sends them
}

func (p nativePage) call(t *testing.T, cmd string) string {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app, err := d.ConvertConfig(core.Config{App: core.AppConfig{UseTauriOrigin: true}}, d.Settings{})
	check(err)
	authority, err := d.BuildRuntimeAuthority(p.policy, runtime.GOOS)
	check(err)
	c := &tauri.Context{Config: app.Config, PackageInfo: app.Package, Authority: authority}
	b, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Plugin(&tauri.Plugin{Name: cmp.Or(p.name, "window"), ExtendAPI: p.port})
	check(err)
	b, err = d.ConnectIPC(d.IPCOptions{Policy: p.policy, Direct: p.options.Direct, Router: p.options.Router})(b, c, app)
	check(err)
	headers := http.NewHeaderMap()
	if p.options.Async == nil {
		p.options.Async = func(string, bool) bool { return true } // as an application without WithMainThreadCommands
	}
	bindings := d.NewBindings(p.options)
	if p.installed {
		bindings.DecidesItself(p.name)
	}
	b, err = bindings.Connect(b, c, app)
	check(err)
	if p.first != nil {
		p.first(bindings)
		headers.Insert(http.MustParseHeaderName("X-Gouri-Req-Id"), http.MustHeaderValue(p.id))
	}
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
	headers.Insert(http.MustParseHeaderName("X-Token"), http.MustHeaderValue("1"))
	headers.Insert(http.MustParseHeaderName("Tauri-Channel-Id"), http.MustHeaderValue("7"))
	if p.own {
		headers.Insert(http.MustParseHeaderName("X-Gouri-Contract"), http.MustHeaderValue("1"))
	}
	if p.wrapped {
		headers.Insert(http.MustParseHeaderName("X-Gouri-Args"), http.MustHeaderValue("json"))
		headers.Insert(http.MustParseHeaderName("X-Gouri-Req-Id"), http.MustHeaderValue("1"))
	}
	window, end := context.WithCancel(context.Background())
	defer end()
	key := tauri.AdapterManagerForTest(a).InvokeKey()
	checked, denial := (port.Protocol{Authority: c.Authority, InvokeKey: key, Policy: endingPolicy{c.DocumentPolicy, window}}).Authorize(w, port.InvokeRequest{
		Command: cmd, Callback: 1, Error: 2, URL: page, Headers: headers, Body: port.ProtocolBody{Data: []byte(p.body), Raw: p.raw}, InvokeKey: key, Context: context.Background(),
		Sender: rt.CommittedSender{Label: "view", URL: page.String(), MainFrame: true, IsCurrent: func() bool { return p.gone == nil || !*p.gone }},
	})
	if denial != "" {
		return denial
	}
	got := make(chan port.ProtocolReply, 1)
	if p.aside {
		sent := make(chan bool)
		go func() { sent <- w.Dispatch(checked, func(r port.ProtocolReply) { got <- r }) }()
		<-sent
		if p.gone != nil {
			*p.gone = true
		}
	} else {
		w.Dispatch(checked, func(r port.ProtocolReply) { got <- r })
	}
	if p.meanwhile != nil {
		p.meanwhile(a, end)
		return ""
	}
	data, _ := json.Marshal(string(answered(t, a, got).Body.Data))
	return string(data)
}

// endingPolicy ends the context of a request with that of its window, as a real one does.
type endingPolicy struct {
	port.DocumentPolicy
	window context.Context
}

func (p endingPolicy) Authorize(window, view, document, command string) (context.Context, string, error) {
	ctx, name, err := p.DocumentPolicy.Authorize(window, view, document, command)
	if ctx != nil {
		var end func()
		ctx, end = context.WithCancel(ctx)
		context.AfterFunc(p.window, end)
	}
	return ctx, name, err
}

// answered runs the tasks that other goroutines have for this thread until the answer is there.
func answered(t *testing.T, a *tauri.App, got <-chan port.ProtocolReply) port.ProtocolReply {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		select {
		case r := <-got:
			return r
		default:
			a.RunIteration(nil)
		}
	}
	t.Fatal("no answer in 10 s")
	return port.ProtocolReply{}
}
