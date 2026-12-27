package ipc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func TestBuildCommandSelection(t *testing.T) {
	var cfg core.Config
	cfg.Build.RemoveUnusedCommands = true
	cfg.App.Security = core.SecurityConfig{
		DeclaredCommands: []string{"auto_ping", "finish"},
		Capabilities:     raws(`"active"`, `{"identifier":"inline","windows":["main"],"permissions":["allow-finish"]}`),
		AppPermissions: raws(`{
            "default":{"permissions":["allow-auto-ping","either","never","blocked","scope"]},
            "permission":[
                {"identifier":"either","commands":{"allow":["read","write"]}},
                {"identifier":"never","commands":{"allow":["other_platform"]},"platforms":[]},
                {"identifier":"blocked","commands":{"deny":["write","deny_only"]}},
                {"identifier":"scope","scope":{"allow":["entry"]}},
                {"identifier":"extra","commands":{"allow":["unselected"]}}
            ]
        }`),
	}
	files := capFS(map[string]string{"main.json": `[
        {"identifier":"active","windows":["main"],"permissions":["default","dialog:allow-open","core:window:allow-title"]},
        {"identifier":"unused","windows":["main"],"permissions":["extra","dialog:allow-save"]}]`})
	policy, err := LoadProjectCapabilities(files, "capabilities", cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"read": true, "write": true, "auto_ping": true, "finish": true, "other_platform": true,
		"off": false, "unselected": false, "deny_only": false,
		"plugin:dialog|open": true, "plugin:dialog|save": false,
		"plugin:window|title": true, "plugin:window|set_title": false,
		"plugin:__TAURI_CHANNEL__|fetch": true,
	}
	router := NewRouter()
	router.SetPolicy(policy)
	for command, keep := range want {
		if policy.RetainsCommand(command) != keep || router.Policy().RetainsCommand(command) != keep {
			t.Error(command)
		}
		if strings.HasPrefix(command, "plugin:") {
			router.Bind(command, func(context.Context, json.RawMessage) (any, error) { return nil, nil })
			if router.Has(command) != keep {
				t.Errorf("registered %s: %v", command, router.Has(command))
			}
		}
	}
	for _, cmd := range []string{"write", "other_platform", "deny_only", "unselected"} {
		if policy.AuthorizeNative("main", ownPage, "", cmd) == nil {
			t.Errorf("not authorized at runtime: %s", cmd)
		}
	}
	// Disabling pruning changes the bindings, never the runtime decision.
	cfg.Build.RemoveUnusedCommands = false
	all, err := LoadProjectCapabilities(files, "capabilities", cfg)
	if err != nil {
		t.Fatal(err)
	}
	for cmd := range want {
		if !all.RetainsCommand(cmd) {
			t.Error(cmd)
		}
		if (policy.AuthorizeNative("main", ownPage, "", cmd) == nil) != (all.AuthorizeNative("main", ownPage, "", cmd) == nil) {
			t.Errorf("changed runtime decision for %s", cmd)
		}
	}
}

func TestBuildCommandSelectionNoAppACL(t *testing.T) {
	var cfg core.Config
	cfg.Build.RemoveUnusedCommands = true
	for _, files := range []fstest.MapFS{
		{},
		capFS(map[string]string{"other.json": `{"identifier":"other","windows":["main"],"platforms":[],"permissions":["dialog:allow-open"]}`}),
	} {
		policy, err := LoadProjectCapabilities(files, "capabilities", cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !policy.RetainsCommand("own") || policy.RetainsCommand("plugin:dialog|save") || policy.RetainsCommand("plugin:dialog|open") != (len(files) > 0) {
			t.Fatalf("selection for %v: %+v", files, policy)
		}
		if policy.AuthorizeNative("main", ownPage, "", "own") != nil || policy.AuthorizeNative("main", ownPage, "", "plugin:dialog|open") == nil {
			t.Fatal("wrong decision for an app without an app manifest")
		}
	}
}
