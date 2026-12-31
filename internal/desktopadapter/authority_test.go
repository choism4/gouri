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
func (v *policyView) Dispatch(a port.AuthorizedInvoke, reply func(port.ProtocolReply)) bool {
	r, _, ok := a.For(v)
	if ok {
		v.calls++
		v.last = r
		v.respond = reply
	}
	return ok
}
func allowPolicy(commands ...string) *ipc.IPCPolicy {
	return &ipc.IPCPolicy{Rules: []ipc.CapabilityRule{{Windows: []string{"*"}, Local: true, AllowedCommands: commands}}}
}
func policyFixture(t testing.TB, o IPCOptions, cmds ...string) (port.Protocol, *policyView, port.InvokeRequest) {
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
			d := p.Policy.(*policySlot).current.Load()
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
		for _, name := range []string{"ready", "missing key", "bad key", "child", "no origin", "foreign", "other local", "stale", "disabled", "no generation", "all frames", "conflict", "other engine", "origin only"} {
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
				case "other local":
					origin = "http://localhost:5173"
				case "foreign":
					origin = "https://example.org"
				case "stale":
					s.IsCurrent = func() bool { return false }
				case "disabled":
					p.Policy.(*policySlot).current.Load().Disabled = func(label string) bool { return label == "view" }
				case "no generation":
					s.IsCurrent = nil
				case "all frames":
					s.TopFrameOnly = false
				case "conflict":
					s.MainFrame = true
				case "origin only":
					s.URL = ""
				}
				responses, status := 0, uint16(0)
				if route == "message" {
					req, err := http.BuildRequest(http.NewRequestBuilder().URI(origin+"/").Extension(s), fmt.Sprintf(`["read",1,2,{},null,%q]`, key))
					if err != nil {
						t.Fatal(err)
					}
					p.MessageHandler()(v.label, req)
				} else {
					docs, value := openDocument(s, gtk && name != "other engine")
					p.Documents = func(port.ProtocolView) *port.Documents { return docs }
					b := http.NewRequestBuilder().Method("POST").URI("ipc://localhost/read").Extension(s).Header(port.DocumentHeader, value).Header("Tauri-Callback", "1").Header("Tauri-Error", "2")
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
					p.Get()(v.label, req, func(r http.Response[[]byte]) { responses++; status = r.Status.Uint16() })
					if !want {
						docs.Close() // it can wait for its document
						if (responses == 1) == (name == "bad key") {
							t.Fatalf("%d answers", responses)
						}
					}
				}
				if (v.calls == 1) != want {
					t.Fatalf("dispatch count %d, want grant %v", v.calls, want)
				}
				if want {
					doc := s.URL
					if v.last.Context == nil || ipc.PageURLFromContext(v.last.Context) != doc {
						t.Fatal("wrong policy address")
					}
					cancel()
					v.respond(port.ProtocolReply{Body: port.ProtocolBody{Data: []byte("null")}})
					// The system gets an answer for its request, but not this one.
					if responses != map[bool]int{false: 1}[route == "message"] || responses == 1 && status != 403 {
						t.Fatal("late reply", responses, status)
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

// Replay the command decisions recorded by the unmodified Tauri
// authority. The additional host policy grants exactly the recorded commands.
func TestAdapterRecordedAuthority(t *testing.T) {
	var f struct {
		Manifest                    map[string]acl.Manifest
		Commands, Labels, Addresses []string
		Groups                      []struct {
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
			doc := f.Addresses[ix[3]]
			v.remote = doc != "local"
			if !v.remote {
				doc = appBaseURL
			}
			r.URL, _ = url.Parse(doc)
			r.Sender.URL = doc
			if r.URL != nil {
				p.Policy.(*policySlot).current.Load().Policy.Rules[0].AllowedOrigins = []string{ipc.OriginFromURL(r.URL.String())}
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
	if yes == 0 || no == 0 || yes+no != 16000 {
		t.Fatal("incomplete fixture")
	}
	t.Logf("%d grants and %d denials", yes, no)
}

func TestTauriGlobalBindings(t *testing.T) {
	plugin := func(id string) string { return `if("__TAURI__"in window){var __TAURI_PLUGIN_` + id + `__={}}` }
	cli, clipboard := plugin("CLI"), plugin("CLIPBOARD_MANAGER")
	app := Application{GOOS: "linux", UseTauriOrigin: true, TauriCrateVersion: "2.13.1"}
	get := func(enabled bool, plugins ...string) []rt.InitializationScript {
		t.Helper()
		app.Config.App.WithGlobalTauri = enabled
		c := &tauri.Context{Authority: &port.RuntimeAuthority{}}
		if _, err := ConnectIPC(IPCOptions{Policy: allowPolicy("read"), GlobalAPIs: plugins})(nil, c, app); err != nil {
			t.Fatal(err)
		}
		return c.DocumentPolicy.Scripts("main", "main", nil, nil)
	}
	with := get(true, cli, clipboard)
	if len(with) != 6 || !with[0].GlobalDeclarations || !strings.Contains(with[2].Script, tauri.GlobalTauriScriptForVersion("2.13.1")) || !strings.Contains(with[3].Script, clipboard) || !strings.Contains(with[4].Script, cli) {
		t.Fatal("expected the source bundle and two plugin scripts in Cargo order")
	}
	for i, name := range []string{"__TAURI_IIFE__", "__TAURI_PLUGIN_CLIPBOARD_MANAGER__", "__TAURI_PLUGIN_CLI__"} {
		for _, s := range []rt.InitializationScript{with[0], with[i+2]} {
			guard := strings.Index(s.Script, "if (!__ok)")
			if !s.ForMainFrameOnly || guard < 0 || strings.Index(s.Script, name) < guard || strings.Contains(s.Script, ipc.GlobalTauriScript()) {
				t.Errorf("binding outside the checked main frame for %s", name)
			}
		}
		if !strings.Contains(with[0].Script, "Object.defineProperty(window, '"+name+"'") || !strings.Contains(with[i+2].Script, "window."+name+" = "+name+";") {
			t.Errorf("missing declaration or assignment for %s", name)
		}
	}
	if scripts := get(true); len(scripts) != 4 || strings.Contains(scripts[2].Script, ipc.GlobalTauriScript()) {
		t.Fatal("unexpected guest API in a project without plugins")
	}
	if scripts := get(false, cli); len(scripts) != 2 || strings.Contains(scripts[0].Script, "__TAURI_IIFE__") {
		t.Fatal("global APIs installed while disabled")
	}
	app.GOOS = "windows"
	win := get(true, cli)
	for i, name := range []string{"__TAURI_IIFE__", "__TAURI_PLUGIN_CLI__"} {
		s := win[i+1].Script
		guard := strings.Index(s, "if (!__ok)")
		binding := strings.Index(s, "Object.defineProperty(window, '"+name+"'")
		if strings.Contains(win[0].Script, name) || guard < 0 || binding < guard || binding > strings.Index(s, "var "+name+"=") {
			t.Errorf("expected %s in the corresponding WebView2 script", name)
		}
	}
	app.TauriCrateVersion = ""
	if scripts := get(true); len(scripts) != 4 || !strings.Contains(scripts[2].Script, ipc.GlobalTauriScript()) {
		t.Fatal("opting into the Tauri origin must preserve a native Go app's plugins")
	}
	app.features.source = true
	if scripts := get(true); len(scripts) != 3 {
		t.Fatal("a Cargo project without a locked version still has a known plugin list")
	}
}

func TestPluginGlobalAPIVersion(t *testing.T) {
	const source = `if("__TAURI__"in window){var __TAURI_PLUGIN_CLIPBOARD_MANAGER__={writeSecret:1}}`
	app := Application{GOOS: "linux", TauriPluginVersions: map[string]string{"clipboard-manager": "2.3.2", "fs": "2.4.5"}}
	old := tauriGlobalScripts(app, []string{source})
	if len(old.scripts) != 2 || strings.Contains(old.scripts[1], "writeSecret") || !strings.Contains(old.scripts[1], "writeText") || strings.Contains(old.declarations, "__TAURI_PLUGIN_FS__") {
		t.Fatal("wrong plugin API or unrelated guest installed")
	}
	app.TauriPluginVersions = nil
	now := tauriGlobalScripts(app, []string{source})
	if !strings.Contains(now.scripts[1], source) {
		t.Fatal("unlocked app lost its built-in plugin API")
	}
}

func TestAdapterGlobalAPIVersion(t *testing.T) {
	p, v, _ := policyFixture(t, IPCOptions{Policy: allowPolicy("read")})
	d := p.Policy.(*policySlot).current.Load()
	d.global = true
	for _, version := range []string{"2.12.7", "2.13.1"} {
		d.crateVersion = version
		scripts := d.Scripts(v.window, v.label, nil, nil)
		if len(scripts) < 2 || !strings.Contains(scripts[1].Script, tauri.GlobalTauriScriptForVersion(version)) || strings.Contains(scripts[1].Script, "resolveExternalBin") != (version == "2.13.1") {
			t.Errorf("wrong global API for %s", version)
		}
	}
}

func TestAdapterBootstrap(t *testing.T) {
	p, v, _ := policyFixture(t, IPCOptions{Policy: allowPolicy("read"), InitScripts: []string{"first", ipc.BridgeScript(), ipc.TauriInternalsScript(), ipc.GlobalTauriScript(), " ", ipc.BridgeScript() + "\nown()"}})
	d := p.Policy.(*policySlot).current.Load()
	d.global = true
	d.Policy.Rules[0].Local = false
	d.Policy.Rules[0].AllowedOrigins = []string{"https://example.org"}
	generated := []rt.InitializationScript{{Script: "marker"}, {Script: "transport", InvokeKeyScript: true}, {Script: "plugin"}}
	user := []rt.InitializationScript{{Script: "second"}, {Script: "bogus", InvokeKeyScript: true}}
	out := d.Scripts(v.window, v.label, generated, user)
	if len(out) != 10 || !strings.Contains(out[4].Script, tauri.GlobalTauriScript()) || !strings.Contains(out[5].Script, ipc.GlobalTauriScript()) || !strings.Contains(out[6].Script, "window.__TAURI_INTERNALS__.invoke") || !out[2].InvokeKeyScript || !out[7].ForMainFrameOnly || out[7].Script != "first" || strings.TrimSpace(out[8].Script) != "own()" || out[9].Script != "second" || out[9].ForMainFrameOnly {
		t.Fatal("bootstrap order")
	}
	d.GlobalAPIs = []string{"plugin one", "plugin two"}
	with := d.Scripts(v.window, v.label, generated, user)
	if len(with) != 12 || !strings.Contains(with[4].Script, tauri.GlobalTauriScript()) || !strings.Contains(with[5].Script, "plugin one") || !strings.Contains(with[6].Script, "plugin two") || !strings.Contains(with[7].Script, ipc.GlobalTauriScript()) {
		t.Fatal("the scripts of the plugins come between those of Tauri and of pkg/ipc")
	}
	for i, s := range out {
		if i >= 7 {
			continue
		}
		if !s.ForMainFrameOnly || !strings.Contains(s.Script, "example.org") || s.InvokeKeyScript != (i == 2) {
			t.Fatalf("bootstrap scope at %d", i)
		}
	}
	for _, label := range []string{"main", "view"} {
		d.disabled = map[string]bool{label: true}
		out = d.Scripts(v.window, v.label, generated, user)
		if len(out) != 3 || out[0].Script != "first" || out[2].Script != "second" {
			t.Fatal("disabled view")
		}
	}
}

func TestAdapterPolicyLifetime(t *testing.T) {
	opts := IPCOptions{Policy: allowPolicy("read"), InitScripts: []string{"user"}}
	connect := ConnectIPC(opts)
	opts.Policy.Rules[0].AllowedCommands[0] = "changed"
	opts.InitScripts[0] = "changed"
	c := &tauri.Context{}
	if _, err := connect(nil, c, Application{}); err == nil {
		t.Fatal("missing authority")
	}
	if SetIPCPolicy(c, nil) == nil {
		t.Fatal("missing slot")
	}
	c.Authority = &port.RuntimeAuthority{}
	cfg := Application{DisableIPC: map[string]bool{"private": true}}
	if _, err := connect(nil, c, cfg); err != nil {
		t.Fatal(err)
	}
	delete(cfg.DisableIPC, "private")
	if _, err := connect(nil, c, cfg); err == nil {
		t.Fatal("replaced gate")
	}
	current := c.DocumentPolicy
	if _, _, err := current.Authorize("main", "view", appBaseURL, "read"); err != nil {
		t.Fatal(err)
	}
	if scripts := current.Scripts("main", "private", nil, nil); len(scripts) != 1 || scripts[0].Script != "user" {
		t.Fatal("not a snapshot")
	}
	for _, r := range [][4]string{{"", "v", appBaseURL, "read"}, {"main", "", appBaseURL, "read"}, {"main", "v", "", "read"}, {"main", "v", appBaseURL, ""}, {"main", "private", appBaseURL, "read"}} {
		if _, _, err := current.Authorize(r[0], r[1], r[2], r[3]); err == nil || !strings.Contains(err.Error(), map[bool]string{true: "missing native", false: "disabled"}[r[1] != "private"]) {
			t.Fatal("missing identity or disabled view")
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			_, _, _ = current.Authorize("main", "view", appBaseURL, "read")
		}
	}()
	for range 50 {
		if err := SetIPCPolicy(c, &ipc.IPCPolicy{DefaultDeny: true}); err != nil {
			t.Fatal(err)
		}
	}
	<-done
	if _, _, err := current.Authorize("main", "view", appBaseURL, "read"); err == nil {
		t.Fatal("replacement ignored")
	}
	if scripts := current.Scripts("main", "view", nil, nil); len(scripts) != 1 {
		t.Fatal("bridge on denied window")
	}
}
func TestAdapterLease(t *testing.T) {
	for _, mode := range []string{"nil", "cancelled", "cancel later", "moved", "replaced", "closed", "navigated"} {
		ctx, cancel := context.WithCancel(context.Background())
		if mode == "cancelled" {
			cancel()
		}
		p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read"), DocumentContext: func(w, label string) context.Context {
			if mode == "nil" || w != "main" || label != "view" {
				return nil
			}
			return ctx
		}}, "read")
		live := true
		r.Sender.IsCurrent = func() bool { return live }
		a, msg := p.Authorize(v, r)
		if (mode == "nil" || mode == "cancelled") && !strings.Contains(msg, "inactive document") {
			t.Error(mode, msg)
		}
		switch mode {
		case "cancel later":
			cancel()
		case "moved":
			v.window = "other"
		case "replaced":
			other := *v
			v = &other
		case "closed":
			v.closed = true
		case "navigated":
			live = false
		}
		if _, _, ok := a.For(v); ok {
			t.Error(mode)
		}
		cancel()
	}
}

type invalidPolicy struct {
	port.DocumentPolicy
	ctx context.Context
}

func (invalidPolicy) Refused(_, _, _, _, _ string) {}
func (invalidPolicy) OwnDocument(string) bool      { return false }

func (p invalidPolicy) Authorize(string, string, string, string) (context.Context, string, error) {
	return p.ctx, "read", nil
}

func TestAdapterContextGuard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read")}, "read")
	for _, bad := range []context.Context{nil, ctx} {
		p.Policy = invalidPolicy{ctx: bad}
		a, _ := p.Authorize(v, r)
		if _, _, ok := a.For(v); ok {
			t.Fatal("invalid host context")
		}
	}
}

func TestAdapterPublicRules(t *testing.T) {
	for _, test := range []struct {
		name   string
		policy *ipc.IPCPolicy
		cmd    string
		grant  bool
	}{
		{"override", &ipc.IPCPolicy{LocalOrigins: []string{"https://example.org"}}, "read", false},
		{"local application", &ipc.IPCPolicy{AllowLocalAppCommands: true, Rules: []ipc.CapabilityRule{{Windows: []string{"other"}}}}, "read", true},
		{"local plugin", &ipc.IPCPolicy{AllowLocalAppCommands: true, Rules: []ipc.CapabilityRule{{Windows: []string{"other"}}}}, "plugin:demo|read", false},
		{"explicit deny", &ipc.IPCPolicy{AllowLocalAppCommands: true, Rules: []ipc.CapabilityRule{{Windows: []string{"main"}, Local: true, DeniedCommands: []string{"read"}}}}, "read", false},
		{"no scoped ACL", allowPolicy("read"), "read", true},
		{"inactive", &ipc.IPCPolicy{ScopedACL: true}, "read", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, v, r := policyFixture(t, IPCOptions{Policy: test.policy}, test.cmd)
			r.Command = test.cmd
			a, _ := p.Authorize(v, r)
			req, _, ok := a.For(v)
			if ok != test.grant {
				t.Fatalf("grant %t", ok)
			}
			if ok {
				if _, active := ipc.CommandScopeFromContext(req.Context); active {
					t.Fatal("unexpected scope")
				}
			}
		})
	}
}

// Document and transport origin differ in one part only. Everything else would allow the call.
func TestSenderOriginParts(t *testing.T) {
	const doc = "https://example.org:8443/page"
	for origin, want := range map[string]bool{
		"https://example.org:8443": true,
		"http://example.org:8443":  false,
		"https://other.org:8443":   false,
		"https://example.org:9443": false,
		"https://example.org":      false,
	} {
		p, v, r := policyFixture(t, IPCOptions{Policy: allowPolicy("read")})
		p.Policy.(*policySlot).current.Load().Policy.Rules[0].AllowedOrigins = []string{"*"}
		pat, err := acl.ParseRemoteURLPattern("https://example.org:8443/*", nil)
		if err != nil {
			t.Fatal(err)
		}
		p.Authority.AllowCommand("read", acl.RemoteContext(pat))
		v.remote = true
		r.Sender.URL = doc
		r.URL, _ = url.Parse(origin)
		a, msg := p.Authorize(v, r)
		if _, _, ok := a.For(v); ok != want {
			t.Errorf("%s: %v %s", origin, ok, msg)
		}
	}
}

func TestSetPolicyCopies(t *testing.T) {
	p, v, r := policyFixture(t, IPCOptions{}, "read", "write")
	next := allowPolicy("read")
	if err := SetIPCPolicy(&tauri.Context{DocumentPolicy: p.Policy}, next); err != nil {
		t.Fatal(err)
	}
	next.Rules[0].AllowedCommands[0] = "write"
	r.Command = "write"
	a, _ := p.Authorize(v, r)
	if _, _, ok := a.For(v); ok {
		t.Error("the caller can still change the policy")
	}
}

func TestChannelTransport(t *testing.T) {
	strict := allowPolicy("read")
	strict.DefaultDeny, strict.ScopedACL = true, true
	for _, pol := range []*ipc.IPCPolicy{allowPolicy("read"), strict, {DefaultDeny: true}} {
		for _, change := range []string{"current", "suffix", "wrong key", "child", "stale", "origin", "disabled", "cancelled"} {
			ctx, cancel := context.WithCancel(context.Background())
			p, v, r := policyFixture(t, IPCOptions{Policy: pol, DocumentContext: func(string, string) context.Context { return ctx }, Disabled: func(label string) bool { return change == "disabled" && label == "view" }}, "plugin:__TAURI_CHANNEL__|fetchExtra")
			r.Command = "plugin:__TAURI_CHANNEL__|fetch"
			switch change {
			case "suffix":
				r.Command += "Extra"
			case "wrong key":
				r.InvokeKey = ""
			case "child":
				r.Sender.MainFrame = false
			case "stale":
				r.Sender.IsCurrent = func() bool { return false }
			case "origin":
				r.Sender.URL = "notes://localhost/page"
				r.URL, _ = url.Parse("notes://localhost")
			case "cancelled":
				cancel()
			}
			a, msg := p.Authorize(v, r)
			_, _, ok := a.For(v)
			cancel()
			if ok != (change == "current" && len(pol.Rules) > 0) {
				t.Errorf("%s grant %t: %s", change, ok, msg)
			}
		}
	}
}

func TestRegisteredSchemePublicPolicy(t *testing.T) {
	for _, listed := range []bool{false, true} {
		pol := allowPolicy("read")
		if listed {
			pol.LocalOrigins = []string{"notes://localhost"}
		}
		p, v, r := policyFixture(t, IPCOptions{Policy: pol}, "read")
		r.Sender.URL = "notes://localhost/page"
		r.URL, _ = url.Parse("notes://localhost")
		a, msg := p.Authorize(v, r)
		if _, _, ok := a.For(v); ok != listed {
			t.Errorf("listed %t grant %t: %s", listed, ok, msg)
		}
	}
}

func TestTauriOriginBootstrapIncludesLoadHTML(t *testing.T) {
	d := &documentPolicy{IPCOptions: IPCOptions{Policy: allowPolicy("read")}, useTauriOrigin: true, goos: "darwin"}
	for _, override := range [][]string{nil, {"tauri://localhost"}} {
		d.Policy.LocalOrigins = override
		scripts := d.Scripts("main", "main", []rt.InitializationScript{{Script: "installKey()", InvokeKeyScript: true}}, nil)
		var key string
		for _, s := range scripts {
			if s.InvokeKeyScript {
				key = s.Script
			}
		}
		if key == "" || strings.Contains(key, `"about:blank"`) != (override == nil) {
			t.Fatalf("wrong LoadHTML bootstrap for LocalOrigins %v: %s", override, key)
		}
	}
}

// A window can be replaced with the same label and a different scheme.
// Both the native check and the context given to the router must observe
// the same scheme during one call, and the next call must read it anew.
func TestDocumentSchemeSnapshot(t *testing.T) {
	secure := false
	policy := allowPolicy("read")
	d := &documentPolicy{useTauriOrigin: true, goos: "windows", IPCOptions: IPCOptions{Policy: policy, WindowHTTPS: func(_ string) bool {
		current := secure
		secure = !secure
		return current
	}}}
	for _, useHTTPS := range []bool{false, true, false} {
		origin := TauriOrigin("windows", useHTTPS)
		other := TauriOrigin("windows", !useHTTPS)
		ctx, _, err := d.Authorize("main", "main", origin+"/index.html", "read")
		if err != nil {
			t.Fatal(err)
		}
		if !ipc.IsAppOrigin(ctx, origin) || ipc.IsAppOrigin(ctx, other) {
			t.Fatalf("inconsistent scheme for %s", origin)
		}
		if len(policy.LocalOrigins) != 0 {
			t.Fatal("changed the project's origins")
		}
	}
}

func BenchmarkDocumentAuthorization(b *testing.B) {
	for _, n := range []int{1, 129, 513} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			const cmd = "plugin:app|version"
			policy := allowPolicy(cmd)
			for k := 1; k < n; k++ {
				policy.Rules = append(policy.Rules, ipc.CapabilityRule{Windows: []string{fmt.Sprintf("panel-%d", k)}, Local: true, AllowedCommands: []string{cmd}})
			}
			policy.ScopedACL = true
			policy.DefaultDeny = true
			d := &documentPolicy{IPCOptions: IPCOptions{Policy: policy}, useTauriOrigin: true, goos: "linux"}
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := d.Authorize("main", "main", "tauri://localhost/index.html", cmd); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
