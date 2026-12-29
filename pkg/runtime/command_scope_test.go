//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"encoding/json"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestResolveCommandScope(t *testing.T) {
	var rules acl.Resolved
	if err := json.Unmarshal([]byte(`{
 "command_scope":{"4":{"allow":[{"section":"notes","page":9007199254740993}],"deny":[{"section":"draft"}]}},
 "global_scope":{"reader":{"allow":[{"section":"help"}],"deny":[{"section":"staff"}]}}
 }`), &rules); err != nil {
		t.Fatal(err)
	}
	label, err := (acl.DefaultGlobCompiler{}).CompileGlob("editor")
	if err != nil {
		t.Fatal(err)
	}
	id := uint64(4)
	rules.AllowedCommands = map[string][]acl.ResolvedCommand{
		"plugin:reader|open": {{Context: acl.LocalContext(), Windows: []acl.GlobPattern{label}, ScopeID: &id}},
		"plugin:reader|list": {{Context: acl.LocalContext(), Webviews: []acl.GlobPattern{label}}},
	}
	authority, err := ipc.NewRuntimeAuthority(nil, &rules, acl.TargetLinux)
	if err != nil {
		t.Fatal(err)
	}
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true, Authority: authority})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := appHandle{app.Handle()}
	for _, name := range []string{"editor", "preview"} {
		if _, err := tauri.NewWebviewWindowBuilder(app.Handle(), name, tauriutils.DefaultWebviewUrl()).Build(); err != nil {
			t.Fatal(err)
		}
	}
	v, _ := h.GetWebview("editor")
	w, _ := h.GetWebviewWindow("editor")
	other, _ := h.GetWebview("preview")
	for _, source := range []any{v, w, &ManagedWebview{Webview: app.Handle().GetWebview("editor")}} {
		got, err := ResolveCommandScope[map[string]any](source, "reader", "open")
		if err != nil || got == nil {
			t.Fatalf("resolve on %T: %v, %v", source, got, err)
		}
		c, g := got.CommandScope, got.GlobalScope
		if len(c.Allow) != 1 || len(c.Deny) != 1 || len(g.Allow) != 1 || len(g.Deny) != 1 || c.Allow[0]["page"] != json.Number("9007199254740993") || c.Deny[0]["section"] != "draft" || g.Allow[0]["section"] != "help" || g.Deny[0]["section"] != "staff" {
			t.Fatalf("wrong scope or aliased data: %+v", got)
		}
		c.Allow[0]["page"] = 1
		g.Deny[0]["section"] = "changed"
	}
	type rule struct{ Section string }
	empty, err := ResolveCommandScope[rule](v, "reader", "list")
	if err != nil || empty == nil || empty.CommandScope.Allow == nil || len(empty.CommandScope.Allow) != 0 || empty.CommandScope.Deny == nil || len(empty.GlobalScope.Allow) != 1 || empty.GlobalScope.Allow[0].Section != "help" {
		t.Fatalf("allowed unscoped command: %+v, %v", empty, err)
	}
	for _, tc := range []struct {
		source  any
		command string
	}{{other, "open"}, {v, "missing"}} {
		if got, err := ResolveCommandScope[rule](tc.source, "reader", tc.command); err != nil || got != nil {
			t.Fatalf("no access: %+v, %v", got, err)
		}
	}
	if got, err := ResolveCommandScope[string](v, "reader", "open"); err == nil || got != nil {
		t.Fatal("invalid scope type accepted", got)
	}
	for _, bad := range []any{nil, h, v.Window(), (*ManagedWebview)(nil), &ManagedWebviewWindow{}} {
		if got, err := ResolveCommandScope[rule](bad, "reader", "open"); err == nil || got != nil {
			t.Fatalf("invalid view %T: %+v, %v", bad, got, err)
		}
	}
}
