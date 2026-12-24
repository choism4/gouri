package ipc

import (
	"context"
	"net/http"
	"reflect"
	"runtime"
	"testing"

	"github.com/choism4/gouri/internal/invokekey"
)

func TestOriginPatternForms(t *testing.T) {
	for _, tc := range []struct {
		pattern, origin, page string
		want                  bool
	}{
		// A user name in a pattern is not part of the origin.
		{"https://name:pw@e.com", "https://e.com", "", true},
		{"https://a@b@e.com", "https://e.com", "", true},
		{"https://a@b@e.com", "https://b", "", false},
		{"https://e.com:44*", "https://e.com:443", "", false},
		// Opaque callers have no host.
		{"*://*", "about:srcdoc", "", false},
		{"data://*", "data:text/html,x", "", false},
		{"localhost", "localhost", "", false},
		{"about:blank", "about:blank", "", true},
		{"about:blank", "about:srcdoc", "", false},
		// A path counts only when the page is the caller, not for a frame in it.
		{"https://e.com/app/*", "https://e.com", "https://e.com/app/x", true},
		{"https://e.com/app/*", "https://e.com", "https://other.example/app/x", false},
		{"https://*.e.com", "https://.e.com", "", false},
		{"file:///app/*", "file://", "file:///app/x", true},
		{"file:///app/*", "file://", "file:///other", false},
		{"file://", "file://server", "file://server/x", false},
		{"file://server", "file://", "file:///x", false},
	} {
		if got := MatchOrigin(tc.pattern, tc.origin, tc.page); got != tc.want {
			t.Errorf("MatchOrigin(%q, %q, %q) = %v, want %v", tc.pattern, tc.origin, tc.page, got, tc.want)
		}
	}
}

func TestHTTPFormOfTheProtocolIsLocalOnWindowsOnly(t *testing.T) {
	if got := defaultLocalOrigins("darwin"); !reflect.DeepEqual(got, []string{"gouri://localhost"}) {
		t.Errorf("darwin: %v", got)
	}
	if got := len(defaultLocalOrigins("windows")); got != 3 {
		t.Errorf("windows: %d origins", got)
	}
	err := RuntimeGuard{}.Authorize(PageCall{Window: "main", Origin: "http://gouri.localhost"}, "own_command")
	if (err == nil) != (runtime.GOOS == "windows") {
		t.Errorf("http://gouri.localhost on %s: %v", runtime.GOOS, err)
	}
}

func TestOtherSitesNeedARuleThatNamesThem(t *testing.T) {
	const site = "https://evil.example"
	anyOrigin := &IPCPolicy{Rules: []CapabilityRule{{Windows: []string{"*"}, AllowedCommands: []string{"*"}}}}
	if anyOrigin.AuthorizeNative("main", site, "", guardedCmd) == nil {
		t.Error("a rule without origins allows another site")
	}
	if err := anyOrigin.AuthorizeNative("main", ownPage, "", guardedCmd); err != nil {
		t.Errorf("own page: %v", err)
	}
	all := AllowAll()
	all.Rules = []CapabilityRule{{Windows: []string{"main"}, AllowedOrigins: []string{site}, AllowedCommands: []string{"own_command"}}}
	if err := all.AuthorizeNative("main", site, "", "own_command"); err != nil {
		t.Errorf("the rule for the site does not count: %v", err)
	}
	if all.AuthorizeNative("main", site, "", guardedCmd) == nil {
		t.Error("AllowAll allows a site more than its rule")
	}
}

// requestFrom returns the headers of a request the injected script sends.
func requestFrom(origin string) map[string]string {
	return map[string]string{"Origin": origin, HeaderIPCInvokeKey: invokekey.Value()}
}

// Messages that reach a router without the usual facts about the page.
func TestRouterMessagesWithIncompleteOrigin(t *testing.T) {
	ran := map[string]int{}
	r := countingRouter(ran)
	send := func(ctx context.Context, cmd string) int {
		ran[cmd] = 0
		r.HandleRaw(ctx, BuildRawRequestEnvelope("1", cmd, nil, "main"))
		return ran[cmd]
	}
	if send(context.Background(), guardedCmd) != 0 {
		t.Error("a message without a policy ran a plugin command")
	}
	ran[guardedCmd] = 0
	ServeDirectIPCHTTP(context.Background(), r.DirectIPCHandler(), http.MethodPost, "gouri://localhost/__ipc__/plugin:fs%7Cremove", requestFrom(ownPage), []byte("{}"))
	if ran[guardedCmd] != 0 {
		t.Error("a request without a policy ran a plugin command")
	}
	scheme := RuntimeGuard{Origins: []string{"http://localhost:1420"}}.SchemeContext(context.Background())
	if send(scheme, "own_command") != 0 {
		t.Error("a page without an address ran an own command")
	}
	if send(WithOrigin(scheme, "http://localhost:1420"), "own_command") != 1 {
		t.Error("the devUrl may not call an own command")
	}
	ran["own_command"] = 0
	ServeDirectIPCHTTP(scheme, r.DirectIPCHandler(), http.MethodPost, "gouri://localhost/__ipc__/own_command", requestFrom("http://localhost:1420"), []byte("{}"))
	if ran["own_command"] != 1 {
		t.Error("the devUrl may not call an own command over a request")
	}
}

// The runtime itself refuses what the router's policy refuses, before anything
// is dispatched.
func TestRuntimeRefusesWithTheRoutersPolicy(t *testing.T) {
	r := countingRouter(map[string]int{})
	r.SetPolicy(removePolicy(t))
	for name, g := range handlerPaths(r) {
		call := PageCall{Window: "main", Origin: ownPage}
		if err := g.Authorize(call, guardedCmd); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if g.Authorize(call, ungranted) == nil {
			t.Errorf("%s: the refusal of the router is lost", name)
		}
	}
}

func TestBootstrapPolicyKeepsACompleteList(t *testing.T) {
	g := RuntimeGuard{Policy: &IPCPolicy{}, Origins: []string{"http://localhost:1420"}}
	if got := g.BootstrapPolicy().LocalOrigins; !MatchOriginList(got, "http://localhost:1420", "") || !MatchOriginList(got, "about:blank", "") || !MatchOriginList(got, ownPage, "") {
		t.Errorf("own origins missing: %v", got)
	}
	g.Policy.LocalOrigins = []string{"https://e.com"}
	if got := g.BootstrapPolicy().LocalOrigins; !reflect.DeepEqual(got, g.Policy.LocalOrigins) {
		t.Errorf("LocalOrigins is not the complete list any more: %v", got)
	}
}
