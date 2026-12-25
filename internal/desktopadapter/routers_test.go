package desktopadapter_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	d "github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/portcommand"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// What an application does between its pages and its commands has to keep the effect that it had in v0.5.0, where the
// plugins of pkg/plugin carried out the commands that a plugin of the port has now.

const destroy, list = "plugin:window|destroy", "plugin:window|list" // the port has only the first

// both gives one function to both options, and calls the page over both bridges.
func both(t *testing.T, name, cmd, body string, direct ipc.DirectIPCHandler, check func(own bool, ran []string, answer string) bool) {
	t.Helper()
	raw := func(ctx context.Context, raw []byte) (string, error) {
		var r core.InvokeRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		return ipc.FormatResolveJS(direct(ctx, r))
	}
	for kind, o := range map[string]d.BindingOptions{"WithDirectIPCHandler": {Direct: direct}, "WithRouter": {Router: raw}} {
		for _, own := range []bool{false, true} {
			var ran []string
			page := nativePage{policy: ipc.AllowAll(), own: own, body: body, options: o, port: func(i port.Invoke) bool {
				if "plugin:window|"+i.Message.Command() == list {
					return false
				}
				ran = append(ran, string(i.Message.Payload().JSON))
				_ = i.Resolver.ResolveAny("from the port")
				return true
			}}
			if answer := page.call(t, cmd); !check(own, ran, answer) {
				t.Errorf("%s, %s, own bridge %v: the port ran %q, the page got %s", name, kind, own, ran, answer)
			}
		}
	}
}

func says(value any) core.InvokeHandler {
	return func(context.Context, json.RawMessage) (any, error) {
		if err, ok := value.(error); ok {
			return nil, err
		}
		return value, nil
	}
}

func inner(r *ipc.Router) ipc.FallbackHandler {
	return func(ctx context.Context, cmd string, args json.RawMessage) (any, error) {
		resp := r.Handle(ctx, core.InvokeRequest{ID: "inner", Cmd: cmd, Args: args})
		if !resp.OK {
			return nil, errors.New(resp.Error)
		}
		return resp.Data, nil
	}
}

func TestEveryRouterHasItsSay(t *testing.T) {
	no := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"*"}, DeniedCommands: []string{destroy}}}}
	router := func(change func(*ipc.Router)) *ipc.Router {
		r := ipc.NewRouter()
		if change != nil {
			change(r)
		}
		return r
	}
	nested := func(change func(*ipc.Router)) ipc.DirectIPCHandler {
		return router(func(r *ipc.Router) { r.SetFallback(inner(router(change))) }).Handle
	}
	chain := func(change func(*ipc.Router)) ipc.DirectIPCHandler {
		first, second := router(nil), router(change)
		return func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := first.Handle(ctx, r)
			if strings.HasPrefix(resp.Error, ipc.ErrCodeUnknownCommand) {
				resp = second.Handle(ctx, r)
			}
			return resp
		}
	}
	for how, routers := range map[string]func(func(*ipc.Router)) ipc.DirectIPCHandler{"in the other": nested, "after the other": chain,
		"alone": func(change func(*ipc.Router)) ipc.DirectIPCHandler { return router(change).Handle }} {
		for name, c := range map[string]struct {
			change func(*ipc.Router)
			cmd    string
			runs   bool // by the port
			answer string
		}{
			"nothing":  {nil, destroy, true, "from the port"},
			"a policy": {func(r *ipc.Router) { r.SetPolicy(no) }, destroy, false, ipc.ErrCodePermissionDenied},
			"a checker": {func(r *ipc.Router) {
				r.SetCapabilityChecker(func(context.Context, string) error { return errors.New("not now") })
			}, destroy, false, "not now"},
			"a handler":          {func(r *ipc.Router) { r.Bind(list, says("mine")) }, list, false, "mine"},
			"a refusing handler": {func(r *ipc.Router) { r.Bind(destroy, says(errors.New("mine says no"))) }, destroy, false, "mine says no"},
			"a refusing fallback": {func(r *ipc.Router) {
				r.SetFallback(func(context.Context, string, json.RawMessage) (any, error) {
					return nil, errors.New("the rest is forbidden")
				})
			}, destroy, false, "the rest is forbidden"},
		} {
			both(t, "a router "+how+" with "+name, c.cmd, "{}", routers(c.change), func(_ bool, ran []string, answer string) bool {
				return (len(ran) > 0) == c.runs && strings.Contains(answer, c.answer)
			})
		}
	}
}

// TestAPluginGivesWayToThePort over the bridge of @tauri-apps/api, and only where the port has the command.
func TestAPluginGivesWayToThePort(t *testing.T) {
	for _, cmd := range []string{destroy, list} {
		router := ipc.NewRouter()
		portcommand.Plugin{To: router}.Bind(cmd, says("from the plugin"))
		both(t, cmd, cmd, "{}", router.Handle, func(own bool, ran []string, answer string) bool {
			first := !own && cmd == destroy
			return (len(ran) > 0) == first && strings.Contains(answer, "from the port") == first
		})
		// Bound under another name, or asked for in place of another command, it is the plugin's own.
		if !router.Alias("mine", cmd) {
			t.Fatal("no alias")
		}
		both(t, "an alias", "mine", "{}", router.Handle, func(_ bool, ran []string, answer string) bool {
			return len(ran) == 0 && strings.Contains(answer, "from the plugin")
		})
		both(t, "another command", "plugin:window|close", "{}", func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			r.Cmd = cmd
			return router.Handle(ctx, r)
		}, func(_ bool, ran []string, answer string) bool {
			return len(ran) == 0 && strings.Contains(answer, "from the plugin")
		})
	}
}

// TestTheHandlerSeesTheResult and can replace it, whoever has carried out the command.
func TestTheHandlerSeesTheResult(t *testing.T) {
	for _, cmd := range []string{destroy, list} {
		router := ipc.NewRouter()
		portcommand.Plugin{To: router}.Bind(cmd, says("from the plugin"))
		saw := any(nil)
		both(t, cmd, cmd, "{}", func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := router.Handle(ctx, r)
			saw, resp.Data = resp.Data, "redacted"
			return resp
		}, func(own bool, _ []string, answer string) bool {
			want := "from the plugin"
			if cmd == destroy && !own {
				want = "from the port"
			}
			return saw == want && strings.Contains(answer, "redacted")
		})
	}
}

// TestThePortHasTheArgumentsOfTheRouter: a handler that leaves some out, or asks twice, or later.
func TestThePortHasTheArgumentsOfTheRouter(t *testing.T) {
	const victim = `{"label":"victim"}`
	for name, args := range map[string]json.RawMessage{"none": nil, "empty ones": {}} {
		plain := ipc.NewRouter()
		both(t, name, destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			return plain.Handle(ctx, core.InvokeRequest{ID: r.ID, Cmd: r.Cmd, Args: args})
		}, func(_ bool, ran []string, _ string) bool { return slices.Equal(ran, []string{"{}"}) })
	}
	router := ipc.NewRouter()
	portcommand.Plugin{To: router}.Bind(destroy, says("from the plugin"))
	both(t, "twice", destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		_ = router.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: r.Cmd, Args: json.RawMessage(`{"label":"a"}`)})
		return router.Handle(ctx, core.InvokeRequest{ID: "2", Cmd: r.Cmd, Args: json.RawMessage(`{"label":"b"}`)})
	}, func(own bool, ran []string, _ string) bool {
		return own || slices.Equal(ran, []string{`{"label":"a"}`, `{"label":"b"}`})
	})
	late, before := make(chan core.InvokeResponse, 1), make(chan bool)
	both(t, "too late", destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		go func() {
			<-before
			late <- ipc.NewRouter().Handle(ctx, r)
		}()
		return core.InvokeResponse{ID: r.ID, OK: true, Data: "later"}
	}, func(_ bool, ran []string, answer string) bool {
		before <- true
		resp := <-late // nobody runs it any more, and the router says so
		return len(ran) == 0 && strings.Contains(answer, "later") && strings.HasPrefix(resp.Error, ipc.ErrCodeUnknownCommand)
	})
}

// TestOneNameHasOneMeaning: encoding/json reads "Label" as label, and the port does not. A handler that judges the
// arguments must not see others than the port.
func TestOneNameHasOneMeaning(t *testing.T) {
	for args, sees := range map[string]string{
		`{"label":"victim"}`:                                     "refused",
		`{"label":"victim","Label":"main"}`:                      ipc.ErrCodeInvalidArgs,
		`{"Label":"main","label":"victim"}`:                      ipc.ErrCodeInvalidArgs,
		`{"options":{"url":"x"},"options":{}}`:                   ipc.ErrCodeInvalidArgs,
		`{"options":[{"\u212aey":"victim","key":"main"}]}`:       ipc.ErrCodeInvalidArgs,
		`{"label":"main","value":{"label":1},"x":[{"label":2}]}`: "from the port",
	} {
		router := ipc.NewRouter()
		both(t, args, destroy, args, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			var a struct{ Label string }
			if err := json.Unmarshal(r.Args, &a); err != nil || a.Label != "main" {
				return core.InvokeResponse{ID: r.ID, Error: "refused"}
			}
			return router.Handle(ctx, r)
		}, func(_ bool, ran []string, answer string) bool {
			return strings.Contains(answer, sees) && (len(ran) > 0) == (sees == "from the port")
		})
	}
}

// TestThePageListensWithoutTheHandler: before the port, the page did that itself, so no handler expects it.
func TestThePageListensWithoutTheHandler(t *testing.T) {
	strict := func(_ context.Context, r core.InvokeRequest) core.InvokeResponse {
		return core.InvokeResponse{ID: r.ID, Error: "not on my list"}
	}
	for cmd, passes := range map[string]bool{"plugin:event|listen": true, "plugin:event|unlisten": true, "plugin:event|emit": false} {
		for _, own := range []bool{false, true} {
			ran := false
			answer := nativePage{policy: ipc.AllowAll(), own: own, body: "{}", name: "event", options: d.BindingOptions{Direct: strict}, port: func(i port.Invoke) bool {
				ran = true
				_ = i.Resolver.ResolveAny(1)
				return true
			}}.call(t, cmd)
			if want := passes && !own; ran != want {
				t.Errorf("%s, own bridge %v: ran = %v: %s", cmd, own, ran, answer)
			}
		}
	}
	policy := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"plugin:event|emit"}}}}
	if answer := (nativePage{policy: policy, body: "{}", name: "event", port: func(port.Invoke) bool { t.Error("it listens"); return true }}).call(t, "plugin:event|listen"); !strings.Contains(answer, "not allowed") && !strings.Contains(answer, "denied") {
		t.Errorf("the policy forbids it: %s", answer)
	}
}

// TestThePortAnswersInEveryCase: with bytes, with an error, not at all because it panics, and too late for a caller on
// the main thread. The handler of the application sees the same as the page.
func TestThePortAnswersInEveryCase(t *testing.T) {
	for name, c := range map[string]struct {
		port     func(port.Invoke) bool
		main, ok bool
		answer   string
	}{
		"bytes": {func(i port.Invoke) bool {
			_ = i.Resolver.Resolve(port.NewInvokeResponseBodyRaw([]byte("\x01raw")))
			return true
		}, false, true, `"\u0001raw"`},
		"number": {func(i port.Invoke) bool { _ = i.Resolver.ResolveAny(1.5); return true }, false, true, `"1.5"`},
		"error":  {func(i port.Invoke) bool { _ = i.Resolver.Reject("no such window"); return true }, false, false, "no such window"},
		"panic":  {func(port.Invoke) bool { panic("x") }, false, false, "Command handler panicked"},
		"later":  {func(i port.Invoke) bool { go func() { _ = i.Resolver.ResolveAny("late") }(); return true }, false, true, "late"},
		"never":  {func(port.Invoke) bool { return true }, true, false, "cannot be waited for on the main thread"},
	} {
		router, saw := ipc.NewRouter(), false
		portcommand.Plugin{To: router}.Bind(destroy, says("from the plugin"))
		direct := func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := router.Handle(ctx, r)
			saw = resp.OK
			return resp
		}
		page := nativePage{policy: ipc.AllowAll(), body: "{}", port: c.port, options: d.BindingOptions{Direct: direct, OnMainThread: func() bool { return c.main }}}
		if answer := page.call(t, destroy); !strings.Contains(answer, c.answer) || saw != c.ok {
			t.Errorf("%s: ok = %v: %s", name, saw, answer)
		}
	}
	// The commands that pass by the handler.
	for _, gone := range []*bool{nil, new(bool)} {
		want := "Command handler panicked"
		if gone != nil {
			want = "the page that sent the request is gone"
		}
		page := nativePage{policy: ipc.AllowAll(), body: "{}", aside: true, gone: gone, options: d.BindingOptions{Direct: ipc.NewRouter().Handle}, port: func(port.Invoke) bool { panic("x") }}
		if answer := page.call(t, "plugin:window|start_dragging"); !strings.Contains(answer, want) {
			t.Errorf("a panic while dragging, page gone %v: %s", gone != nil, answer)
		}
	}
}

// TestNoHandlerWaitsForAPageThatHasGone, whether the port never gets the command or never answers it.
func TestNoHandlerWaitsForAPageThatHasGone(t *testing.T) {
	for _, reached := range []bool{false, true} {
		router, came, back := ipc.NewRouter(), make(chan bool, 1), make(chan string, 1)
		portcommand.Plugin{To: router}.Bind(destroy, says("from the plugin"))
		page := nativePage{policy: ipc.AllowAll(), body: "{}", port: func(port.Invoke) bool { came <- true; return true }, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := router.Handle(ctx, r)
			back <- resp.Error
			return resp
		}}}
		page.meanwhile = func(a *tauri.App, end func()) {
			if reached {
				for len(came) == 0 {
					a.RunIteration(nil)
				}
				end()
			} else {
				a.Close()
			}
			select {
			case got := <-back:
				if !strings.Contains(got, "the page that sent the request is gone") {
					t.Errorf("reached %v: %s", reached, got)
				}
			case <-time.After(5 * time.Second):
				t.Errorf("reached %v: the handler still waits", reached)
			}
		}
		page.call(t, destroy)
	}
}

// TestThePortReadsWhatTheHandlerRead, and not what a page writes around it.
func TestThePortReadsWhatTheHandlerRead(t *testing.T) {
	router := ipc.NewRouter()
	for _, own := range []bool{false, true} {
		saw, ran := "", ""
		answer := nativePage{policy: ipc.AllowAll(), own: own, wrapped: true, body: `{"json":"{\"label\":\"main\"}","label":"victim"}`, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			saw = string(r.Args)
			return router.Handle(ctx, r)
		}}, port: func(i port.Invoke) bool {
			ran = string(i.Message.Payload().JSON)
			_ = i.Resolver.ResolveAny(nil)
			return true
		}}.call(t, destroy)
		if want := `{"label":"main"}`; saw != want || ran != want {
			t.Errorf("own bridge %v: the handler saw %s, the port ran %s: %s", own, saw, ran, answer)
		}
	}
}
