package desktopadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	port "github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

type stubProtocolView struct {
	port.ProtocolView
	window string
	label  string
	local  bool
}

func (v stubProtocolView) WindowLabel() string      { return v.window }
func (v stubProtocolView) Label() string            { return v.label }
func (v stubProtocolView) IsRegistered() bool       { return true }
func (v stubProtocolView) IsLocalURL(*url.URL) bool { return v.local }

func TestBuildRuntimeAuthorityFromCapabilities(t *testing.T) {
	files := fstest.MapFS{
		"default.json": {Data: []byte(`{
			"identifier": "default",
			"windows": ["main"],
			"permissions": [
				"core:default",
				"core:window:allow-toggle-maximize",
				"core:window:deny-hide"
			]
		}`)},
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := BuildRuntimeAuthority(pol, "windows")
	if err != nil {
		t.Fatal(err)
	}
	if auth.HasAppManifest() {
		t.Fatal("expected HasAppManifest() == false when no app ACL is declared")
	}

	view := stubProtocolView{window: "main", label: "main", local: true}
	proto := port.Protocol{
		Authority: auth,
		InvokeKey: "test-key",
		Lookup:    func(string) port.ProtocolView { return view },
	}
	originURL, err := url.Parse("http://tauri.localhost/")
	if err != nil {
		t.Fatal(err)
	}
	mkReq := func(cmd string) port.InvokeRequest {
		return port.InvokeRequest{
			Command:   cmd,
			URL:       originURL,
			InvokeKey: "test-key",
			Sender: port.CommittedSender{
				Label:     "main",
				URL:       originURL.String(),
				MainFrame: true,
			},
		}
	}
	if _, msg := proto.Authorize(view, mkReq("plugin:event|listen")); msg != "" {
		t.Fatalf("plugin:event|listen refused: %s", msg)
	}

	// Explicitly allowed window command.
	if _, msg := proto.Authorize(view, mkReq("plugin:window|toggle_maximize")); msg != "" {
		t.Fatalf("plugin:window|toggle_maximize refused: %s", msg)
	}

	// Undeclared plugin command refused with exact Tauri release message.
	if _, msg := proto.Authorize(view, mkReq("plugin:fs|read_file")); msg != "Command plugin:fs|read_file not allowed by ACL" {
		t.Fatalf("release refusal = %q, want %q", msg, "Command plugin:fs|read_file not allowed by ACL")
	}

	// Debug mode returns manifest-backed ResolveAccessMessage.
	proto.Debug = true
	if _, msg := proto.Authorize(view, mkReq("plugin:fs|read_file")); !strings.Contains(msg, "fs.read_file not allowed.") || !strings.Contains(msg, "fs:allow-read-file") {
		t.Fatalf("debug refusal = %q, want fs.read_file permission hint", msg)
	}

	// Explicit deny overrides allow across windows.
	if got := auth.ResolveAccess("plugin:window|hide", "other", "other", port.LocalOrigin()); got != nil {
		t.Fatalf("denied command allowed on other window: %+v", got)
	}

	// Wrong window is refused for an allowed command.
	if got := auth.ResolveAccess("plugin:event|listen", "other", "other", port.LocalOrigin()); got != nil {
		t.Fatalf("main-only command allowed on other window: %+v", got)
	}

	// Foreign origin is refused even for allowed commands.
	if got := auth.ResolveAccess("plugin:event|listen", "main", "main", port.RemoteOrigin("https://evil.example/")); got != nil {
		t.Fatalf("foreign origin allowed: %+v", got)
	}
}

func TestAuthorityChecksPatternsOnlyForResolvedCommands(t *testing.T) {
	cfg := core.Config{}
	cfg.App.TauriWindowDefaults = true
	cfg.Build.TauriFeatures = &core.TauriFeatures{}
	for _, rule := range []string{
		`{"identifier":"empty","windows":["["],"permissions":[]}`,
		`{"identifier":"empty","remote":{"urls":["not a url"]},"permissions":[]}`,
		`{"identifier":"empty","webviews":["["],"permissions":["core:default"],"local":false}`,
	} {
		files := fstest.MapFS{"capabilities/empty.json": {Data: []byte(rule)}}
		policy, err := ipc.LoadProjectCapabilitiesForTarget(files, "capabilities", cfg, "linux", "arm64")
		if err != nil {
			t.Fatal(err)
		}
		auth, err := BuildRuntimeAuthority(policy, "linux")
		if err != nil {
			t.Errorf("%s: %v", rule, err)
			continue
		}
		if auth.ResolveAccess("plugin:app|name", "main", "main", port.LocalOrigin()) != nil {
			t.Error("an empty capability granted a command")
		}
	}
}

func TestBuildRuntimeAuthorityFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		pol  *ipc.IPCPolicy
	}{
		{"nil", nil},
		{"allow-all", ipc.AllowAll()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth, err := BuildRuntimeAuthority(tc.pol, "darwin")
			if err != nil {
				t.Fatal(err)
			}
			if auth.HasAppManifest() {
				t.Fatal("expected HasAppManifest() == false")
			}
			if got := auth.ResolveAccess("plugin:event|listen", "main", "main", port.LocalOrigin()); got != nil {
				t.Fatalf("expected fail-closed refusal for plugin command, got %+v", got)
			}
			if got := auth.ResolveAccess("app_cmd", "main", "main", port.RemoteOrigin("https://evil.example/")); got != nil {
				t.Fatalf("expected fail-closed refusal for remote origin, got %+v", got)
			}
		})
	}
}

func TestBuildRuntimeAuthorityAppACLAndScopes(t *testing.T) {
	files := fstest.MapFS{
		"scoped.json": {Data: []byte(`{
			"identifier": "scoped",
			"windows": ["main"],
			"permissions": [
				"allow-greet",
				{
					"identifier": "fs:allow-read-file",
					"allow": [{"path": "$APPDATA/*"}],
					"deny": [{"path": "$APPDATA/secret"}]
				},
				{
					"identifier": "fs:scope",
					"allow": [{"path": "$APPDATA/shared/*"}]
				}
			]
		}`)},
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := BuildRuntimeAuthority(pol, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if !auth.HasAppManifest() {
		t.Fatal("expected HasAppManifest() == true when app permission is declared")
	}
	if auth.ResolveAccess("greet", "main", "main", port.LocalOrigin()) == nil {
		t.Fatal("declared app command greet refused")
	}
	if auth.ResolveAccess("undeclared", "main", "main", port.LocalOrigin()) != nil {
		t.Fatal("undeclared app command allowed with HasAppManifest")
	}

	entries := auth.ResolveAccess("plugin:fs|read_file", "main", "main", port.LocalOrigin())
	if len(entries) == 0 {
		t.Fatal("fs:allow-read-file refused")
	}
	decodePath := func(v acl.Value) (string, error) {
		b, err := json.Marshal(v)
		if err != nil {
			return "", err
		}
		var obj struct {
			Path string `json:"path"`
		}
		return obj.Path, json.Unmarshal(b, &obj)
	}
	cs, err := port.ResolveCommandScope(auth, entries, decodePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs.Allows()) != 1 || *cs.Allows()[0] != "$APPDATA/*" {
		t.Fatalf("command scope allows = %v", cs.Allows())
	}
	if len(cs.Denies()) != 1 || *cs.Denies()[0] != "$APPDATA/secret" {
		t.Fatalf("command scope denies = %v", cs.Denies())
	}
	pluginName := "fs"
	gs, err := port.ResolveGlobalScope(auth, &pluginName, decodePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs.Allows()) != 1 || *gs.Allows()[0] != "$APPDATA/shared/*" {
		t.Fatalf("global scope allows = %v", gs.Allows())
	}
}

func TestBuildRuntimeAuthorityRemoteOriginAndWindowScopedDeny(t *testing.T) {
	pol := &ipc.IPCPolicy{
		DefaultDeny: true,
		Rules: []ipc.CapabilityRule{
			{
				ID:              "remote",
				Windows:         []string{"main"},
				AllowedOrigins:  []string{"https://app.example"},
				AllowedCommands: []string{"plugin:event|listen"},
			},
			{
				ID:             "deny-main-only",
				Windows:        []string{"secret"},
				Local:          true,
				DenyAllWindows: false,
				DeniedCommands: []string{"plugin:event|listen"},
			},
			{
				ID:              "allow-local",
				Windows:         []string{"main"},
				Local:           true,
				AllowedCommands: []string{"plugin:event|listen"},
			},
		},
	}
	auth, err := BuildRuntimeAuthority(pol, "windows")
	if err != nil {
		t.Fatal(err)
	}
	if auth.ResolveAccess("plugin:event|listen", "main", "main", port.RemoteOrigin("https://app.example/page")) == nil {
		t.Fatal("allowed remote origin refused")
	}
	if auth.ResolveAccess("plugin:event|listen", "main", "main", port.RemoteOrigin("https://other.example/page")) != nil {
		t.Fatal("unlisted remote origin allowed")
	}
	if auth.ResolveAccess("plugin:event|listen", "main", "main", port.LocalOrigin()) == nil {
		t.Fatal("window-scoped deny leaked to main window")
	}
}

// The commands of the compatibility shims go with the upstream command whose permission a capability names.
func TestBuildRuntimeAuthorityDialogQuestions(t *testing.T) {
	var cfg core.Config
	cfg.Build.TauriPluginVersions = map[string]string{"dialog": "2.6.0"}
	for _, grant := range []string{"message", "confirm", "ask"} {
		body := `{"identifier":"main","windows":["main"],"permissions":["dialog:allow-` + grant + `"]}`
		p, err := ipc.LoadProjectCapabilities(fstest.MapFS{"main.json": {Data: []byte(body)}}, ".", cfg)
		if err != nil {
			t.Fatal(err)
		}
		auth, err := BuildRuntimeAuthority(p.Clone(), "linux")
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{"message", "confirm", "ask"} {
			allowed := auth.ResolveAccess("plugin:dialog|"+cmd, "main", "main", port.LocalOrigin()) != nil
			if allowed != (cmd == grant) {
				t.Errorf("allow-%s: %s allowed %t", grant, cmd, allowed)
			}
		}
	}
}

func TestBuildRuntimeAuthorityOfTheCompatCommands(t *testing.T) {
	const own, gate = "plugin:process|relaunch", "plugin:process|restart"
	rule := ipc.CapabilityRule{ID: "main", Windows: []string{"*"}, Local: true, AllowedCommands: []string{gate}}
	allowed := func(rules ...ipc.CapabilityRule) bool {
		t.Helper()
		auth, err := BuildRuntimeAuthority(&ipc.IPCPolicy{DefaultDeny: true, Rules: rules}, "linux")
		if err != nil {
			t.Fatal(err)
		}
		return auth.ResolveAccess(own, "main", "main", port.LocalOrigin()) != nil
	}
	if !allowed(rule) {
		t.Error("a permission for", gate, "does not allow", own)
	}
	denied := rule
	denied.AllowedCommands, denied.DeniedCommands = nil, []string{gate}
	if allowed(ipc.CapabilityRule{ID: "own", Windows: []string{"*"}, Local: true, AllowedCommands: []string{own}}, denied) {
		t.Error("a denied", gate, "allows", own)
	}
	denied.DeniedCommands, denied.AllowedCommands = nil, []string{"plugin:process|exit"}
	if allowed(denied) {
		t.Error("another permission allows", own)
	}
}

func TestAppBuildPopulatesAuthorityAndDefaultIcon(t *testing.T) {
	prev := defaultWindowIconFromResource
	t.Cleanup(func() { defaultWindowIconFromResource = prev })
	wantRGBA := []byte{10, 20, 30, 255}
	defaultWindowIconFromResource = func() (image.Image, bool) {
		return image.NewOwned(wantRGBA, 1, 1), true
	}

	files := fstest.MapFS{
		"default.json": {Data: []byte(`{"identifier":"default","windows":["main"],"permissions":["core:event:allow-listen"]}`)},
	}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	stopErr := errors.New("stop after connect")
	var gotAuth *port.RuntimeAuthority
	var gotIcon *rt.Icon
	app := &App{
		opts: Options{
			Settings: Settings{GOOS: "windows"},
			Logger:   slog.Default(),
			Policy:   pol,
			Thread:   func() (uint64, bool) { return 1, true },
			Builder:  func(rt.RuntimeType) *tauri.Builder { return nil },
			Connect: []func(*tauri.Builder, *tauri.Context, Application) (*tauri.Builder, error){
				func(b *tauri.Builder, c *tauri.Context, _ Application) (*tauri.Builder, error) {
					gotAuth = c.Authority
					gotIcon = c.DefaultIcon
					return nil, stopErr
				},
			},
		},
	}
	if err := app.build(); !errors.Is(err, stopErr) {
		t.Fatalf("app.build() err = %v, want %v", err, stopErr)
	}
	if gotAuth == nil {
		t.Fatal("expected context.Authority populated by app.build()")
	}
	if gotAuth.ResolveAccess("plugin:event|listen", "main", "main", port.LocalOrigin()) == nil {
		t.Fatal("expected listen allowed")
	}
	if gotAuth.ResolveAccess("plugin:fs|read_file", "main", "main", port.LocalOrigin()) != nil {
		t.Fatal("expected read_file denied")
	}
	if gotIcon == nil || gotIcon.Width != 1 || gotIcon.Height != 1 || !bytes.Equal(gotIcon.RGBA, wantRGBA) {
		t.Fatalf("expected context.DefaultIcon populated by app.build(), got %+v", gotIcon)
	}
}

func TestBundledACLManifestsValid(t *testing.T) {
	manifests, err := bundledACLManifests()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := manifests["core:event"]; !ok {
		t.Fatal("missing core:event manifest")
	}
	if _, ok := manifests["fs"]; !ok {
		t.Fatal("missing fs manifest")
	}
	if _, ok := manifests["core:window"]; !ok {
		t.Fatal("missing core:window manifest")
	}
}

func TestPublicWildcardOriginBuilds(t *testing.T) {
	p := &ipc.IPCPolicy{DefaultDeny: true, Rules: []ipc.CapabilityRule{{
		ID: "public", Windows: []string{"main"},
		AllowedOrigins: []string{"*"}, AllowedCommands: []string{"version"},
	}}}
	if _, err := BuildRuntimeAuthority(p, "darwin"); err != nil {
		t.Fatalf("documented Gouri origin pattern refused: %v", err)
	}
	if got := callOver(t, IPCOptions{Policy: p}, "https://example.com:8181/path", "version"); got != "" {
		t.Fatal(got)
	}
	if got := callOver(t, IPCOptions{Policy: p}, "about:blank", "version"); got == "" {
		t.Fatal("opaque origin accepted")
	}
	p.Rules[0].AllowedOrigins = []string{"no scheme"}
	if _, err := BuildRuntimeAuthority(p, "darwin"); err == nil {
		t.Fatal("relative origin accepted")
	}
}

func TestCapabilityWebviewTargets(t *testing.T) {
	files := fstest.MapFS{"editor.json": {Data: []byte(`{"identifier":"edit","windows":["desk-*"],"webviews":["pane[1-3]"],"permissions":["core:window:allow-set-title"]}`)}}
	pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := BuildRuntimeAuthority(pol, "linux")
	if err != nil {
		t.Fatal(err)
	}
	const cmd = "plugin:window|set_title"
	guard := ipc.RuntimeGuard{Policy: pol}
	committed := &ipc.PageCall{Window: "desk-a", Webview: "pane2", Origin: "gouri://localhost"}
	for _, tt := range []struct {
		window, view string
		want         bool
	}{
		{"desk-a", "pane2", true}, {"main", "pane2", true}, {"desk-a", "tools", true},
		{"main", "tools", false}, {"pane2", "main", false}, {"main", "desk-a", false},
	} {
		page := pageInWindow(committed, tt.window, tt.view)
		if err := guard.Authorize(*page, cmd); (err == nil) != tt.want {
			t.Errorf("policy %s/%s: %v", tt.window, tt.view, err)
		}
		rules := auth.ResolveAccess(cmd, tt.window, tt.view, port.LocalOrigin())
		if (len(rules) > 0) != tt.want {
			t.Errorf("authority %s/%s: %+v", tt.window, tt.view, rules)
		}
	}
	if pageInWindow(nil, "main", "pane") != nil || committed.Window != "desk-a" || committed.Webview != "pane2" {
		t.Fatal("changed the committed page")
	}
}

func TestExplicitEmptyTauriTargets(t *testing.T) {
	for _, target := range []string{"windows", "webviews"} {
		files := fstest.MapFS{"access.json": {Data: []byte(`{"identifier":"access","` + target + `":[""," main "],"permissions":["core:window:allow-title"]}`)}}
		pol, err := ipc.ParseTauriCapabilitiesFS(files, ".")
		if err != nil {
			t.Fatal(err)
		}
		auth, err := BuildRuntimeAuthority(pol, "linux")
		if err != nil {
			t.Fatal(err)
		}
		const cmd = "plugin:window|title"
		guard := ipc.RuntimeGuard{Policy: pol}
		for _, w := range []string{"", "main"} {
			for _, v := range []string{"", "main"} {
				want := target == "windows" && w == "" || target == "webviews" && v == ""
				page := ipc.PageCall{Window: w, Webview: v, ExactLabels: true, Origin: "gouri://localhost"}
				err := guard.Authorize(page, cmd)
				entries := auth.ResolveAccess(cmd, w, v, port.LocalOrigin())
				if (err == nil) != want || (len(entries) > 0) != want {
					t.Errorf("%s window %q view %q: guard=%v, entries=%d, want allowed=%t", target, w, v, err, len(entries), want)
				}
			}
		}
	}
	d := &documentPolicy{IPCOptions: IPCOptions{Policy: ipc.AllowAll()}}
	if _, _, err := d.Authorize("", "", "gouri://localhost/", "who"); err == nil {
		t.Fatal("accepted missing identity without a registered view")
	}
}

// Before fs 2.5.2 these are literal command names. The plugin will
// report "not found" after authorization. Later manifests use scopes.
func TestSourceCommandWireNames(t *testing.T) {
	fs := fstest.MapFS{"main.json": {Data: []byte(`{"identifier":"main","windows":["main"],"permissions":["fs:default"]}`)}}
	for _, version := range []string{"2.5.1", "2.5.2"} {
		var cfg core.Config
		cfg.App.TauriWindowDefaults = true
		cfg.Build.TauriPluginVersions = map[string]string{"fs": version}
		policy, err := ipc.LoadProjectCapabilities(fs, ".", cfg)
		if err != nil {
			t.Fatal(err)
		}
		p, view, r := policyFixture(t, IPCOptions{Policy: policy})
		p.Authority, err = BuildRuntimeAuthority(policy, "linux")
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range []string{"scope-app-index", "scope-app-recursive", "scope_app_index", "scopeAppRecursive"} {
			r.Command = "plugin:fs|" + cmd
			answer, why := p.Authorize(view, r)
			req, _, ok := answer.For(view)
			want := version == "2.5.1" && strings.Contains(cmd, "-")
			if ok != want || ok && req.Command != r.Command || !ok && why == "" {
				t.Errorf("%s %s: allowed %t, got %q, reason %q", version, r.Command, ok, req.Command, why)
			}
		}
	}
}

func TestInlinedCommandsKeepDistinctScopes(t *testing.T) {
	fs := fstest.MapFS{"main.json": {Data: []byte(`{"identifier":"main","windows":["main"],"permissions":[
 {"identifier":"reader:one","allow":["first"]},{"identifier":"reader:two","allow":["second"]}]}`)}}
	var cfg core.Config
	cfg.App.TauriWindowDefaults = true
	cfg.App.Security.InlinedPlugins = map[string]json.RawMessage{"reader": json.RawMessage(`{"permissions":{
   "one":{"identifier":"one","commands":{"allow":["listEntries"]}},
   "two":{"identifier":"two","commands":{"allow":["list_entries"]}}
 }}`)}
	policy, err := ipc.LoadProjectCapabilities(fs, ".", cfg)
	if err != nil {
		t.Fatal(err)
	}
	p, view, r := policyFixture(t, IPCOptions{Policy: policy})
	p.Authority, err = BuildRuntimeAuthority(policy, "linux")
	if err != nil {
		t.Fatal(err)
	}
	for cmd, want := range map[string]string{"listEntries": "first", "list_entries": "second", "list-entries": ""} {
		r.Command = "plugin:reader|" + cmd
		answer, why := p.Authorize(view, r)
		_, entries, ok := answer.For(view)
		if want == "" {
			if ok || why == "" {
				t.Fatalf("unexpected name %s accepted", cmd)
			}
			continue
		}
		if !ok || len(entries) != 1 {
			t.Errorf("%s got %d matches: %s", cmd, len(entries), why)
			continue
		}
		scope, err := port.ResolveCommandScope(p.Authority, entries, func(v acl.Value) (string, error) {
			if v.Kind != acl.ValueString {
				return "", errors.New("expected a string scope")
			}
			return v.String, nil
		})
		if err != nil || len(scope.Allows()) != 1 || *scope.Allows()[0] != want {
			t.Errorf("%s: wanted just %q, got %d entries, error %v", cmd, want, len(scope.Allows()), err)
		}
	}
	// An explicit host denial still applies to all spellings.
	denied := policy.Clone()
	denied.Rules[0].DeniedCommands = []string{"plugin:reader|list_entries"}
	p, view, r = policyFixture(t, IPCOptions{Policy: denied})
	p.Authority, err = BuildRuntimeAuthority(denied, "linux")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"list_entries", "listEntries"} {
		r.Command = "plugin:reader|" + cmd
		answer, why := p.Authorize(view, r)
		if _, _, ok := answer.For(view); ok || why == "" {
			t.Errorf("expected explicit denial for %s", cmd)
		}
	}
}

func TestTauriSchedulingUsesCommandSpelling(t *testing.T) {
	const camel = "plugin:reader|listEntries"
	const snake = "plugin:reader|list_entries"
	var cfg core.Config
	cfg.App.TauriWindowDefaults = true
	cfg.App.Security.InlinedPlugins = map[string]json.RawMessage{"reader": json.RawMessage(`{"permissions":{
 "all":{"identifier":"all","commands":{"allow":["list_entries","listEntries"]}}
 }}`)}
	fs := fstest.MapFS{"main.json": {Data: []byte(`{"identifier":"main","windows":["main"],"permissions":["reader:all"]}`)}}
	policy, err := ipc.LoadProjectCapabilities(fs, ".", cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := fixture8(t, BindingOptions{Async: func(cmd string, exact bool) bool { return exact && cmd == camel }})
	if err := f.policy.replace(policy); err != nil {
		t.Fatal(err)
	}
	if !f.beside(camel) || f.beside(snake) {
		t.Fatalf("camelCase beside %v, snake_case beside %v", f.beside(camel), f.beside(snake))
	}
}
