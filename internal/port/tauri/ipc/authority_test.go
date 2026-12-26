// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/ipc/authority.rs (tests).
package ipc

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

func TestAuthorityRecording(t *testing.T) {
	var fixture struct {
		Manifest                    map[string]acl.Manifest
		Commands, Labels, Addresses []string
		Groups                      []struct {
			Caps   map[string]acl.Capability
			Scopes map[uint64]acl.ResolvedScope
			Global map[string]acl.ResolvedScope
			Rows   [][5]json.RawMessage
		}
	}
	b, err := os.ReadFile("testdata/oracle/answers.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Groups) != 80 {
		t.Fatal("incomplete recording")
	}
	var allowed, denied int
	for n, g := range fixture.Groups {
		r, err := acl.Resolve(fixture.Manifest, g.Caps, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		a, err := NewRuntimeAuthority(fixture.Manifest, r, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Rows) != 200 {
			t.Fatal("missing queries")
		}
		check := func(got, want any) {
			t.Helper()
			x, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			y, e := json.Marshal(want)
			if e != nil {
				t.Fatal(e)
			}
			if string(x) != string(y) {
				t.Fatalf("group %d got %s want %s", n, x, y)
			}
		}
		check(a.rules.CommandScope, g.Scopes)
		check(a.rules.GlobalScope, g.Global)
		for _, row := range g.Rows {
			var idx [4]int
			for i := range idx {
				if err := json.Unmarshal(row[i], &idx[i]); err != nil {
					t.Fatal(err)
				}
			}
			raw := fixture.Addresses[idx[3]]
			o := RemoteOrigin(raw)
			if raw == "local" {
				o = LocalOrigin()
			}
			entries := a.ResolveAccess(fixture.Commands[idx[0]], fixture.Labels[idx[1]], fixture.Labels[idx[2]], o)
			var ids []*uint64
			for _, e := range entries {
				ids = append(ids, e.ScopeID)
			}
			if entries != nil {
				allowed++
			} else {
				denied++
			}
			t.Helper()
			got, _ := json.Marshal(ids)
			if string(got) != string(row[4]) {
				t.Fatalf("group %d query %v origin %s got %s want %s", n, idx, o, got, row[4])
			}
		}
	}
	if allowed == 0 || denied == 0 {
		t.Fatal("missing decision kind")
	}
	t.Logf("%d grants, %d refusals", allowed, denied)
}

func testAuthority(t *testing.T, m map[string]acl.Manifest, r *acl.Resolved) *RuntimeAuthority {
	t.Helper()
	a, e := NewRuntimeAuthority(m, r, acl.TargetLinux)
	if e != nil {
		t.Fatal(e)
	}
	return a
}
func remoteContext(t *testing.T, s string) acl.ExecutionContext {
	t.Helper()
	p, e := acl.ParseRemoteURLPattern(s, nil)
	if e != nil {
		t.Fatal(e)
	}
	return acl.RemoteContext(p)
}
func glob(t *testing.T, s string) acl.GlobPattern {
	t.Helper()
	p, e := (acl.DefaultGlobCompiler{}).CompileGlob(s)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func TestAuthorityOrigins(t *testing.T) {
	for _, tc := range []struct {
		pattern, raw, w, v string
		ok                 bool
	}{
		{"", "", "main-something", "x", true}, {"", "", "x", "other-a", true}, {"", "", "x", "x", false},
		{"http://tauri.localhost", "http://tauri.localhost", "main-1", "x", true},
		{"http://tauri.*", "http://tauri.localhost", "x", "other-2", true},
		{"http://tauri.*", "https://tauri.localhost", "main-1", "x", false},
		{"http://tauri.*", "", "main-1", "x", false}, {"", "http://localhost", "main-1", "x", false},
	} {
		c := acl.LocalContext()
		if tc.pattern != "" {
			c = remoteContext(t, tc.pattern)
		}
		o := LocalOrigin()
		if tc.raw != "" {
			o = RemoteOrigin(tc.raw)
		}
		entry := acl.ResolvedCommand{Context: c, Windows: []acl.GlobPattern{glob(t, "main-*")}, Webviews: []acl.GlobPattern{glob(t, "other-*")}}
		a := testAuthority(t, nil, &acl.Resolved{AllowedCommands: map[string][]acl.ResolvedCommand{"my-command": {entry}}})
		if (a.ResolveAccess("my-command", tc.w, tc.v, o) != nil) != tc.ok {
			t.Fatal(tc)
		}
	}
	a := testAuthority(t, nil, &acl.Resolved{HasAppACL: true})
	a.AllowCommand("x", acl.LocalContext())
	if !a.HasAppManifest() || a.ResolveAccess("x", "", "", Origin{}) != nil {
		t.Fatal("implicit local")
	}
	for _, s := range []string{"", "null", "data:text/plain,x", "file:///tmp", "custom://example.org", "custom://example.org/a", "tauri://localhost", "https://", "blob:https://example.org/id"} {
		if RemoteOrigin(s) != (Origin{}) {
			t.Fatal(s)
		}
	}
}
func TestDeniedOnOrigin(t *testing.T) {
	const cmd = "plugin:myplugin|my-command"
	remote := remoteContext(t, "http://localhost:8080")
	for _, localDeny := range []bool{true, false} {
		d := acl.ResolvedCommand{Context: remote, ReferencedBy: acl.ResolvedCommandReference{Capability: "remotecap", Permission: "deny-command"}, Windows: []acl.GlobPattern{glob(t, "never")}}
		if localDeny {
			d.Context = acl.LocalContext()
			d.ReferencedBy.Capability = "localcap"
		}
		grant := acl.ResolvedCommand{Windows: []acl.GlobPattern{glob(t, "*")}, Context: acl.LocalContext()}
		grant2 := grant
		grant2.Context = remote
		a := testAuthority(t, nil, &acl.Resolved{AllowedCommands: map[string][]acl.ResolvedCommand{cmd: {grant, grant2}}, DeniedCommands: map[string][]acl.ResolvedCommand{cmd: {d}}})
		for _, o := range []Origin{LocalOrigin(), RemoteOrigin("http://localhost:8080")} {
			msg := a.ResolveAccessMessage("myplugin", "my-command", "main", "main", o)
			deny := o.local == localDeny
			if (a.ResolveAccess(cmd, "main", "main", o) == nil) != deny {
				t.Fatal(o)
			}
			want := "allowed"
			if deny {
				want = "myplugin.my-command explicitly denied on origin " + o.String() + "\n\nreferenced by: capability: " + d.ReferencedBy.Capability + ", permission: deny-command"
			}
			if msg != want {
				t.Fatal(msg)
			}
		}
	}
}
func TestAccessMessage(t *testing.T) {
	set := acl.PermissionSet{Identifier: "set", Permissions: []string{"allow-command"}}
	m := acl.Manifest{Permissions: map[string]acl.Permission{"allow-command": {Identifier: "allow-command", Commands: acl.Commands{Allow: []string{"read"}}}}, PermissionSets: map[string]acl.PermissionSet{"set": set}, DefaultPermission: &acl.PermissionSet{Identifier: "default", Permissions: []string{"set"}}}
	c := acl.ResolvedCommand{Context: acl.LocalContext(), Windows: []acl.GlobPattern{glob(t, "main-*")}, ReferencedBy: acl.ResolvedCommandReference{Capability: "maincap", Permission: "allow-command"}}
	a := testAuthority(t, map[string]acl.Manifest{"myplugin": m, "core:demo": m}, &acl.Resolved{AllowedCommands: map[string][]acl.ResolvedCommand{"plugin:myplugin|my-command-window": {c}}})
	for _, v := range [][3]string{
		{"unknown-plugin", "my-command-window", "unknown-plugin.my-command-window not allowed. Plugin not found"},
		{"myplugin", "unknown-command", "myplugin.unknown-command not allowed. Command not found"},
		{"myplugin", "my-command-window", "myplugin.my-command-window not allowed on window \"other-window\", webview \"any-webview\", URL: local\n\nallowed on: [windows: \"main-*\", URL: local]\n\nreferenced by: capability: maincap, permission: allow-command"},
		{"demo", "read", "demo.read not allowed. Permissions associated with this command: core:demo:allow-command, core:demo:default, core:demo:set"},
	} {
		if got := a.ResolveAccessMessage(v[0], v[1], "other-window", "any-webview", LocalOrigin()); got != v[2] {
			t.Fatalf("%q", got)
		}
	}
}

type builtCapability acl.CapabilityFile

func (c builtCapability) Build() (acl.CapabilityFile, error) { return acl.CapabilityFile(c), nil }

// The fixture contains only primitive integers and strings.
func decodePrimitive[T int | string](v acl.Value) (value T, err error) {
	b, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(b, &value)
	}
	return
}

func TestAddCapabilityAssignsFreshScopeIDs(t *testing.T) {
	m := map[string]acl.Manifest{"demo": {Permissions: map[string]acl.Permission{
		"read": {Identifier: "read", Commands: acl.Commands{Allow: []string{"read"}}}, "global": {Identifier: "global"}, "deny": {Identifier: "deny", Commands: acl.Commands{Deny: []string{"read"}}},
	}}}
	// An existing remote deny must survive when a local deny is appended.
	remote := remoteContext(t, "https://example.org")
	a := testAuthority(t, m, &acl.Resolved{DeniedCommands: map[string][]acl.ResolvedCommand{"plugin:demo|read": {{Context: remote}}}})
	add := func(id int, permission string) {
		var cap acl.Capability
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"identifier":"cap-%d","windows":["main"],"permissions":[{"identifier":"demo:%s","allow":[%d],"deny":[3]}]}`, id, permission, id)), &cap); err != nil {
			t.Fatal(err)
		}
		if err := a.AddCapability(builtCapability{Kind: acl.CapabilityFileSingle, Capability: cap}); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "read")
	resolve := func() []acl.ResolvedCommand { return a.ResolveAccess("plugin:demo|read", "main", "x", LocalOrigin()) }
	first := resolve()
	if len(first) != 1 || *first[0].ScopeID != 1 {
		t.Fatal(first)
	}
	s, err := ResolveCommandScope[int](a, first, decodePrimitive[int])
	if err != nil {
		t.Fatal(err)
	}
	*first[0].ScopeID = 999
	first[0].Windows[0] = glob(t, "never")
	if _, err := ResolveCommandScope[int](a, first, decodePrimitive[int]); err == nil {
		t.Fatal("missing scope")
	}
	add(2, "read")
	add(3, "read")
	entries := resolve()
	if len(entries) != 3 || *entries[2].ScopeID != 3 {
		t.Fatal(entries)
	}
	both, err := ResolveCommandScope[int](a, entries, decodePrimitive[int])
	if err != nil || len(both.Allows()) != 3 || len(both.Denies()) != 3 || both.Allows()[0] != s.Allows()[0] {
		t.Fatal(err)
	}
	eq := func(p *int, v int) bool { return *p == v }
	if Matches(both, 3, eq) || Matches(both, 4, eq) || !Matches(both, 2, eq) || !Matches(CommandScope[int]{}, 4, eq) {
		t.Fatal("scope rules")
	}
	if _, err := ResolveCommandScope[string](a, entries, decodePrimitive[string]); err == nil || !strings.Contains(err.Error(), "error deserializing scope:") {
		t.Fatal(err)
	}
	plugin := "demo"
	add(4, "global")
	g, err := ResolveGlobalScope[int](a, &plugin, decodePrimitive[int])
	if err != nil || len(g.Allows()) != 1 {
		t.Fatal(err)
	}
	other, _ := ResolveGlobalScope[int](a, nil, decodePrimitive[int])
	if !slices.Equal(g.Allows(), other.Allows()) {
		t.Fatal("cache must be by type")
	}
	add(5, "global")
	next, _ := ResolveGlobalScope[int](a, &plugin, decodePrimitive[int])
	if len(next.Allows()) != 2 || len(g.Allows()) != 1 {
		t.Fatal("stale global scope")
	}
	add(6, "deny")
	if !a.isDenied("plugin:demo|read", RemoteOrigin("https://example.org")) {
		t.Fatal("replaced earlier denial")
	}
	if resolve() != nil {
		t.Fatal("late denial")
	}
}

func TestCacheRetryAndCopies(t *testing.T) {
	id := uint64(1)
	raw := acl.ResolvedScope{Allow: []acl.Value{acl.MapValue(map[string]acl.Value{"k": acl.ListValue([]acl.Value{acl.StringValue("original")})})}}
	a := testAuthority(t, nil, &acl.Resolved{CommandScope: map[uint64]acl.ResolvedScope{id: raw}})
	raw.Allow[0].Map["k"].List[0] = acl.StringValue("changed")
	entries := []acl.ResolvedCommand{{ScopeID: &id}}
	calls := 0
	decode := func(v acl.Value) (string, error) {
		calls++
		if calls == 1 {
			v.Map["k"].List[0] = acl.NullValue()
			return "", fmt.Errorf("try again")
		}
		return v.Map["k"].List[0].String, nil
	}
	if _, e := ResolveCommandScope(a, entries, decode); e == nil || e.Error() != "error deserializing scope: try again" {
		t.Fatal(e)
	}
	for range 2 {
		s, e := ResolveCommandScope(a, entries, decode)
		if e != nil || *s.Allows()[0] != "original" {
			t.Fatal(e, s)
		}
		s.Allows()[0] = nil
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestScopeRequiresDecoder(t *testing.T) {
	type rule struct {
		Path string `json:"path"`
	}
	id := uint64(1)
	entries := []acl.ResolvedCommand{{ScopeID: &id}}
	for _, raw := range []acl.ResolvedScope{
		{Allow: []acl.Value{acl.NullValue()}},
		{Allow: []acl.Value{acl.MapValue(map[string]acl.Value{})}},
		{Allow: []acl.Value{acl.MapValue(map[string]acl.Value{"PATH": acl.StringValue("/data")})}},
		{Allow: []acl.Value{acl.MapValue(map[string]acl.Value{"path": acl.StringValue("/data")})}, Deny: []acl.Value{acl.MapValue(map[string]acl.Value{"pth": acl.StringValue("/data/secret")})}},
		{Deny: []acl.Value{acl.NullValue()}},
	} {
		a := testAuthority(t, nil, &acl.Resolved{CommandScope: map[uint64]acl.ResolvedScope{id: raw}, GlobalScope: map[string]acl.ResolvedScope{acl.AppACLKey: raw}})
		check := func() {
			if _, err := ResolveCommandScope[rule](a, entries, nil); err != errMissingDecoder {
				t.Fatalf("command without decoder: %v", err)
			}
			if _, err := ResolveGlobalScope[rule](a, nil, nil); err != errMissingDecoder {
				t.Fatalf("global without decoder: %v", err)
			}
		}
		check()
		// Warm both type caches. Cache hits cannot substitute for a supplied decoder.
		decode := func(acl.Value) (rule, error) { return rule{Path: "/fixture"}, nil }
		if _, err := ResolveCommandScope(a, entries, decode); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveGlobalScope(a, nil, decode); err != nil {
			t.Fatal(err)
		}
		check()
	}
}

// What applies to a command is looked up once, and again after each change of the rules.
func TestHostEntriesAreKept(t *testing.T) {
	all, _ := acl.DefaultGlobCompiler{}.CompileGlob("*")
	rules := func(allowed string) *RuntimeAuthority {
		a, err := NewRuntimeAuthority(nil, &acl.Resolved{AllowedCommands: map[string][]acl.ResolvedCommand{
			allowed: {{Context: acl.LocalContext(), Windows: []acl.GlobPattern{all}}},
		}}, acl.TargetLinux)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	asked := 0
	like := func(a *RuntimeAuthority) *RuntimeAuthority {
		a.ReadLikeHost(func(entry, cmd string) bool { asked++; return strings.HasPrefix(cmd, entry) }, nil, false)
		return a
	}
	a := like(rules("read"))
	may := func(cmd string) bool { return a.ResolveAccess(cmd, "main", "main", LocalOrigin()) != nil }
	for range 3 {
		if !may("read_file") || may("write_file") {
			t.Fatal("the rules are not those of the host")
		}
	}
	if asked != 2 {
		t.Errorf("the rules were read %d times for two commands", asked)
	}
	a.AllowCommand("write", acl.LocalContext())
	if !may("write_file") {
		t.Error("a new rule has no effect")
	}
	a.Replace(like(rules("write")))
	if may("read_file") || !may("write_file") {
		t.Error("the old rules are still there")
	}
	for i := range 3000 {
		may(strconv.Itoa(i))
	}
	if n := len(a.covered.found[0]); n > 1024 {
		t.Errorf("%d names are kept", n)
	}
}
