package desktopadapter

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/ipc"
)

// callOver sends cmd through the transport of a webview, with the checks of the port and those of Gouri.
func callOver(t *testing.T, o IPCOptions, page, cmd string) string {
	t.Helper()
	authority, err := BuildRuntimeAuthority(o.Policy, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	c := &tauri.Context{Authority: authority}
	if _, err := ConnectIPC(o)(nil, c, Application{}); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	view := stubProtocolView{window: "main", label: "main", local: address.Scheme() == "gouri"}
	p := port.Protocol{Authority: authority, Policy: c.DocumentPolicy, InvokeKey: "key", Lookup: func(string) port.ProtocolView { return view }}
	_, refused := p.Authorize(view, port.InvokeRequest{Command: cmd, URL: address, InvokeKey: "key",
		Sender: port.CommittedSender{Label: "main", URL: page, MainFrame: true}})
	return refused
}

// What the policy of an application says about a command is what happens to it.
func TestAuthorityAgreesWithThePolicy(t *testing.T) {
	const own, foreign = "gouri://localhost/index.html", "https://elsewhere.example/"
	rules := func(allow, deny []string) *ipc.IPCPolicy {
		return &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "main", Windows: []string{"main"}, Local: true, AllowedCommands: allow, DeniedCommands: deny}}}
	}
	remote := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{ID: "far", Windows: []string{"main"}, AllowedOrigins: []string{"https://elsewhere.example"}, AllowedCommands: []string{"plugin:process|*"}}}}
	// The first rule admits the page, the second applies to every page that is admitted.
	twoRules := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{remote.Rules[0], {ID: "any", Windows: []string{"main"}, AllowedCommands: []string{"greet"}}}}
	for _, c := range []struct {
		name, page, cmd string
		policy          *ipc.IPCPolicy
		allowed         bool
	}{
		{"relaunch() of Gouri is restart of Tauri", own, "plugin:process|relaunch", rules([]string{"plugin:process|restart"}, nil), true},
		{"by its own name", own, "plugin:process|relaunch", rules([]string{"plugin:process|relaunch"}, nil), true},
		{"ask() is message", own, "plugin:dialog|ask", rules([]string{"plugin:dialog|message"}, nil), true},
		{"not by another command", own, "plugin:process|relaunch", rules([]string{"plugin:process|exit"}, nil), false},
		{"denied with its upstream name", own, "plugin:process|relaunch", rules([]string{"plugin:process|*"}, []string{"plugin:process|restart"}), false},
		{"every command of a plugin", own, "plugin:fs|read_file", rules([]string{"plugin:fs|*"}, nil), true},
		{"but not of another", own, "plugin:shell|execute", rules([]string{"plugin:fs|*"}, nil), false},
		{"a glob and an exception", own, "plugin:fs|remove", rules([]string{"plugin:fs|*"}, []string{"plugin:fs|remove"}), false},
		{"every command", own, "plugin:shell|execute", rules([]string{"*"}, nil), true},
		{"the other spelling", own, "plugin:fs|readFile", rules([]string{"plugin:fs|read_file"}, nil), true},
		{"a page elsewhere", foreign, "plugin:process|relaunch", remote, true},
		{"a page elsewhere without a rule", foreign, "plugin:process|relaunch", rules([]string{"*"}, nil), false},
		{"its own address is named", own, "greet", &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{ID: "main", Windows: []string{"main"}, AllowedOrigins: []string{"gouri://localhost"}, AllowedCommands: []string{"greet"}}}}, true},
		{"another address is named", own, "greet", &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{ID: "main", Windows: []string{"main"}, AllowedOrigins: []string{"https://elsewhere.example"}, AllowedCommands: []string{"greet"}}}}, false},
		{"every address is named", own, "greet", &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{ID: "main", Windows: []string{"main"}, AllowedOrigins: []string{"*"}, AllowedCommands: []string{"greet"}}}}, true},
		{"no address is named, here", own, "greet", twoRules, true},
		{"no address is named, on an admitted page", foreign, "greet", twoRules, true},
		{"no address is named, on another page", "https://third.example/", "greet", twoRules, false},
		{"AllowAll", own, "plugin:shell|execute", ipc.AllowAll(), true},
		{"AllowAll is not for other pages", foreign, "plugin:shell|execute", ipc.AllowAll(), false},
		{"no policy: a command of the application", own, "greet", nil, true},
		{"no policy: a plugin", own, "plugin:fs|read_file", nil, false},
		{"no policy: a page elsewhere", foreign, "greet", nil, false},
		{"DefaultDeny", own, "greet", &ipc.IPCPolicy{DefaultDeny: true}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if refused := callOver(t, IPCOptions{Policy: c.policy}, c.page, c.cmd); (refused == "") != c.allowed {
				t.Errorf("%s from %s: %q, want allowed %v", c.cmd, c.page, refused, c.allowed)
			}
		})
	}
}

// An application can have its policy on the router only. Then that one decides, as before.
func TestPolicyOfTheRouterDecidesAlone(t *testing.T) {
	r := ipc.NewRouter()
	r.SetPolicy(&ipc.IPCPolicy{DefaultDeny: true, AllowLocalAppCommands: true, Rules: []ipc.CapabilityRule{
		{ID: "main", Windows: []string{"main"}, Local: true, AllowedCommands: []string{"plugin:fs|read_file"}},
		{ID: "far", Windows: []string{"main"}, AllowedOrigins: []string{"https://elsewhere.example"}, AllowedCommands: []string{"greet"}},
	}})
	for _, name := range []string{"greet", "plugin:fs|read_file", "plugin:fs|remove"} {
		r.Bind(name, func(context.Context, json.RawMessage) (any, error) { return nil, nil })
	}
	raw := func(ctx context.Context, raw []byte) (string, error) {
		return ipc.FormatResolveJS(r.HandleRaw(ctx, raw))
	}
	for _, o := range []IPCOptions{{Direct: r.Handle}, {Router: raw}} {
		for _, c := range []struct {
			page, cmd string
			allowed   bool
		}{
			{"gouri://localhost/", "greet", true},
			{"gouri://localhost/", "plugin:fs|read_file", true},
			{"gouri://localhost/", "plugin:fs|remove", false},
			{"https://elsewhere.example/", "greet", true},
			{"https://elsewhere.example/", "plugin:fs|read_file", false},
			{"https://third.example/", "greet", false},
		} {
			if refused := callOver(t, o, c.page, c.cmd); (refused == "") != c.allowed {
				t.Errorf("%s from %s: %q, want allowed %v", c.cmd, c.page, refused, c.allowed)
			}
		}
	}
}

func TestLocalServerReachesRuntimeAuthority(t *testing.T) {
	const origin = "http://127.0.0.1:8080"
	const cmd = "plugin:fs|read_file"
	o := IPCOptions{Policy: allowPolicy(cmd), LocalOrigins: []string{origin}}
	if got := callOver(t, o, origin+"/ui", cmd); got != "" {
		t.Fatalf("configured local server refused: %s", got)
	}
	if got := callOver(t, o, "http://127.0.0.1:8081/ui", cmd); got == "" {
		t.Fatal("unlisted server accepted")
	}
	o.Policy.LocalOrigins = []string{"gouri://localhost"}
	if got := callOver(t, o, origin+"/ui", cmd); got == "" {
		t.Fatal("explicit local origins ignored")
	}
}
