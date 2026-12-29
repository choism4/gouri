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
	// Asks the next router whatever the first one says, also after a refusal.
	careless := func(change func(*ipc.Router)) ipc.DirectIPCHandler {
		first, second := router(change), router(nil)
		return func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := first.Handle(ctx, r)
			if !resp.OK {
				resp = second.Handle(ctx, r)
			}
			return resp
		}
	}
	for how, routers := range map[string]func(func(*ipc.Router)) ipc.DirectIPCHandler{"in the other": nested, "after the other": chain, "before a careless one": careless,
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
				want := c.answer
				if how == "before a careless one" && !c.runs && c.cmd == destroy {
					want = ipc.ErrCodeUnknownCommand // the last word, as in v0.5.0, but nothing runs
				}
				return (len(ran) > 0) == c.runs && strings.Contains(answer, want)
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
	both(t, "one after the other with different ones", destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		first := ipc.NewRouter().Handle(ctx, core.InvokeRequest{ID: "1", Cmd: r.Cmd, Args: json.RawMessage(`{"label":"a"}`)})
		_ = ipc.NewRouter().Handle(ctx, core.InvokeRequest{ID: "2", Cmd: r.Cmd, Args: json.RawMessage(`{"label":"b"}`)})
		return first
	}, func(_ bool, ran []string, answer string) bool {
		return len(ran) == 0 && strings.Contains(answer, ipc.ErrCodeUnknownCommand)
	})
	for name, change := range map[string]func(*core.InvokeRequest){
		"append": func(r *core.InvokeRequest) { r.Args = append(r.Args[:0], `{"label":"nobody"}`...) },
		"copy":   func(r *core.InvokeRequest) { copy(r.Args, `{"label":"nobody"}`) },
		"decode": func(r *core.InvokeRequest) { _ = json.Unmarshal([]byte(`{"label":"nobody"}`), &r.Args) },
	} {
		both(t, "written over, "+name, destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			change(&r)
			return ipc.NewRouter().Handle(ctx, r)
		}, func(_ bool, ran []string, _ string) bool { return slices.Equal(ran, []string{`{"label":"nobody"}`}) })
	}
	both(t, "written over after the router", destroy, victim, func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		resp := ipc.NewRouter().Handle(ctx, r)
		copy(r.Args, `{"label":"nobody"}`)
		return resp
	}, func(_ bool, ran []string, _ string) bool { return slices.Equal(ran, []string{victim}) })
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

// inTask answers as an async command of Tauri does.
func inTask(i port.Invoke) bool {
	i.Resolver.RespondAsync(func() (port.IpcResponse, *port.InvokeError) {
		return port.NewInvokeResponseBodyJSON(`"from a task"`), nil
	})
	return true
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
		"number":                  {func(i port.Invoke) bool { _ = i.Resolver.ResolveAny(1.5); return true }, false, true, `"1.5"`},
		"error":                   {func(i port.Invoke) bool { _ = i.Resolver.Reject("no such window"); return true }, false, false, "no such window"},
		"panic":                   {func(port.Invoke) bool { panic("x") }, false, false, "Command handler panicked"},
		"later":                   {func(i port.Invoke) bool { go func() { _ = i.Resolver.ResolveAny("late") }(); return true }, false, true, "late"},
		"never":                   {func(port.Invoke) bool { return true }, true, false, "cannot be waited for on the main thread"},
		"task":                    {inTask, false, true, "from a task"},
		"task of the main thread": {inTask, true, true, "from a task"},
	} {
		router, saw := ipc.NewRouter(), false
		portcommand.Plugin{To: router}.Bind(destroy, says("from the plugin"))
		direct := func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			resp := router.Handle(ctx, r)
			saw = resp.OK
			return resp
		}
		page := nativePage{policy: ipc.AllowAll(), body: "{}", port: c.port, options: d.BindingOptions{Direct: direct, Async: func(string, bool) bool { return !c.main }, OnMainThread: func() bool { return c.main }}}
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
			resp := router.Handle(context.WithoutCancel(ctx), r)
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

// TestNobodyHasTheCommand: the page of @tauri-apps/api hears it in the words of Tauri.
func TestNobodyHasTheCommand(t *testing.T) {
	both(t, "nobody", list, "{}", ipc.NewRouter().Handle, func(own bool, _ []string, answer string) bool {
		return own && strings.Contains(answer, ipc.ErrCodeUnknownCommand) || !own && answer == `"\"Command list not found\""`
	})
}

// TestAPageCannotEndTheApplication with a name that has no command, nor with whatever makes the runtime panic.
func TestAPageCannotEndTheApplication(t *testing.T) {
	for _, own := range []bool{false, true} {
		for _, cmd := range []string{"plugin:window", "plugin:window|", "plugin:window|a|b", "plugin:", "plugin:|x", "plugin", "|", "a|b"} {
			answer := nativePage{policy: ipc.AllowAll(), own: own, body: "{}", options: d.BindingOptions{Direct: ipc.NewRouter().Handle}, port: func(port.Invoke) bool { return false }}.call(t, cmd)
			if want := `"\"Command  not found\""`; !own && cmd == "plugin:window" && answer != want {
				t.Errorf("%q: %s, not %s", cmd, answer, want)
			}
			if answer == "" {
				t.Errorf("%q, own bridge %v: no answer", cmd, own)
			}
		}
	}
	if answer := d.AnsweredForTest(func() ipc.ResponseEntry { panic("on purpose") }); answer.OK || strings.Contains(string(answer.Data), "purpose") || !strings.Contains(string(answer.Data), ipc.ErrCodeHandlerPanic) {
		t.Error(answer.OK, string(answer.Data))
	}
}

// TestSomeCommandsNeedTheLoop, also if WithMainThreadCommands names them.
func TestSomeCommandsNeedTheLoop(t *testing.T) {
	all := d.NewBindings(d.BindingOptions{Async: func(string, bool) bool { return false }})
	for cmd, beside := range map[string]bool{
		"plugin:app|fetch_data_store_identifiers": true, "plugin:app|remove_data_store": true, "plugin:window|create": true,
		"plugin:webview|create_webview": true, "plugin:webview|create_webview_window": true,
		"plugin:webview|reparent": true, "plugin:webview|webview_close": true, destroy: false, "mine": false,
	} {
		if got := all.BesideForTest(cmd); got != beside {
			t.Errorf("%s: %v", cmd, got)
		}
	}
	all.DecidesItself("dialog")
	for cmd, beside := range map[string]bool{"plugin:dialog|open": true, "plugin:dialogs|open": false, "dialog": false} {
		if got := all.BesideForTest(cmd); got != beside {
			t.Errorf("%s: %v", cmd, got)
		}
	}
}

func TestVariablesOfAProgramAreNotTwice(t *testing.T) {
	const env = `{"program":"x","options":{"env":{"http_proxy":"a","HTTP_PROXY":"b"},"cwd":null}}`
	for args, want := range map[string]string{env: "", `{"program":"x","Program":"y"}`: "Program", `{"options":{"cwd":"a","CWD":"b"}}`: "CWD",
		`{"options":{"env":{}},"Options":{}}`: "Options"} {
		if got := d.TwiceForTest("plugin:shell|spawn", []byte(args)); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
	if d.TwiceForTest("plugin:other|spawn", []byte(env)) == "" {
		t.Error("another plugin can mean something else with it")
	}
}

// TestAHandlerNeedNotWait longer than it wants for a command that does not answer.
func TestAHandlerNeedNotWait(t *testing.T) {
	router := ipc.NewRouter()
	portcommand.Plugin{To: router}.Bind(destroy, says("from the plugin"))
	answer := nativePage{policy: ipc.AllowAll(), body: "{}", port: func(port.Invoke) bool { return true }, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		ctx, end := context.WithTimeout(ctx, 20*time.Millisecond)
		defer end()
		return router.Handle(ctx, r)
	}}}.call(t, destroy)
	if !strings.Contains(answer, context.DeadlineExceeded.Error()) {
		t.Error(answer)
	}
	back := make(chan string, 1)
	nativePage{policy: ipc.AllowAll(), body: "{}", port: func(port.Invoke) bool { t.Error("nobody waits for it, and it runs"); return true }, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
		ctx, end := context.WithCancel(ctx)
		end()
		resp := router.Handle(ctx, r)
		back <- resp.Error
		return resp
	}}, meanwhile: func(a *tauri.App, _ func()) {
		if got := <-back; !strings.Contains(got, context.Canceled.Error()) {
			t.Error(got)
		}
		for range 20 { // the main thread gets to it now
			a.RunIteration(nil)
		}
	}}.call(t, destroy)
}

// TestTheDataOfAnEventIsFree: it can have any names, and the port does not read them.
func TestTheDataOfAnEventIsFree(t *testing.T) {
	for args, passes := range map[string]bool{
		`{"event":"count","payload":{"a":3,"A":1}}`:          true,
		`{"event":"count","payload":[{"a":3,"A":1}]}`:        true,
		`{"event":"count","Event":"other","payload":1}`:      false,
		`{"event":"count","payload":1,"Payload":2}`:          false,
		`{"event":"count","target":{"kind":"a","Kind":"b"}}`: false,
	} {
		for _, cmd := range []string{"plugin:event|emit", "plugin:event|emit_to"} {
			for _, own := range []bool{false, true} {
				ran := false
				answer := nativePage{policy: ipc.AllowAll(), own: own, body: args, name: "event", options: d.BindingOptions{Direct: ipc.NewRouter().Handle}, port: func(i port.Invoke) bool {
					ran = string(i.Message.Payload().JSON) == args
					_ = i.Resolver.ResolveAny(nil)
					return true
				}}.call(t, cmd)
				if ran != passes {
					t.Errorf("%s %s, own bridge %v: ran = %v: %s", cmd, args, own, ran, answer)
				}
			}
		}
	}
	// Other commands have no such data.
	if answer := (nativePage{policy: ipc.AllowAll(), body: `{"payload":{"a":3,"A":1}}`, options: d.BindingOptions{Direct: ipc.NewRouter().Handle}, port: inTask}).call(t, destroy); !strings.Contains(answer, ipc.ErrCodeInvalidArgs) {
		t.Error(answer)
	}
}

// TestNamesAreComparedAfterTheHandler too: text that the port could not read hides them, until the handler writes it anew.
func TestNamesAreComparedAfterTheHandler(t *testing.T) {
	router := ipc.NewRouter()
	for _, body := range []string{`{"json":"{\"label\":\"victim\",\"Label\":\"main\",\"x\":\"\\ud800\"}"}`, `{"label":"victim"}`} {
		ran := ""
		answer := nativePage{policy: ipc.AllowAll(), wrapped: true, body: body, options: d.BindingOptions{Direct: func(ctx context.Context, r core.InvokeRequest) core.InvokeResponse {
			if len(r.Args) > 0 {
				var all map[string]any
				if err := json.Unmarshal(r.Args, &all); err != nil {
					return core.NewInvokeErrorResponse(r.ID, err)
				}
				r.Args, _ = json.Marshal(all)
			}
			return router.Handle(ctx, r)
		}}, port: func(i port.Invoke) bool {
			ran = string(i.Message.Payload().JSON)
			_ = i.Resolver.ResolveAny(nil)
			return true
		}}.call(t, destroy)
		if strings.Contains(ran, "victim") {
			t.Errorf("%s: the port ran %s: %s", body, ran, answer)
		}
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

// With both plugins installed, a Tauri guest calls message with buttons. Its
// permissions do not add the names used by the Gouri guest to the Tauri API.
func TestTranslatedPluginKeepsGouriAliasesOnTheGouriBridge(t *testing.T) {
	for _, pair := range []struct{ plugin, alias, upstream string }{
		{"dialog", "ask", "message"},
		{"dialog", "confirm", "message"},
		{"process", "relaunch", "restart"},
		{"fs", "watch_immediate", "watch"},
		{"window-state", "restore_state_current", "restore_state"},
	} {
		prefix := "plugin:" + pair.plugin + "|"
		cmd, gate := prefix+pair.alias, prefix+pair.upstream
		policy := &ipc.IPCPolicy{DefaultDeny: true, ScopedACL: true, Rules: []ipc.CapabilityRule{{
			ID: "default", Local: true, Windows: []string{"main"}, AllowedCommands: []string{gate},
		}}}
		for _, tc := range []struct {
			own, translated bool
			command, want   string
		}{
			{false, true, cmd, "Command " + cmd + " not allowed by ACL"},
			{true, true, cmd, "from Gouri"},
			{false, true, gate, "from Tauri"},
			{false, false, cmd, "from Gouri"},
		} {
			router := ipc.NewRouter()
			router.SetPolicy(policy)
			portcommand.Plugin{To: router}.Bind(cmd, says("from Gouri"))
			portcommand.Plugin{To: router}.Bind(gate, says("from Gouri"))
			page := nativePage{policy: policy, name: pair.plugin, installed: tc.translated, own: tc.own, body: "{}", options: d.BindingOptions{Direct: router.Handle}, port: func(i port.Invoke) bool {
				if i.Message.Command() != pair.upstream {
					return false
				}
				_ = i.Resolver.ResolveAny("from Tauri")
				return true
			}}
			body, _ := json.Marshal(tc.want)
			want, _ := json.Marshal(string(body))
			if answer := page.call(t, tc.command); answer != string(want) {
				t.Errorf("%s own=%t translated=%t: %s, want %q", tc.command, tc.own, tc.translated, answer, tc.want)
			}
		}
	}
}

func TestTranslatedDialogWithoutPublicHandlers(t *testing.T) {
	const cmd = "plugin:dialog|ask"
	policy := &ipc.IPCPolicy{DefaultDeny: true, ScopedACL: true, Rules: []ipc.CapabilityRule{{
		ID: "default", Local: true, Windows: []string{"main"}, AllowedCommands: []string{"plugin:dialog|message"},
	}}}
	page := nativePage{policy: policy, name: "dialog", installed: true, body: "{}", port: func(i port.Invoke) bool {
		t.Error("Tauri has no separate ask command")
		return false
	}}
	if got := page.call(t, cmd); !strings.Contains(got, "Command "+cmd+" not allowed by ACL") {
		t.Errorf("unexpected response %q", got)
	}
}

// A Tauri plugin built without an optional command must not regain it
// from the Gouri plugin with the same name. Direct application handlers
// and the Gouri bridge keep their original behavior.
func TestOptionalPluginCommand(t *testing.T) {
	const name = "plugin:fs|watch"
	for _, tc := range []struct {
		installed, own, custom bool
		want                   string
	}{
		{true, false, false, `"\"Command watch not found\""`},
		{true, true, false, `"\"legacy\""`},
		{false, false, false, `"\"legacy\""`},
		{true, false, true, `"\"app\""`},
	} {
		router := ipc.NewRouter()
		if tc.custom {
			router.Bind(name, says("app"))
		} else {
			portcommand.Plugin{To: router}.Bind(name, says("legacy"))
		}
		page := nativePage{policy: ipc.AllowAll(), name: "fs", installed: tc.installed, own: tc.own, body: "{}", port: func(port.Invoke) bool { return false }, options: d.BindingOptions{Direct: router.Handle}}
		if got := page.call(t, name); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestPluginRejection(t *testing.T) {
	const cmd = "plugin:biometric|authenticate"
	for _, registered := range []bool{false, true} {
		router := ipc.NewRouter()
		if registered {
			portcommand.Plugin{To: router}.Bind(cmd, says("unused"))
		}
		for name, options := range map[string]d.BindingOptions{
			"direct": {Direct: router.DirectIPCHandler()},
			"captured": {Router: func(ctx context.Context, payload []byte) (string, error) {
				return ipc.FormatResolveJSContext(ctx, router.HandleRaw(ctx, payload))
			}},
		} {
			for _, raw := range []string{`{"code":"userCancel","message":"Canceled."}`, `"{\"code\":7}"`, `[1,null]`, `false`, `0`, `null`, `""`} {
				page := nativePage{policy: ipc.AllowAll(), options: options, body: "{}", installed: true, name: "biometric",
					port: func(i port.Invoke) bool {
						_ = i.Resolver.InvokeError(port.InvokeError{Value: json.RawMessage(raw)})
						return true
					}}
				want, _ := json.Marshal(raw)
				if got := page.call(t, cmd); got != string(want) {
					t.Errorf("%s bound=%t: got %s, want %s", name, registered, got, want)
				}
			}
		}
	}
}

func TestGuestOnlyPlugin(t *testing.T) {
	const name = "plugin:fs|exists"
	for _, tc := range []struct {
		own, custom, override bool
		want                  string
	}{
		{false, false, false, `"\"plugin fs not found\""`},
		{true, false, false, `"\"legacy\""`},
		{false, true, false, `"\"app\""`},
		{false, false, true, `"\"registered\""`},
	} {
		router := ipc.NewRouter()
		if tc.custom {
			router.Bind(name, says("app"))
		} else {
			portcommand.Plugin{To: router}.Bind(name, says("legacy"))
		}
		page := nativePage{policy: ipc.AllowAll(), own: tc.own, body: "{}", options: d.BindingOptions{Direct: router.Handle}, first: func(b *d.Bindings) { b.GuestOnly("fs") }}
		if tc.override {
			page.name, page.installed = "fs", true
			page.port = func(i port.Invoke) bool { _ = i.Resolver.ResolveAny("registered"); return true }
		}
		if got := page.call(t, name); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}
