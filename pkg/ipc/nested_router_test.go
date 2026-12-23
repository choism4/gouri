package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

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
