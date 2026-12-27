package ipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func mustPolicyFromCapabilities(t *testing.T, files map[string]string) *IPCPolicy {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pol, err := ParseTauriCapabilitiesDir(dir)
	if err != nil {
		t.Fatalf("ParseTauriCapabilitiesDir: %v", err)
	}
	if pol == nil {
		t.Fatal("ParseTauriCapabilitiesDir returned nil policy")
	}
	return pol
}

// Regression: with no policy configured, any origin (a remote page the webview
// navigated to, or a cross-origin iframe) could invoke every command.
func TestRouterRejectsRemoteOriginWithoutPolicy(t *testing.T) {
	r := NewRouter()
	called := 0
	r.Bind("read_secrets", func(context.Context, json.RawMessage) (any, error) {
		called++
		return "secret", nil
	})

	for _, tc := range []struct {
		origin, page string
	}{
		{"https://evil.example", "https://evil.example/page"},
		{"", "https://evil.example/frame.html"},
		{"file://", "file:///tmp/x.html"},
		{"null", ""},
		{"data:", "data:text/html,hi"},
	} {
		ctx := WithNativeWindowLabel(context.Background(), "main")
		ctx = WithOrigin(ctx, tc.origin)
		ctx = WithPageURL(ctx, tc.page)
		resp := r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: "read_secrets"})
		if resp.OK || !strings.Contains(resp.Error, ErrCodePermissionDenied) {
			t.Errorf("origin %q page %q: expected permission denied, got %+v", tc.origin, tc.page, resp)
		}
	}
	if called != 0 {
		t.Fatalf("handler ran %d times for remote origins", called)
	}

	for origin, want := range map[string]bool{
		"gouri://localhost": true,
		// Any program can listen on a local port, any page can be about:blank,
		// and a page without an address is unknown.
		"http://localhost:5173": false, "about:blank": false, "": false,
	} {
		ctx := WithNativeWindowLabel(context.Background(), "main")
		ctx = WithOrigin(ctx, origin)
		if resp := r.Handle(ctx, core.InvokeRequest{ID: "2", Cmd: "read_secrets"}); resp.OK != want {
			t.Errorf("origin %q: %+v, want ok=%v", origin, resp, want)
		}
	}
}

func TestAuthorizeNativeRemoteNeedsExplicitCapability(t *testing.T) {
	var nilPol *IPCPolicy
	if err := nilPol.AuthorizeNative("main", "https://evil.example", "", "x"); err == nil {
		t.Fatal("nil policy must reject remote origins")
	}
	pol := mustPolicyFromCapabilities(t, map[string]string{"remote.json": `{
	  "identifier": "remote",
	  "windows": ["main"],
	  "remote": {"urls": ["https://*.trusted.example"]},
	  "permissions": ["core:event:default"]
	}`})
	if err := pol.AuthorizeNative("main", "https://app.trusted.example", "https://app.trusted.example/", "plugin:event|listen"); err != nil {
		t.Fatalf("trusted remote denied: %v", err)
	}
	if err := pol.AuthorizeNative("main", "https://evil.example", "https://evil.example/", "plugin:event|listen"); err == nil {
		t.Fatal("untrusted remote allowed")
	}
	if err := pol.AuthorizeNative("other", "https://app.trusted.example", "", "plugin:event|listen"); err == nil {
		t.Fatal("trusted remote allowed on a window the capability does not cover")
	}
	// Remote content never reaches app commands unless the capability lists them.
	if err := pol.AuthorizeNative("main", "https://app.trusted.example", "", "save_file"); err == nil {
		t.Fatal("remote origin reached an app command without an app permission")
	}
}

// Regression: "<plugin>:deny-*" permissions were mapped to *allow* entries
// (e.g. "fs:deny-remove" granted plugin:fs|remove).
func TestCapabilityDenyPermissionsDenyAndOverride(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": ["fs:read-all", "fs:deny-read-text-file", "fs:deny-remove"]
	}`})
	for _, cmd := range []string{"plugin:fs|read_text_file", "plugin:fs|readTextFile", "plugin:fs|remove"} {
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err == nil {
			t.Errorf("%s allowed despite deny permission", cmd)
		}
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:fs|read_file"); err != nil {
		t.Errorf("read_file from fs:read-all denied: %v", err)
	}
	if got := MapTauriPermissionToCommands("fs:deny-remove"); len(got) != 0 {
		t.Errorf("MapTauriPermissionToCommands(fs:deny-remove) = %v, want none", got)
	}
}

// Regression: scope-only permissions (fs:scope, fs:scope-*) and unknown
// fs:* identifiers mapped to plugin:fs|* (every fs command, unscoped).
func TestCapabilityScopePermissionsDoNotGrantCommands(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": [{"identifier": "fs:scope", "allow": [{"path": "$APPDATA/**"}]}, "fs:scope-home-recursive"]
	}`})
	for _, cmd := range []string{"plugin:fs|write_file", "plugin:fs|remove", "plugin:fs|read_text_file"} {
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err == nil {
			t.Errorf("%s allowed by a scope-only permission", cmd)
		}
	}
	if _, err := ParseTauriCapabilityJSON([]byte(`{"identifier":"x","windows":["main"],"permissions":["fs:allow-everything-please"]}`)); err != nil {
		t.Fatalf("autogenerated-shaped identifier should resolve: %v", err)
	}
	if _, err := ParseTauriCapabilityJSON([]byte(`{"identifier":"x","windows":["main"],"permissions":["fs:read-everything"]}`)); err == nil {
		t.Fatal("unknown fs permission must be rejected, not widened to plugin:fs|*")
	}
}

// Regression: core:default mapped to plugin:window|* (and friends), granting
// mutating window commands Tauri's core:window:default does not include.
func TestCoreDefaultMatchesUpstreamDefaults(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default", "windows": ["main"], "permissions": ["core:default"]
	}`})
	for _, cmd := range []string{"plugin:window|inner_size", "plugin:event|listen", "plugin:path|resolve_directory", "plugin:app|version", "plugin:webview|get_all_webviews"} {
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err != nil {
			t.Errorf("%s denied under core:default: %v", cmd, err)
		}
	}
	for _, cmd := range []string{"plugin:window|close", "plugin:window|set_size", "plugin:window|start_dragging", "plugin:webview|create_webview_window", "plugin:fs|read_file"} {
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err == nil {
			t.Errorf("%s allowed under core:default", cmd)
		}
	}
	pol = mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default", "windows": ["main"], "permissions": ["core:default", "core:window:allow-start-dragging"]
	}`})
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:window|start_dragging"); err != nil {
		t.Errorf("explicit core:window:allow-start-dragging denied: %v", err)
	}
}

// Regression: a capability listing only "webviews" applied to every window
// ("*"), and "local": false without remote URLs allowed any origin.
func TestCapabilityTargetsAndLocalFlag(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{
		"a.json": `{"identifier":"a","webviews":["editor"],"permissions":["dialog:allow-open"]}`,
		"b.json": `{"identifier":"b","windows":["main"],"local":false,"permissions":["dialog:allow-save"]}`,
	})
	if err := pol.Authorize("editor", "gouri://localhost", "", "plugin:dialog|open"); err != nil {
		t.Errorf("webview target denied: %v", err)
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:dialog|open"); err == nil {
		t.Error("webviews-only capability applied to another window")
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:dialog|save"); err == nil {
		t.Error("local:false capability without remote URLs still authorized a call")
	}
	rule, err := ParseTauriCapabilityJSON([]byte(`{"identifier":"none","permissions":["dialog:allow-open"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(rule.Windows) != 0 {
		t.Errorf("capability without windows/webviews targets %v, want nothing", rule.Windows)
	}
}

func TestCapabilityPlatformsFilter(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{
		"other.json": `{"identifier":"o","windows":["main"],"platforms":["iOS","android"],"permissions":["dialog:allow-open"]}`,
	})
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:dialog|open"); err == nil {
		t.Fatal("capability for other platforms applied on desktop")
	}
}

func TestCapabilityFileShapesAndTOML(t *testing.T) {
	jsonBody := `{
	  "identifier": "main",
	  "windows": ["main"],
	  "remote": {"urls": ["https://trusted.example"]},
	  "permissions": [
	    "core:default",
	    {"identifier": "fs:allow-read-text-file", "allow": [{"path": "$HOME/notes/*"}], "deny": [{"path": "$HOME/notes/.secret"}]}
	  ]
	}`
	tomlBody := `# capability in TOML
identifier = "main"
windows = ["main"]
remote.urls = [
  "https://trusted.example", # trailing comment
]
permissions = [
  "core:default",
  { identifier = 'fs:allow-read-text-file', allow = [{ path = "$HOME/notes/*" }], deny = [{ path = "$HOME/notes/.secret" }] },
]
`
	fromJSON := mustPolicyFromCapabilities(t, map[string]string{"main.json": jsonBody})
	fromTOML := mustPolicyFromCapabilities(t, map[string]string{"main.toml": tomlBody})
	if !reflect.DeepEqual(normalizeRules(fromJSON.Rules), normalizeRules(fromTOML.Rules)) {
		t.Fatalf("TOML capability differs from JSON:\njson=%+v\ntoml=%+v", fromJSON.Rules, fromTOML.Rules)
	}

	list := mustPolicyFromCapabilities(t, map[string]string{"list.json": `[
	  {"identifier":"one","windows":["a"],"permissions":["dialog:allow-open"]},
	  {"identifier":"two","windows":["b"],"permissions":["dialog:allow-save"]}
	]`})
	named := mustPolicyFromCapabilities(t, map[string]string{"named.json": `{"capabilities":[
	  {"identifier":"one","windows":["a"],"permissions":["dialog:allow-open"]},
	  {"identifier":"two","windows":["b"],"permissions":["dialog:allow-save"]}
	]}`})
	for _, pol := range []*IPCPolicy{list, named} {
		if len(pol.Rules) != 2 {
			t.Fatalf("expected 2 rules, got %d", len(pol.Rules))
		}
		if err := pol.Authorize("b", "gouri://localhost", "", "plugin:dialog|save"); err != nil {
			t.Errorf("list capability denied: %v", err)
		}
	}

	if _, err := ParseTauriCapabilitiesFS(os.DirFS(t.TempDir()), "."); err != nil {
		t.Fatalf("empty dir: %v", err)
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "x.toml"), []byte("identifier = \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseTauriCapabilitiesDir(bad); err == nil {
		t.Fatal("invalid TOML capability accepted")
	}
}

func normalizeRules(rules []CapabilityRule) []CapabilityRule {
	b, _ := json.Marshal(rules)
	var out []CapabilityRule
	_ = json.Unmarshal(b, &out)
	return out
}

func TestRouterAttachesResolvedScope(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default",
	  "windows": ["main"],
	  "permissions": [
	    "fs:allow-appdata-read-recursive",
	    {"identifier": "fs:allow-write-text-file", "allow": [{"path": "$APPDATA/out.txt"}]},
	    {"identifier": "fs:scope", "deny": [{"path": "$APPDATA/private/**"}]}
	  ]
	}`})
	r := NewRouter()
	r.SetPolicy(pol)
	var seen []*CommandScope
	handler := func(ctx context.Context, _ json.RawMessage) (any, error) {
		s, ok := CommandScopeFromContext(ctx)
		if !ok {
			t.Error("no scope attached to ctx")
		}
		seen = append(seen, s)
		return nil, nil
	}
	r.Bind("plugin:fs|read_text_file", handler)
	r.Bind("plugin:fs|write_text_file", handler)
	r.Bind("app_cmd", handler)

	ctx := WithOrigin(WithNativeWindowLabel(context.Background(), "main"), "gouri://localhost")
	for _, cmd := range []string{"plugin:fs|read_text_file", "plugin:fs|write_text_file", "app_cmd"} {
		if resp := r.Handle(ctx, core.InvokeRequest{ID: "1", Cmd: cmd}); !resp.OK {
			t.Fatalf("%s: %+v", cmd, resp)
		}
	}
	read, write := seen[0], seen[1]
	if got := scopeStrings(read.Allow); !reflect.DeepEqual(got, []string{`{"path":"$APPDATA"}`, `{"path":"$APPDATA/**"}`}) {
		t.Errorf("read allow scope = %v", got)
	}
	if got := scopeStrings(write.Allow); !reflect.DeepEqual(got, []string{`{"path": "$APPDATA/out.txt"}`, `{"path":"$APPDATA"}`, `{"path":"$APPDATA/**"}`}) {
		t.Errorf("write allow scope = %v", got)
	}
	for _, s := range []*CommandScope{read, write} {
		if got := scopeStrings(s.Deny); len(got) != 1 || !strings.Contains(got[0], "$APPDATA/private/**") {
			t.Errorf("deny scope = %v", got)
		}
	}
	if pol.AllowLocalAppCommands != true {
		t.Error("capabilities without app permissions must allow local app commands")
	}
}

func scopeStrings(in []json.RawMessage) []string {
	out := make([]string, len(in))
	for i, r := range in {
		out[i] = string(r)
	}
	return out
}

func TestAppPermissionsRequireACL(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default", "windows": ["main"], "permissions": ["allow-save-doc"]
	}`})
	if pol.AllowLocalAppCommands {
		t.Fatal("app permissions present: app commands must go through the ACL")
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "save_doc"); err != nil {
		t.Errorf("allowed app command denied: %v", err)
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "delete_doc"); err == nil {
		t.Error("unlisted app command allowed although the app defines app permissions")
	}
}

func TestCanonicalCommand(t *testing.T) {
	for in, want := range map[string]string{
		"plugin:fs|read-file":                 "plugin:fs|read_file",
		"plugin:fs|readFile":                  "plugin:fs|read_file",
		"plugin:fs|read_file":                 "plugin:fs|read_file",
		"plugin:fs|":                          "plugin:fs|",
		"plugin:fs":                           "plugin:fs",
		"plugin:fs|readTextFile":              "plugin:fs|read_text_file",
		"plugin:fs|read_text_file":            "plugin:fs|read_text_file",
		"plugin:clipboard|writeText":          "plugin:clipboard-manager|write_text",
		"plugin:window|*":                     "plugin:window|*",
		"plugin:global-shortcut|isRegistered": "plugin:global-shortcut|is_registered",
		"my_command":                          "my_command",
	} {
		if got := CanonicalCommand(in); got != want {
			t.Errorf("CanonicalCommand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGeneratedPermissionTableIntegrity(t *testing.T) {
	if len(tauriPermissionTable) < 500 {
		t.Fatalf("permission table too small: %d", len(tauriPermissionTable))
	}
	for id, def := range tauriPermissionTable {
		for _, m := range def.Set {
			if _, ok := tauriPermissionTable[m]; !ok {
				t.Errorf("%s references unknown member %s", id, m)
			}
		}
		for _, c := range append(append([]string(nil), def.Allow...), def.Deny...) {
			if !strings.HasPrefix(c, "plugin:") || !strings.Contains(c, "|") {
				t.Errorf("%s has malformed command %q", id, c)
			}
		}
	}
	for _, id := range []string{"core:default", "core:window:default", "fs:default", "fs:allow-appdata-read-recursive", "opener:default", "dialog:default", "shell:default", "clipboard-manager:allow-read-text"} {
		if _, ok := tauriPermissionTable[id]; !ok {
			t.Errorf("missing upstream permission %s", id)
		}
	}
}

// Regression (review of #12, finding 1): DefaultLocalOrigins' about:blank was
// copied into every local capability rule and matched as a hierarchical
// pattern with an empty host, so any about: origin (a sandboxed about:srcdoc
// frame) passed the remote-origin gate with the window's full capability.
func TestOpaqueOriginsDoNotInheritLocalCapability(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{
		"default.json": `{"identifier":"default","windows":["main"],"permissions":["fs:allow-read-text-file",{"identifier":"fs:scope","allow":[{"path":"$HOME/**"}]}]}`,
	})
	for _, c := range []struct{ origin, pageURL string }{
		{"", "about:srcdoc"},
		{"about:srcdoc", "about:srcdoc"},
		{"", "about:evil"},
		{"data:", "data:text/html,x"},
		{"null", ""},
	} {
		if err := pol.AuthorizeNative("main", c.origin, c.pageURL, "plugin:fs|read_text_file"); err == nil {
			t.Errorf("opaque caller origin=%q page=%q was authorized", c.origin, c.pageURL)
		}
	}
	if err := pol.AuthorizeNative("main", "about:blank", "about:blank", "plugin:fs|read_text_file"); err == nil {
		t.Error("an about:blank document nobody vouches for was authorized")
	}
	blank := PageCall{Window: "main", Origin: "about:blank", PageURL: "about:blank", AppDocument: true}
	if err := (RuntimeGuard{Policy: pol}).Authorize(blank, "plugin:fs|read_text_file"); err != nil {
		t.Errorf("app-loaded about:blank document denied: %v", err)
	}
	if MatchOrigin("about:blank", "about:srcdoc", "") || !MatchOrigin("about:blank", "about:blank", "") {
		t.Error("MatchOrigin must match opaque patterns exactly")
	}
	if MatchOrigin("https://*", "", "about:srcdoc") {
		t.Error("an opaque caller matched a host pattern")
	}
}

// Regression (review of #12, finding 2): local capability rules held a copy
// of DefaultLocalOrigins, so narrowing IPCPolicy.LocalOrigins could not stop
// loopback pages (any local service) from using the capability.
func TestLocalOriginsNarrowCapabilityRules(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{
		"default.json": `{"identifier":"default","windows":["main"],"permissions":["fs:allow-read-text-file"]}`,
	})
	dev := RuntimeGuard{Policy: pol, Origins: []string{"http://localhost:9999"}}
	page := PageCall{Window: "main", Origin: "http://localhost:9999", PageURL: "http://localhost:9999/"}
	if err := dev.Authorize(page, "plugin:fs|read_text_file"); err != nil {
		t.Fatalf("the development server is not the application's own: %v", err)
	}
	pol.LocalOrigins = []string{"gouri://localhost"}
	if err := dev.Authorize(page, "plugin:fs|read_text_file"); err == nil {
		t.Fatal("loopback origin authorized after LocalOrigins was narrowed")
	}
	if err := pol.AuthorizeNative("main", "gouri://localhost", "gouri://localhost/index.html", "plugin:fs|read_text_file"); err != nil {
		t.Fatalf("app origin denied: %v", err)
	}
	if origins, restricted := pol.AllowedOriginsForWindow("main"); !restricted || len(origins) != 1 || origins[0] != "gouri://localhost" {
		t.Fatalf("AllowedOriginsForWindow = %v, %v; want the narrowed local set", origins, restricted)
	}
}

// Regression (review of #12, non-blocking 6): glob characters in permission
// identifiers were accepted, so the app permission "allow-*" granted the
// command pattern "*" (every command, plugins included).
func TestPermissionIdentifiersRejectGlobs(t *testing.T) {
	for _, id := range []string{"allow-*", "fs:allow-*", "x:allow-?", "allow-[a]", "fs:", "-allow", "fs:-allow-read", "allow-read-"} {
		body := `{"identifier":"x","windows":["main"],"permissions":["` + id + `"]}`
		if _, err := ParseTauriCapabilityJSON([]byte(body)); err == nil {
			t.Errorf("identifier %q accepted", id)
		}
	}
	for _, id := range []string{"core:default", "core:window:allow-start-dragging", "fs:allow-read-text-file", "allow-my-command"} {
		body := `{"identifier":"x","windows":["main"],"permissions":["` + id + `"]}`
		if _, err := ParseTauriCapabilityJSON([]byte(body)); err != nil {
			t.Errorf("identifier %q rejected: %v", id, err)
		}
	}
}

func TestWindowAndChildCapabilityTargets(t *testing.T) {
	original := mustPolicyFromCapabilities(t, map[string]string{
		"a.json": `{"identifier":"edit","windows":["desk-*"],"webviews":["pane[1-3]"],"permissions":["core:window:allow-set-title"]}`,
	})
	pol := original.Clone()
	original.Rules[0].Webviews[0] = "changed"
	guard := RuntimeGuard{Policy: pol}
	for _, tc := range []struct {
		window, view string
		want         bool
	}{
		{"main", "pane2", true}, {"other", "pane2", true}, {"desk-left", "tools", true},
		{"pane2", "tools", false}, {"main", "desk-left", false}, {"main", "pane4", false},
	} {
		call := PageCall{Window: tc.window, Webview: tc.view, Origin: "gouri://localhost"}
		const cmd = "plugin:window|set_title"
		_, err := guard.AuthorizeScoped(call, cmd)
		if (err == nil) != tc.want {
			t.Errorf("%s/%s direct: %v", tc.window, tc.view, err)
		}
		ctx := guard.Context(context.Background(), call)
		if NativeWindowLabelFromContext(ctx) != tc.window || NativeWebviewLabelFromContext(ctx) != tc.view {
			t.Errorf("wrong native identity on %s/%s", tc.window, tc.view)
		}
		_, _, err = authorizeAll(ctx, callerFromContext(ctx), pol, cmd)
		if (err == nil) != tc.want {
			t.Errorf("%s/%s router: %v", tc.window, tc.view, err)
		}
	}
	if NativeWebviewLabelFromContext(context.Background()) != "" || NativeWebviewLabelFromContext(nil) != "" ||
		NativeWebviewLabelFromContext(WithNativeWindowLabel(context.Background(), "main")) != "main" {
		t.Error("invalid implicit webview")
	}
}

func TestWebviewBridgeOrigins(t *testing.T) {
	p := &IPCPolicy{DefaultDeny: true, Rules: []CapabilityRule{{Webviews: []string{"panel[!4-7]"}, AllowedCommands: []string{"open"}, AllowedOrigins: []string{"https://docs.example.org"}}}}
	for _, view := range []string{"panel1", "panel4", "other"} {
		wanted := view == "panel1"
		if p.ShouldInjectBridgeForWebview("main", view) != wanted {
			t.Errorf("bridge on %s", view)
		}
		call := PageCall{Window: "main", Webview: view, Origin: "https://docs.example.org"}
		guard := RuntimeGuard{Policy: p}
		if err := guard.AuthorizeOrigin(call, "open"); (err == nil) != wanted {
			t.Errorf("origin on %s: %v", view, err)
		}
		origins, _ := p.allowedOriginsForWebview("main", view)
		if strings.Contains(strings.Join(origins, ","), "docs.example.org") != wanted {
			t.Errorf("scripts on %s: %v", view, origins)
		}
	}
}
