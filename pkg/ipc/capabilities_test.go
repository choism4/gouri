package ipc

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

func capFS(files map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for name, body := range files {
		out["capabilities/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return out
}

func raws(items ...string) (out []json.RawMessage) {
	for _, i := range items {
		out = append(out, json.RawMessage(i))
	}
	return out
}

func TestCapabilityListOfTheConfiguration(t *testing.T) {
	files := capFS(map[string]string{
		"main.json":     `{"identifier":"main","windows":["main"],"permissions":["fs:allow-remove"]}`,
		"sub/more.json": `{"identifier":"more","windows":["main"],"permissions":["fs:allow-mkdir"]}`,
	})
	inline := `{"identifier":"in","windows":["main"],"permissions":["fs:allow-rename"]}`
	allowed := func(sec core.SecurityConfig, cmd string) bool {
		pol, err := LoadCapabilities(files, "capabilities", sec)
		if err != nil {
			t.Fatal(err)
		}
		return pol.AuthorizeNative("main", ownPage, "", cmd) == nil
	}
	for _, tc := range []struct {
		name                  string
		list                  []json.RawMessage
		remove, mkdir, rename bool
	}{
		{"no list", nil, true, true, false},
		{"one name", raws(`"main"`), true, false, false},
		{"name in a subfolder", raws(`"more"`), false, true, false},
		{"written in the list", raws(inline), false, false, true},
		{"both", raws(`"main"`, inline), true, false, true},
	} {
		sec := core.SecurityConfig{Capabilities: tc.list}
		if a, b, c := allowed(sec, "plugin:fs|remove"), allowed(sec, "plugin:fs|mkdir"), allowed(sec, "plugin:fs|rename"); a != tc.remove || b != tc.mkdir || c != tc.rename {
			t.Errorf("%s: remove %v mkdir %v rename %v", tc.name, a, b, c)
		}
	}
	for _, bad := range []string{`"missing"`, `null`, `7`, `{"windows":["main"],"permissions":[]}`, `{"identifier":"x","permissions":[1]}`} {
		if pol, err := LoadCapabilities(files, "capabilities", core.SecurityConfig{Capabilities: raws(bad)}); err == nil {
			t.Errorf("entry %s accepted: %+v", bad, pol)
		}
	}
	// Without a folder the list alone counts.
	pol, err := LoadCapabilities(fstest.MapFS{}, "capabilities", core.SecurityConfig{Capabilities: raws(inline)})
	if err != nil || pol.AuthorizeNative("main", ownPage, "", "plugin:fs|rename") != nil {
		t.Errorf("list without files: %v, %v", pol, err)
	}
	if pol, err := LoadCapabilities(fstest.MapFS{}, "capabilities", core.SecurityConfig{}); pol != nil || err != nil {
		t.Errorf("nothing at all: %v, %v", pol, err)
	}
}

func TestDeclaredCommandsNeedAPermission(t *testing.T) {
	sec := core.SecurityConfig{DeclaredCommands: []string{"ping", "pong_all"}}
	load := func(perms string) (*IPCPolicy, error) {
		return LoadCapabilities(capFS(map[string]string{"d.json": `{"identifier":"d","windows":["main"],"permissions":[` + perms + `]}`}), "capabilities", sec)
	}
	pol, err := load(`"allow-pong-all"`)
	if err != nil {
		t.Fatal(err)
	}
	if pol.AuthorizeNative("main", ownPage, "", "pong_all") != nil {
		t.Error("granted command refused")
	}
	if pol.AuthorizeNative("main", ownPage, "", "ping") == nil {
		t.Error("declared command allowed without a permission")
	}
	if _, err := load(`"allow-other"`); err == nil {
		t.Error("a permission for an unknown command is accepted")
	}
	pol, err = LoadCapabilities(fstest.MapFS{}, "capabilities", sec)
	if err != nil || pol == nil || pol.AuthorizeNative("main", ownPage, "", "ping") == nil {
		t.Errorf("declared commands without any capability: %v, %v", pol, err)
	}
}

func TestIgnoredCapabilityListIsReported(t *testing.T) {
	files := capFS(map[string]string{"main.json": `{"identifier":"main","windows":["main"],"permissions":[]}`})
	sec := core.SecurityConfig{Capabilities: raws(`"main"`)}
	built, err := LoadCapabilities(files, "capabilities", sec)
	if err != nil {
		t.Fatal(err)
	}
	without, _ := LoadCapabilities(files, "capabilities", core.SecurityConfig{})
	for name, tc := range map[string]struct {
		pol *IPCPolicy
		sec core.SecurityConfig
		bad bool
	}{
		"built from it":     {built, sec, false},
		"copy of it":        {built.Clone(), sec, false},
		"built without it":  {without, sec, true},
		"written by hand":   {&IPCPolicy{DefaultDeny: true}, sec, true},
		"none":              {nil, sec, true},
		"checks turned off": {AllowAll(), sec, false},
		"no list":           {without, core.SecurityConfig{}, false},
		"another command":   {built, core.SecurityConfig{Capabilities: sec.Capabilities, DeclaredCommands: []string{"x"}}, true},
	} {
		err := CheckSecurityConfig(tc.pol, tc.sec)
		if (err != nil) != tc.bad {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "LoadCapabilities") {
			t.Errorf("%s: the error does not say what to do: %v", name, err)
		}
	}
}

func TestDenyScopeCountsInEveryWindow(t *testing.T) {
	pol := policyFrom(t, map[string]string{
		"a.json": `{"identifier":"a","windows":["main"],"permissions":["fs:allow-remove",{"identifier":"fs:scope","allow":["$HOME/**"]}]}`,
		"b.json": `{"identifier":"b","windows":["other"],"permissions":[{"identifier":"fs:scope","allow":["$TEMP/**"],"deny":["$HOME/secret/**"]}]}`,
	})
	scope, err := pol.AuthorizeScoped("main", ownPage, "", "plugin:fs|remove")
	if err != nil {
		t.Fatal(err)
	}
	if len(scope.Allow) != 1 || len(scope.Deny) != 1 {
		t.Errorf("scope = %s allow, %s deny", scope.Allow, scope.Deny)
	}
}

func TestHandWrittenDenyKeepsItsWindow(t *testing.T) {
	pol := &IPCPolicy{Rules: []CapabilityRule{
		{Windows: []string{"main"}, AllowedCommands: []string{"x"}},
		{Windows: []string{"other"}, DeniedCommands: []string{"x"}},
	}}
	if err := pol.AuthorizeNative("main", ownPage, "", "x"); err != nil {
		t.Errorf("deny of another window: %v", err)
	}
}

func TestApplicationPermissionsScopesAndIsolation(t *testing.T) {
	files := capFS(map[string]string{"main.json": `{"identifier":"main","windows":["main"],"permissions":[{"identifier":"viewer","allow":["inline"]}]}`})
	security := core.SecurityConfig{AppPermissions: raws(`{
        "set":[{"identifier":"viewer","description":"Read selected entries","permissions":["pages","core:window:allow-title"]}],
        "permission":[{"identifier":"pages","commands":{"allow":["read_page"]},"scope":{"allow":["app"],"deny":["private"]}}]
    }`)}
	policy, err := LoadCapabilities(files, "capabilities", security)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := policy.AuthorizeScoped("main", ownPage, "", "read_page")
	if err != nil || sc == nil || !sameJSONList(sc.Allow, raws(`"app"`, `"inline"`)) || !sameJSONList(sc.Deny, raws(`"private"`)) {
		t.Fatalf("scope = %#v, err = %v", sc, err)
	}
	if policy.AuthorizeNative("main", ownPage, "", "plugin:window|title") != nil || policy.AuthorizeNative("main", ownPage, "", "viewer") == nil {
		t.Error("app set did not expand its members")
	}
	if err := CheckSecurityConfig(policy.Clone(), security); err != nil {
		t.Fatal(err)
	}
	security.AppPermissions[0][0] = '['
	if err := CheckSecurityConfig(policy, security); err == nil {
		t.Fatal("changed manifest went unnoticed")
	}
	second, err := LoadCapabilities(files, "capabilities", core.SecurityConfig{AppPermissions: raws(`{"permission":[{"identifier":"viewer","commands":{"allow":["other_page"]}}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	if second.AuthorizeNative("main", ownPage, "", "read_page") == nil || second.AuthorizeNative("main", ownPage, "", "other_page") != nil {
		t.Error("permissions leaked across projects")
	}
}

func TestApplicationPermissionsRequireKnownIdentifiers(t *testing.T) {
	security := core.SecurityConfig{
		AppPermissions: raws(`{"permission":[{"identifier":"actions","commands":{"allow":["read_page"]}}]}`),
	}
	pol, err := LoadCapabilities(fstest.MapFS{}, "capabilities", security)
	if err != nil || pol == nil || pol.AuthorizeNative("main", ownPage, "", "read_page") == nil {
		t.Errorf("no active capability: %v, %v", pol, err)
	}
	for _, id := range []string{"allow-read-page", "read-page", "missing"} {
		security.Capabilities = raws(`{"identifier":"main","windows":["main"],"permissions":["` + id + `"]}`)
		if _, err := LoadCapabilities(fstest.MapFS{}, "capabilities", security); err == nil || !strings.Contains(err.Error(), id) {
			t.Errorf("unknown app permission %q: %v", id, err)
		}
	}
	security.DeclaredCommands = []string{"read_page"}
	security.Capabilities = raws(`{"identifier":"main","windows":["main"],"permissions":["allow-read-page"]}`)
	pol, err = LoadCapabilities(fstest.MapFS{}, "capabilities", security)
	if err != nil || pol.AuthorizeNative("main", ownPage, "", "read_page") != nil {
		t.Errorf("generated permission + app manifest: %v, %v", pol, err)
	}
}
