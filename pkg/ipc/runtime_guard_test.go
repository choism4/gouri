package ipc

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

const (
	guardedCmd = "plugin:fs|remove"
	ungranted  = "plugin:fs|mkdir"
)

func removePolicy(t *testing.T) *IPCPolicy {
	return policyFrom(t, map[string]string{"d.json": `{"identifier":"d","windows":["main"],"permissions":["fs:allow-remove",{"identifier":"fs:scope","allow":[{"path":"$HOME/x"}]}]}`})
}

// countingRouter has a handler for every command of the tests.
func countingRouter(ran map[string]int) *Router {
	r := NewRouter()
	for _, cmd := range []string{guardedCmd, ungranted, "own_command"} {
		r.Bind(cmd, func(context.Context, json.RawMessage) (any, error) { ran[cmd]++; return nil, nil })
	}
	return r
}

// rawFor is what applications pass to WithRouter.
func rawFor(r *Router) func(context.Context, []byte) (string, error) {
	return func(ctx context.Context, raw []byte) (string, error) {
		return FormatResolveJSContext(ctx, r.HandleRaw(ctx, raw))
	}
}

// handlerPaths are the ways a runtime reaches a router.
func handlerPaths(r *Router) map[string]RuntimeGuard {
	return map[string]RuntimeGuard{
		"direct": {Direct: r.DirectIPCHandler()},
		"raw":    {Raw: rawFor(r)},
	}
}

// deliver does what a runtime does with a message: authorize, then dispatch.
func deliver(g RuntimeGuard, call PageCall, cmd string) error {
	if err := g.Authorize(call, cmd); err != nil {
		return err
	}
	ctx := g.Context(context.Background(), call)
	if g.Direct != nil {
		g.Direct(ctx, core.InvokeRequest{ID: "1", Cmd: cmd})
	} else if g.Raw != nil {
		_, _ = g.Raw(ctx, BuildRawRequestEnvelope("1", cmd, nil, call.Window))
	}
	return nil
}

func TestWhicheverSideHasAPolicyDecides(t *testing.T) {
	own := PageCall{Window: "main", Origin: ownPage, PageURL: ownPage + "/"}
	for _, tc := range []struct {
		name            string
		runtime, router func(*testing.T) *IPCPolicy
		want            map[string]bool
	}{
		{"neither", nil, nil, map[string]bool{guardedCmd: false, ungranted: false, "own_command": true}},
		{"runtime only", removePolicy, nil, map[string]bool{guardedCmd: true, ungranted: false, "own_command": true}},
		{"router only", nil, removePolicy, map[string]bool{guardedCmd: true, ungranted: false, "own_command": true}},
		{"both", removePolicy, removePolicy, map[string]bool{guardedCmd: true, ungranted: false, "own_command": true}},
		{"runtime allows all, router does not", func(*testing.T) *IPCPolicy { return AllowAll() }, removePolicy,
			map[string]bool{guardedCmd: true, ungranted: false, "own_command": true}},
		{"router allows all, runtime does not", removePolicy, func(*testing.T) *IPCPolicy { return AllowAll() },
			map[string]bool{guardedCmd: true, ungranted: false, "own_command": true}},
		{"runtime allows all", func(*testing.T) *IPCPolicy { return AllowAll() }, nil,
			map[string]bool{guardedCmd: true, ungranted: true, "own_command": true}},
		{"router denies the own command", nil, func(*testing.T) *IPCPolicy { return &IPCPolicy{DefaultDeny: true} },
			map[string]bool{guardedCmd: false, ungranted: false, "own_command": false}},
	} {
		ran := map[string]int{}
		r := countingRouter(ran)
		if tc.router != nil {
			r.SetPolicy(tc.router(t))
		}
		for path, g := range handlerPaths(r) {
			if tc.runtime != nil {
				g.Policy = tc.runtime(t)
			}
			for cmd, want := range tc.want {
				ran[cmd] = 0
				_ = deliver(g, own, cmd)
				if (ran[cmd] == 1) != want || ran[cmd] > 1 {
					t.Errorf("%s, %s handler: %s ran %d times, want %v", tc.name, path, cmd, ran[cmd], want)
				}
				ran[cmd] = 0
				_ = deliver(g, PageCall{Window: "main", Origin: "https://evil.example"}, cmd)
				if ran[cmd] != 0 {
					t.Errorf("%s, %s handler: another site ran %s", tc.name, path, cmd)
				}
			}
		}
	}
}

func TestPolicyChangesTakeEffectOnTheNextCall(t *testing.T) {
	own := PageCall{Window: "main", Origin: ownPage}
	ran := map[string]int{}
	r := countingRouter(ran)
	for path, g := range handlerPaths(r) {
		steps := []struct {
			name string
			do   func()
			want bool
		}{
			{"nothing set", func() {}, false},
			{"router set later", func() { r.SetPolicy(removePolicy(t)) }, true},
			{"router cleared", func() { r.SetPolicy(nil) }, false},
			{"runtime set later", func() { g.Policy = removePolicy(t) }, true},
			{"router refuses as well", func() { r.SetPolicy(&IPCPolicy{DefaultDeny: true}) }, false},
			{"router cleared again", func() { r.SetPolicy(nil) }, true},
			{"runtime cleared", func() { g.Policy = nil }, false},
		}
		for _, s := range steps {
			s.do()
			ran[guardedCmd] = 0
			err := deliver(g, own, guardedCmd)
			if (ran[guardedCmd] == 1) != s.want {
				t.Errorf("%s handler, %s: ran=%v err=%v, want %v", path, s.name, ran[guardedCmd] == 1, err, s.want)
			}
		}
	}
}

func TestCommandsBeforeOrWithoutARouter(t *testing.T) {
	own := PageCall{Window: "main", Origin: ownPage}
	custom := 0
	handler := func(context.Context, []byte) (string, error) { custom++; return "", nil }
	for name, g := range map[string]RuntimeGuard{"no handler yet": {}, "handler without a router": {Raw: handler}} {
		err := g.Authorize(own, guardedCmd)
		if err == nil || !strings.Contains(err.Error(), "capabilities/default.json") {
			t.Errorf("%s: plugin command: %v", name, err)
		}
		for _, cmd := range []string{"__gouri_internal_start_dragging", "plugin:window|start_dragging"} {
			if g.Authorize(own, cmd) == nil {
				t.Errorf("%s: %s allowed", name, cmd)
			}
		}
		if err := g.Authorize(own, "own_command"); err != nil {
			t.Errorf("%s: own command: %v", name, err)
		}
		g.Policy = removePolicy(t)
		if err := g.Authorize(own, guardedCmd); err != nil {
			t.Errorf("%s: the runtime's policy does not decide: %v", name, err)
		}
	}
	// A handler that panics on the question is a handler without a router.
	g := RuntimeGuard{Raw: func(context.Context, []byte) (string, error) { panic("x") }}
	if g.Authorize(own, guardedCmd) == nil {
		t.Error("a panicking handler allowed the command")
	}
}

func TestTheQuestionRunsNoHandler(t *testing.T) {
	r := NewRouter()
	r.SetPolicy(AllowAll())
	ran := 0
	r.SetFallback(func(context.Context, string, json.RawMessage) (any, error) { ran++; return nil, nil })
	r.SetCapabilityChecker(func(context.Context, string) error { ran++; return nil })
	for path, g := range handlerPaths(r) {
		if err := g.Authorize(PageCall{Window: "main", Origin: ownPage}, guardedCmd); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if ran != 0 {
		t.Errorf("the question ran application code %d times", ran)
	}
}

func TestRuntimePolicyCarriesItsScopesToTheRouter(t *testing.T) {
	r := NewRouter()
	var scope *CommandScope
	r.Bind(guardedCmd, func(ctx context.Context, _ json.RawMessage) (any, error) {
		scope, _ = CommandScopeFromContext(ctx)
		return nil, nil
	})
	for path, g := range handlerPaths(r) {
		scope, g.Policy = nil, removePolicy(t)
		if err := deliver(g, PageCall{Window: "main", Origin: ownPage}, guardedCmd); err != nil {
			t.Fatal(err)
		}
		if scope == nil || len(scope.Allow) != 1 {
			t.Errorf("%s handler: scope = %+v", path, scope)
		}
	}
}

// The one-hop HTTP path, with a JSON and with a binary body.
func TestDirectHTTPUsesTheRuntimePolicy(t *testing.T) {
	ran := map[string]int{}
	r := countingRouter(ran)
	raw := NewDirectIPCHandlerFromRaw(func(_ context.Context, cmd string, _ json.RawMessage) RawIPCResponse {
		ran[cmd]++
		return RawIPCResponse{Data: []byte{0, 1}, OK: true, IsBinary: true}
	})
	handler := r.DirectIPCHandler()
	call := func(ctx context.Context, origin, cmd, _, body string) int {
		ran[cmd] = 0
		headers := map[string]string{}
		if origin != "" {
			headers["Origin"] = origin
		}
		_, _, _, handled := ServeDirectIPCHTTP(ctx, handler, http.MethodPost, "gouri://localhost/__ipc__/"+strings.ReplaceAll(cmd, "|", "%7C"), headers, []byte(body))
		if !handled {
			t.Fatal("not handled")
		}
		return ran[cmd]
	}
	for contentType, tc := range map[string]struct {
		handler DirectIPCHandler
		body    string
	}{
		"json":        {r.DirectIPCHandler(), `{}`},
		"binary":      {r.DirectIPCHandler(), `{"__gouri_raw_b64__":"AAEC"}`},
		"raw handler": {raw, `{}`},
	} {
		handler = tc.handler
		body := tc.body
		without := RuntimeGuard{}.SchemeContext(context.Background())
		with := RuntimeGuard{Policy: removePolicy(t)}.SchemeContext(context.Background())
		if call(without, ownPage, guardedCmd, contentType, body) != 0 {
			t.Errorf("%s: ran without a policy", contentType)
		}
		if call(with, ownPage, guardedCmd, contentType, body) != 1 {
			t.Errorf("%s: the runtime's policy does not count", contentType)
		}
		if call(with, ownPage, ungranted, contentType, body) != 0 {
			t.Errorf("%s: ran a command that was not granted", contentType)
		}
		if call(with, "https://evil.example", guardedCmd, contentType, body) != 0 || call(with, "null", guardedCmd, contentType, body) != 0 {
			t.Errorf("%s: another site ran the command", contentType)
		}
		if call(with, "", "own_command", contentType, body) != 0 {
			t.Errorf("%s: a page without an address ran an own command", contentType)
		}
	}
}

func TestOwnOriginsAreExact(t *testing.T) {
	for _, dev := range []string{"http://localhost:1420", "http://192.168.0.10:1420/", "http://localhost:1420/app/index.html"} {
		g := RuntimeGuard{Policy: removePolicy(t), Origins: []string{dev}}
		if err := g.Authorize(PageCall{Window: "main", Origin: OriginFromURL(dev), PageURL: dev}, guardedCmd); err != nil {
			t.Errorf("devUrl %s: %v", dev, err)
		}
		for _, other := range []string{"http://localhost:1421", "http://localhost:14200", "http://192.168.0.10:14200", "https://localhost:1420", "http://127.0.0.1:1420", "http://localhost:1420@evil.example/", "about:blank", ""} {
			if g.Authorize(PageCall{Window: "main", Origin: OriginFromURL(other), PageURL: other}, guardedCmd) == nil {
				t.Errorf("devUrl %s: %q counts as own", dev, other)
			}
		}
	}
	for _, bad := range []string{"", "*", "http://localhost:*", "http://*.e.com", "localhost:80", "http://a@localhost", "http://localhost/x", "file:///x", "http://localhost?x", "about:blank"} {
		if got, err := ExactOrigin(bad); err == nil {
			t.Errorf("ExactOrigin(%q) = %q", bad, got)
		}
	}
	if got, err := ExactOrigin(" HTTP://LocalHost:80/ "); err != nil || got != "http://localhost" {
		t.Errorf("ExactOrigin = %q, %v", got, err)
	}
}

func TestBlankDocuments(t *testing.T) {
	g := RuntimeGuard{Policy: removePolicy(t), Origins: []string{"http://localhost:1420"}}
	blank := PageCall{Window: "main", Origin: "about:blank", PageURL: "about:blank"}
	if g.Authorize(blank, guardedCmd) == nil {
		t.Error("a blank page is trusted")
	}
	blank.AppDocument = true
	if err := g.Authorize(blank, guardedCmd); err != nil {
		t.Errorf("a document the application loaded: %v", err)
	}
	// The mark belongs to blank documents only.
	if g.Authorize(PageCall{Window: "main", Origin: "https://evil.example", AppDocument: true}, guardedCmd) == nil {
		t.Error("the mark trusts another site")
	}
	if g.Authorize(PageCall{Window: "main", Origin: "null", PageURL: "about:blank", AppDocument: true}, guardedCmd) == nil {
		t.Error("the mark trusts a sandboxed frame")
	}
	// LocalOrigins of a policy is the complete list.
	g.Policy.LocalOrigins = []string{"gouri://localhost"}
	if g.Authorize(blank, guardedCmd) == nil {
		t.Error("LocalOrigins does not replace the blank document")
	}
	if g.Authorize(PageCall{Window: "main", Origin: "http://localhost:1420"}, guardedCmd) == nil {
		t.Error("LocalOrigins does not replace the devUrl")
	}
}

func TestDisabledWindowStaysDisabled(t *testing.T) {
	off := &IPCPolicy{DisableIPCWindows: []string{"main"}}
	own := PageCall{Window: "main", Origin: ownPage}
	ran := map[string]int{}
	r := countingRouter(ran)
	for path, g := range handlerPaths(r) {
		g.Policy = off
		if g.Authorize(own, "own_command") == nil {
			t.Errorf("%s: disabled in the runtime", path)
		}
		r.SetPolicy(off)
		g.Policy = removePolicy(t)
		_ = deliver(g, own, "own_command")
		_ = deliver(g, own, guardedCmd)
		if len(ran) != 0 {
			t.Errorf("%s: disabled in the router, ran %v", path, ran)
		}
		r.SetPolicy(nil)
	}
}

func TestAliasIsCheckedUnderItsOwnName(t *testing.T) {
	r := NewRouter()
	ran := 0
	r.Bind("summarizeProject", func(context.Context, json.RawMessage) (any, error) { ran++; return nil, nil })
	if !r.Alias("summarize_project", "summarizeProject") || r.Alias("x", "missing") {
		t.Fatal("Alias")
	}
	r.SetPolicy(policyFrom(t, map[string]string{"d.json": `{"identifier":"d","windows":["main"],"permissions":["allow-summarize-project"]}`}))
	call := func(cmd string) bool {
		return r.HandleWithOrigin(context.Background(), "main", ownPage, core.InvokeRequest{ID: "1", Cmd: cmd}).OK
	}
	if !call("summarize_project") || ran != 1 {
		t.Error("the granted name does not work")
	}
	if call("summarizeProject") {
		t.Error("the name that was not granted works")
	}
}
