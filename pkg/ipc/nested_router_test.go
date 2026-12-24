package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

// nestedRouters returns a router that passes every call on to an inner router,
// as applications do to put their own checks before a plugin.
func nestedRouters(outerPolicy, innerPolicy *IPCPolicy, ran map[string]int, scopes map[string]bool) *Router {
	inner := NewRouter()
	inner.SetPolicy(innerPolicy)
	for _, cmd := range []string{guardedCmd, ungranted, "own_command"} {
		inner.Bind(cmd, func(ctx context.Context, _ json.RawMessage) (any, error) {
			ran[cmd]++
			_, scopes[cmd] = CommandScopeFromContext(ctx)
			return nil, nil
		})
	}
	outer := NewRouter()
	outer.SetPolicy(outerPolicy)
	pass := func(ctx context.Context, cmd string, args json.RawMessage) (any, error) {
		resp := inner.Handle(ctx, core.InvokeRequest{ID: "inner", Cmd: cmd, Args: args})
		if !resp.OK {
			return nil, errors.New("inner router refused")
		}
		return nil, nil
	}
	outer.SetFallback(pass)
	outer.Bind("redirect", func(ctx context.Context, args json.RawMessage) (any, error) {
		return pass(ctx, ungranted, args)
	})
	return outer
}

func TestNestedRouterUsesThePolicyOfTheOuterOne(t *testing.T) {
	own := PageCall{Window: "main", Origin: ownPage, PageURL: ownPage + "/"}
	for _, tc := range []struct {
		name                  string
		runtime, outer, inner *IPCPolicy
		want                  map[string]bool
	}{
		{"outer only", nil, removePolicy(t), nil, map[string]bool{guardedCmd: true, ungranted: false, "redirect": false, "own_command": true}},
		{"runtime only", removePolicy(t), nil, nil, map[string]bool{guardedCmd: true, ungranted: false, "redirect": false, "own_command": true}},
		{"no policy", nil, nil, nil, map[string]bool{guardedCmd: false, ungranted: false, "redirect": false, "own_command": true}},
		{"inner is stricter", nil, AllowAll(), removePolicy(t), map[string]bool{guardedCmd: true, ungranted: false, "redirect": false, "own_command": true}},
		{"inner has the window disabled", nil, removePolicy(t), &IPCPolicy{DisableIPCWindows: []string{"main"}},
			map[string]bool{guardedCmd: false, "own_command": false}},
		{"outer is stricter than the runtime", AllowAll(), removePolicy(t), nil, map[string]bool{guardedCmd: true, ungranted: false, "redirect": false, "own_command": true}},
		{"outer is stricter than runtime and inner", AllowAll(), removePolicy(t), AllowAll(), map[string]bool{guardedCmd: true, ungranted: false, "redirect": false, "own_command": true}},
		{"runtime is stricter than outer", removePolicy(t), AllowAll(), nil, map[string]bool{guardedCmd: true, ungranted: false, "redirect": false}},
	} {
		for cmd, want := range tc.want {
			ran, scopes := map[string]int{}, map[string]bool{}
			outer := nestedRouters(tc.outer, tc.inner, ran, scopes)
			for path, g := range handlerPaths(outer) {
				clear(ran)
				g.Policy = tc.runtime
				_ = deliver(g, own, cmd)
				if got := len(ran) > 0; got != want {
					t.Errorf("%s, %s: %s ran = %v, want %v", tc.name, path, cmd, got, want)
				}
				if want && cmd == guardedCmd && !scopes[cmd] {
					t.Errorf("%s, %s: the command scope did not reach the inner router", tc.name, path)
				}
			}
		}
	}
}

func TestNestedRouterStillRefusesOtherSites(t *testing.T) {
	other := PageCall{Window: "main", Origin: "https://example.com", PageURL: "https://example.com/"}
	for _, cmd := range []string{guardedCmd, "redirect", "own_command"} {
		ran := map[string]int{}
		outer := nestedRouters(removePolicy(t), nil, ran, map[string]bool{})
		for path, g := range handlerPaths(outer) {
			_ = deliver(g, other, cmd)
			if len(ran) > 0 {
				t.Errorf("%s: %s ran for a page of another site", path, cmd)
			}
		}
	}
}

// Two policies must both allow, and the limits of both apply.
func TestTwoPoliciesKeepTheLimitsOfBoth(t *testing.T) {
	limits := func(allow, deny string) *IPCPolicy {
		p, err := ParseTauriCapabilitiesFS(fstest.MapFS{"c.json": {Data: []byte(
			`{"identifier":"c","windows":["main"],"permissions":[{"identifier":"fs:allow-remove","allow":[` + allow + `],"deny":[` + deny + `]}]}`)}}, ".")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	handwritten := &IPCPolicy{Rules: []CapabilityRule{{ID: "h", Windows: []string{"*"}, Local: true, AllowedCommands: []string{"*"}}}}
	files := func() *IPCPolicy { return limits(`{"path":"$APPDATA/**"}`, `{"path":"$APPDATA/secret"}`) }
	only := `allow [{"path":"$APPDATA/**"}] deny [{"path":"$APPDATA/secret"}]`
	for _, tc := range []struct {
		name            string
		runtime, router *IPCPolicy
		want            string
	}{
		{"runtime only", files(), nil, only},
		{"router only", nil, files(), only},
		{"router allows all", files(), AllowAll(), only},
		{"runtime allows all", AllowAll(), files(), only},
		{"handwritten router policy", files(), handwritten, only},
		{"handwritten runtime policy", handwritten, files(), only},
		{"the same files twice", files(), files(), `allow [{"path":"$APPDATA/**"}] deny [{"path":"$APPDATA/secret"} {"path":"$APPDATA/secret"}]`},
		{"different files", limits(`{"path":"$HOME/a"},{"path":"$HOME/b"}`, ""), limits(`{ "path": "$HOME/b" },{"path":"$HOME/c"}`, `{"path":"$HOME/x"}`), `allow [{"path":"$HOME/b"}] deny [{"path":"$HOME/x"}]`},
		{"one allows no path", files(), limits("", ""), `allow [] deny [{"path":"$APPDATA/secret"}]`},
		{"no limits at all", AllowAll(), handwritten, "none"},
	} {
		got := "the command did not run"
		r := NewRouter()
		r.SetPolicy(tc.router)
		r.Bind(guardedCmd, func(ctx context.Context, _ json.RawMessage) (any, error) {
			got = "none"
			if scope, ok := CommandScopeFromContext(ctx); ok {
				got = fmt.Sprintf("allow %s deny %s", scope.Allow, scope.Deny)
			}
			return nil, nil
		})
		for path, g := range handlerPaths(r) {
			g.Policy = tc.runtime
			_ = deliver(g, PageCall{Window: "main", Origin: ownPage, PageURL: ownPage + "/"}, guardedCmd)
			if got != tc.want {
				t.Errorf("%s, %s: %s, want %s", tc.name, path, got, tc.want)
			}
		}
	}
}
