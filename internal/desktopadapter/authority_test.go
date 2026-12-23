package desktopadapter

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/ipc"
)

type policyView struct {
	port.ProtocolView
	window, label  string
	closed, remote bool
	calls          int
	last           port.InvokeRequest
	respond        func(port.ProtocolReply)
}

func (v *policyView) Label() string                            { return v.label }
func (v *policyView) WindowLabel() string                      { return v.window }
func (v *policyView) IsRegistered() bool                       { return !v.closed }
func (v *policyView) IsLocalURL(*url.URL) bool                 { return !v.remote }
func (v *policyView) Eval(string) error                        { return nil }
func (v *policyView) FormatRaw(uint32, string) (string, error) { return "", nil }
func (v *policyView) Dispatch(a port.AuthorizedInvoke, reply func(port.ProtocolReply)) {
	if r, _, ok := a.For(v); ok {
		v.calls++
		v.last = r
		v.respond = reply
	}
}
func allowPolicy(commands ...string) *ipc.IPCPolicy {
	return &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Windows: []string{"*"}, Local: true, AllowedCommands: commands}}}
}
func policyFixture(t *testing.T, o IPCOptions, cmds ...string) (port.Protocol, *policyView, port.InvokeRequest) {
	t.Helper()
	a, err := port.NewRuntimeAuthority(nil, &acl.Resolved{HasAppACL: true}, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range cmds {
		a.AllowCommand(cmd, acl.LocalContext())
	}
	c := &tauri.Context{Authority: a}
	if _, err := ConnectIPC(o)(nil, c, Application{}); err != nil {
		t.Fatal(err)
	}
	v := &policyView{label: "view", window: "main"}
	p := port.Protocol{Policy: c.DocumentPolicy, Authority: a, InvokeKey: rand.Text(), Lookup: func(string) port.ProtocolView { return v }}
	u, _ := url.Parse("gouri://localhost/")
	r := port.InvokeRequest{Sender: rt.CommittedSender{URL: "gouri://localhost/page", Label: v.label, MainFrame: true, IsCurrent: func() bool { return true }}, URL: u, Command: "read", InvokeKey: p.InvokeKey}
	return p, v, r
}

func TestAdapterSender(t *testing.T) {
	for _, name := range []string{"current", "absent key", "wrong key", "empty keys", "closed", "label", "child", "unknown", "stale", "missing authority", "no origin", "foreign", "port", "opaque", "no commit", "address", "no ACL", "public only", "port only", "disabled window", "disabled view", "no bridge", "default deny", "override", "remote", "remote public only", "remote port only"} {
		t.Run(name, func(t *testing.T) {
			p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read", "write")}, "read", "delete")
			d := p.Policy.(*documentPolicy)
			want := false
			switch name {
			case "current":
				want = true
			case "absent key":
				r.InvokeKey = ""
			case "wrong key":
				r.InvokeKey = rand.Text()
			case "empty keys":
				r.InvokeKey = ""
				p.InvokeKey = ""
			case "closed":
				v.closed = true
			case "label":
				r.Sender.Label = "other"
			case "child":
				r.Sender.MainFrame = false
			case "unknown":
				r.Sender.MainFrame = false
				r.Sender.FrameUnknown = true
				r.Sender.TopFrameOnly = true
			case "stale":
				r.Sender.IsCurrent = func() bool { return false }
			case "missing authority":
				p.Authority = nil
			case "no origin":
				r.URL = nil
			case "foreign":
				r.URL, _ = url.Parse("https://example.org")
			case "port":
				r.URL, _ = url.Parse("gouri://localhost:81")
			case "opaque":
				r.Sender.URL = "about:blank"
				r.URL, _ = url.Parse(r.Sender.URL)
			case "no commit":
				r.Sender.URL = ""
			case "address":
				r.Sender.URL = "gouri://elsewhere"
			case "no ACL":
				r.Command = "unlisted"
			case "public only":
				r.Command = "write"
			case "port only":
				r.Command = "delete"
			case "disabled window":
				d.disabled = map[string]bool{"main": true}
			case "disabled view":
				d.Policy.DisableIPCWindows = []string{"vi*"}
			case "no bridge":
				d.Policy.Rules[0].DisableGlobalBridge = true
			case "default deny":
				d.Policy = &ipc.IPCPolicy{DefaultDeny: true}
			case "override":
				d.Policy = &ipc.IPCPolicy{LocalOrigins: []string{"https://example.org"}}
			case "remote", "remote public only", "remote port only":
				v.remote = true
				r.Sender.URL = "https://example.org/page"
				r.URL, _ = url.Parse("https://example.org/")
				if name != "remote public only" {
					pat, err := acl.ParseRemoteURLPattern("https://example.org/*", nil)
					if err != nil {
						t.Fatal(err)
					}
					p.Authority.AllowCommand("read", acl.RemoteContext(pat))
				}
				if name != "remote port only" {
					d.Policy.Rules[0].AllowedOrigins = []string{"https://example.org"}
				}
				want = name == "remote"
			}
			a, msg := p.Authorize(v, r)
			req, _, ok := a.For(v)
			if ok != want {
				t.Fatalf("granted %v, want %v (%s)", ok, want, msg)
			}
			if want && (req.Context == nil || ipc.NativeWindowLabelFromContext(req.Context) != "main" || ipc.PageURLFromContext(req.Context) != r.Sender.URL || ipc.OriginFromContext(req.Context) != ipc.OriginFromURL(r.Sender.URL)) {
				t.Fatal("wrong document context")
			}
			if name == "default deny" && msg != ipc.ErrCodePermissionDenied+`: ipc permission denied: command "read" denied by default-deny policy for window "main"` {
				t.Fatal(msg)
			}
		})
	}
}

func TestAdapterTransport(t *testing.T) {
	for _, route := range []string{"scheme", "message", "gtk scheme"} {
		for _, name := range []string{"ready", "missing key", "bad key", "child", "no origin", "foreign", "stale", "disabled", "no generation", "all frames", "conflict", "other engine", "origin only"} {
			gtk := route == "gtk scheme"
			if !gtk && (name == "no generation" || name == "all frames" || name == "conflict" || name == "other engine" || name == "origin only") {
				continue
			}
			t.Run(route+"/"+name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read"), DocumentContext: func(string, string) context.Context { return ctx }}, "read")
				s := r.Sender
				if gtk {
					p.WebKitGTK = true
					s.FrameUnknown = true
					s.MainFrame = false
					s.TopFrameOnly = true
				}
				origin, key := "gouri://localhost", p.InvokeKey
				want := false
				switch name {
				case "ready":
					want = true
				case "missing key":
					key = ""
				case "bad key":
					key = rand.Text()
				case "child":
					s.MainFrame = false
					s.FrameUnknown = false
				case "no origin":
					origin = ""
				case "foreign":
					origin = "https://example.org"
				case "stale":
					s.IsCurrent = func() bool { return false }
				case "disabled":
					p.Policy.(*documentPolicy).Disabled = func(label string) bool { return label == "view" }
				case "no generation":
					s.IsCurrent = nil
				case "all frames":
					s.TopFrameOnly = false
				case "conflict":
					s.MainFrame = true
				case "other engine":
					p.WebKitGTK = false
				case "origin only":
					s.URL = ""
					want = true
				}
				responses := 0
				if route == "message" {
					req, err := http.BuildRequest(http.NewRequestBuilder().URI(origin+"/").Extension(s), fmt.Sprintf(`["read",1,2,{},null,%q]`, key))
					if err != nil {
						t.Fatal(err)
					}
					p.MessageHandler()(v.label, req)
				} else {
					b := http.NewRequestBuilder().Method("POST").URI("ipc://localhost/read").Extension(s).Header("Tauri-Callback", "1").Header("Tauri-Error", "2")
					if origin != "" {
						b.Header("Origin", origin)
					}
					if key != "" {
						b.Header("Tauri-Invoke-Key", key)
					}
					req, err := http.BuildRequest(b, []byte(nil))
					if err != nil {
						t.Fatal(err)
					}
					p.Get()(v.label, req, func(http.Response[[]byte]) { responses++ })
				}
				if (v.calls == 1) != want {
					t.Fatalf("dispatch count %d, want grant %v", v.calls, want)
				}
				if want {
					doc := s.URL
					if gtk {
						doc = origin
					}
					if v.last.Context == nil || ipc.PageURLFromContext(v.last.Context) != doc {
						t.Fatal("wrong policy address")
					}
					cancel()
					v.respond(port.ProtocolReply{Body: port.ProtocolBody{Data: []byte("null")}})
					if responses != 0 {
						t.Fatal("late reply")
					}
				}
			})
		}
	}
}

func TestAdapterAlias(t *testing.T) {
	const raw = "plugin:clipboard|readText"
	const canonical = "plugin:clipboard-manager|read_text"
	for _, name := range []string{"both", "wire", "canonical", "denied"} {
		policy := allowPolicy(canonical)
		policy.ScopedACL = true
		rule := &policy.Rules[0]
		rule.Scopes = []ipc.ScopedCommands{{Commands: []string{canonical}, Scope: ipc.CommandScope{Allow: []json.RawMessage{json.RawMessage("1")}}}}
		rule.GlobalScopes = map[string]*ipc.CommandScope{"clipboard-manager": {Deny: []json.RawMessage{json.RawMessage("2")}}}
		if name == "denied" {
			rule.DeniedCommands = []string{canonical}
		}
		p, v, r := policyFixture(t, IPCOptions{Policy: policy})
		if name != "wire" {
			p.Authority.AllowCommand(canonical, acl.LocalContext())
		}
		if name != "canonical" {
			p.Authority.AllowCommand(raw, acl.LocalContext())
		}
		r.Command = raw
		rule.Scopes[0].Scope.Allow[0][0] = '3'
		rule.GlobalScopes["clipboard-manager"].Deny[0][0] = '4'
		for range 2 {
			a, msg := p.Authorize(v, r)
			req, _, ok := a.For(v)
			if ok != (name == "both") {
				t.Fatalf("%s: grant %v (%s)", name, ok, msg)
			}
			if ok {
				scope, exists := ipc.CommandScopeFromContext(req.Context)
				if !exists || scope == nil || len(scope.Allow) != 1 || len(scope.Deny) != 1 || string(scope.Allow[0]) != "1" || string(scope.Deny[0]) != "2" {
					t.Fatal("wrong scope")
				}
				scope.Allow[0][0] = '8'
			}
		}
	}
}

// Replay the local command decisions recorded by the unmodified Tauri
// authority. The additional host policy grants exactly the recorded commands.
func TestAdapterRecordedAuthority(t *testing.T) {
	var f struct {
		Manifest         map[string]acl.Manifest
		Commands, Labels []string
		Groups           []struct {
			Caps map[string]acl.Capability
			Rows [][5]json.RawMessage
		}
	}
	data, err := os.ReadFile("../port/tauri/ipc/testdata/oracle/answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy(f.Commands...)})
	var yes, no int
	for _, g := range f.Groups {
		rules, err := acl.Resolve(f.Manifest, g.Caps, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		p.Authority, err = port.NewRuntimeAuthority(f.Manifest, rules, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range g.Rows {
			var ix [4]int
			for i := range ix {
				if err = json.Unmarshal(row[i], &ix[i]); err != nil {
					t.Fatal(err)
				}
			}
			if ix[3] != 0 {
				continue
			}
			r.Command = f.Commands[ix[0]]
			v.window = f.Labels[ix[1]]
			v.label = f.Labels[ix[2]]
			r.Sender.Label = v.label
			a, _ := p.Authorize(v, r)
			_, _, ok := a.For(v)
			if ok != (string(row[4]) != "null") {
				t.Fatalf("unexpected grant %v for %v", ok, ix)
			}
			if ok {
				yes++
				bad := r
				bad.InvokeKey = ""
				a, _ = p.Authorize(v, bad)
				if _, _, ok = a.For(v); ok {
					t.Fatal("missing key")
				}
			} else {
				no++
			}
		}
	}
	if yes == 0 || no == 0 {
		t.Fatal("incomplete fixture")
	}
	t.Logf("%d grants and %d denials", yes, no)
}

func TestAdapterBootstrap(t *testing.T) {
	p, v, _ := policyFixture(t, IPCOptions{Policy: allowPolicy("read"), InitScripts: []string{"first", ipc.BridgeScript(), ipc.TauriInternalsScript(), ipc.GlobalTauriScript(), " "}})
	d := p.Policy.(*documentPolicy)
	d.global = true
	d.Policy.Rules[0].Local = false
	d.Policy.Rules[0].AllowedOrigins = []string{"https://example.org"}
	generated := []rt.InitializationScript{{Script: "marker"}, {Script: "transport", InvokeKeyScript: true}, {Script: "plugin"}}
	user := []rt.InitializationScript{{Script: "second"}, {Script: "bogus", InvokeKeyScript: true}}
	out := d.Scripts(v.window, v.label, generated, user)
	if len(out) != 9 || !out[2].InvokeKeyScript || out[5].Script != "first" || out[8].Script != "second" || out[8].ForMainFrameOnly {
		t.Fatal("bootstrap order")
	}
	for i, s := range out {
		if i == 5 || i == 8 {
			continue
		}
		if !s.ForMainFrameOnly || !strings.Contains(s.Script, "example.org") || s.InvokeKeyScript != (i == 2) {
			t.Fatalf("bootstrap scope at %d", i)
		}
	}
	for _, label := range []string{"main", "view"} {
		d.disabled = map[string]bool{label: true}
		out = d.Scripts(v.window, v.label, generated, user)
		if len(out) != 2 || out[0].Script != "first" || out[1].Script != "second" {
			t.Fatal("disabled view")
		}
	}
}
