package acl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIdentifierUpstreamCases(t *testing.T) {
	if maxLenIdentifier >= 255 {
		t.Fatalf("maxLenIdentifier=%d must fit in u8", maxLenIdentifier)
	}
	okCases := []string{
		"prefix:base",
		"prefix3:base",
		"preFix:base",
		"pre--fix:base--sep",
		"prefix:base--sep",
		"pre--fix:base",
		"core:default",
		"core:window:allow-set-title",
		"core:a:b:c:d",
		strings.Repeat("a", maxLenIdentifier),
	}
	for _, s := range okCases {
		if _, err := ParseIdentifier(s); err != nil {
			t.Errorf("ParseIdentifier(%q) unexpected error: %v", s, err)
		}
	}

	badCases := []struct {
		in   string
		want string
	}{
		{"tauri-plugin-prefix:base", "identifiers cannot start with tauri-plugin-"},
		{"-prefix-:-base-", "lowercase ASCII"},
		{"-prefix:base", "lowercase ASCII"},
		{"prefix-:base", "lowercase ASCII"},
		{"prefix:-base", "lowercase ASCII"},
		{"prefix:base-", "trailing hyphen"},
		{"prefix::base", "single separator '58'"},
		{":base", "lowercase ASCII"},
		{"prefix:", "prefix without a base"},
		{":prefix:base:", "lowercase ASCII"},
		{"base:", "prefix without a base"},
		{"", "identifiers cannot be empty"},
		{"💩", "lowercase ASCII"},
		{"fs_read", "lowercase ASCII"},
		{strings.Repeat("a", maxLenIdentifier+1), "cannot be longer than 116, found 117"},
	}
	for _, tc := range badCases {
		_, err := ParseIdentifier(tc.in)
		if err == nil {
			t.Errorf("ParseIdentifier(%q) expected error containing %q, got nil", tc.in, tc.want)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ParseIdentifier(%q) err=%q, want substring %q", tc.in, err.Error(), tc.want)
		}
	}

	id, err := ParseIdentifier("prefix:base")
	if err != nil {
		t.Fatal(err)
	}
	if id.GetBase() != "base" {
		t.Fatalf("GetBase=%q, want base", id.GetBase())
	}
	if p, ok := id.GetPrefix(); !ok || p != "prefix" {
		t.Fatalf("GetPrefix=(%q, %v), want (prefix, true)", p, ok)
	}
	coreID, err := ParseIdentifier("core:window:allow-set-title")
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := coreID.GetPrefix(); !ok || p != "core:window" || coreID.GetBase() != "allow-set-title" {
		t.Fatalf("coreID split=(%q, %v, %q), want (core:window, true, allow-set-title)", p, ok, coreID.GetBase())
	}
	bare, _ := ParseIdentifier("base")
	if bare.GetBase() != "base" {
		t.Fatalf("bare.GetBase=%q, want base", bare.GetBase())
	}
	if _, ok := bare.GetPrefix(); ok {
		t.Fatal("bare.GetPrefix expected false")
	}
}

func TestValueRoundTripAndSortedKeys(t *testing.T) {
	in := `{"z":1,"a":2.0,"m":{"b":true,"a":[null,-42,1.5]}}`
	var v Value
	if err := json.Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":2.0,"m":{"a":[null,-42,1.5],"b":true},"z":1}`
	if string(b) != want {
		t.Fatalf("got %s, want %s", string(b), want)
	}
	var v2 Value
	if err := json.Unmarshal(b, &v2); err != nil {
		t.Fatal(err)
	}
	if !v.Equal(v2) {
		t.Fatal("round-trip values not equal")
	}
	// Int vs Float are distinct.
	if NumberValue(NewInt(2)).Equal(NumberValue(NewFloat(2.0))) {
		t.Fatal("Int(2) must not equal Float(2.0)")
	}
}

func TestCapabilityAndPermissionEntryUpstreamCases(t *testing.T) {
	var pe PermissionEntry
	if err := json.Unmarshal([]byte(`"plugin:perm"`), &pe); err != nil {
		t.Fatal(err)
	}
	if pe.Extended || pe.Identifier.Get() != "plugin:perm" {
		t.Fatalf("unexpected PermissionEntry: %+v", pe)
	}

	var ext PermissionEntry
	if err := json.Unmarshal([]byte(`{"identifier":"plugin:perm","allow":[],"deny":null}`), &ext); err != nil {
		t.Fatal(err)
	}
	if !ext.Extended || ext.Scope.Allow == nil || len(*ext.Scope.Allow) != 0 || ext.Scope.Deny != nil {
		t.Fatalf("unexpected extended PermissionEntry: %+v", ext)
	}

	capJSON := `{"identifier":"test","description":"","local":true,"permissions":[]}`
	var cf CapabilityFile
	if err := json.Unmarshal([]byte(capJSON), &cf); err != nil || cf.Kind != CapabilityFileSingle {
		t.Fatalf("single CapabilityFile: kind=%d err=%v", cf.Kind, err)
	}
	if err := json.Unmarshal([]byte("["+capJSON+"]"), &cf); err != nil || cf.Kind != CapabilityFileList {
		t.Fatalf("list CapabilityFile: kind=%d err=%v", cf.Kind, err)
	}
	if err := json.Unmarshal([]byte(`{"capabilities":[`+capJSON+`]}`), &cf); err != nil || cf.Kind != CapabilityFileNamedList {
		t.Fatalf("named list CapabilityFile: kind=%d err=%v", cf.Kind, err)
	}

	// Default local=true when omitted.
	var c Capability
	if err := json.Unmarshal([]byte(`{"identifier":"d","permissions":[]}`), &c); err != nil {
		t.Fatal(err)
	}
	if !c.Local {
		t.Fatal("Capability.Local must default to true")
	}
	if !c.IsActive(TargetMacOS) || !c.IsActive(TargetWindows) {
		t.Fatal("nil Platforms must be active on all targets")
	}
	empty := []Target{}
	c.Platforms = &empty
	if c.IsActive(TargetMacOS) {
		t.Fatal("empty Platforms slice must be inactive on all targets")
	}

	// Remote requires urls.
	var bad Capability
	if err := json.Unmarshal([]byte(`{"identifier":"r","remote":{},"permissions":[]}`), &bad); err == nil {
		t.Fatal("expected error for remote without urls")
	}
}

func makeTestManifest(perms []string, defaultSet []string, sets map[string][]string) Manifest {
	m := Manifest{
		Permissions:    make(map[string]Permission),
		PermissionSets: make(map[string]PermissionSet),
	}
	if defaultSet != nil {
		m.DefaultPermission = &PermissionSet{
			Identifier:  "default",
			Description: "default set",
			Permissions: defaultSet,
		}
	}
	for _, p := range perms {
		m.Permissions[p] = Permission{Identifier: p}
	}
	for k, v := range sets {
		m.PermissionSets[k] = PermissionSet{Identifier: k, Description: k + " set", Permissions: v}
	}
	return m
}

func TestResolvesPermissionsFromOtherPlugins(t *testing.T) {
	aclMap := map[string]Manifest{
		"fs":     makeTestManifest([]string{"read", "write", "rm", "exist"}, []string{"read", "exist"}, nil),
		"http":   makeTestManifest([]string{"fetch", "fetch-cancel"}, nil, map[string][]string{"fetch-with-cancel": {"fetch", "fetch-cancel"}}),
		"dialog": makeTestManifest([]string{"open", "save"}, nil, map[string][]string{"extra": {"save", "fs:default", "fs:write", "http:default", "http:fetch-with-cancel"}}),
	}

	mustID := func(s string) Identifier {
		id, err := ParseIdentifier(s)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	got, err := GetPermissions(mustID("dialog:extra"), aclMap)
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]string{
		{"dialog", "save"},
		{"fs", "read"},
		{"fs", "exist"},
		{"fs", "write"},
		{"http", "fetch"},
		{"http", "fetch-cancel"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d perms, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Key != w[0] || got[i].PermissionName != w[1] {
			t.Fatalf("[%d] got (%s, %s), want (%s, %s)", i, got[i].Key, got[i].PermissionName, w[0], w[1])
		}
	}
}

func TestResolveAssignsScopeIDsFromBase(t *testing.T) {
	var perm Permission
	if err := json.Unmarshal([]byte(`{"identifier":"allow-fetch","commands":{"allow":["fetch"]},"scope":{"allow":[{"url":"https://example.com"}]}}`), &perm); err != nil {
		t.Fatal(err)
	}
	aclMap := map[string]Manifest{
		"http": {Permissions: map[string]Permission{"allow-fetch": perm}},
	}
	var c Capability
	if err := json.Unmarshal([]byte(`{"identifier":"main","windows":["main"],"permissions":["http:allow-fetch"]}`), &c); err != nil {
		t.Fatal(err)
	}
	caps := map[string]Capability{"main": c}

	r1, err := Resolve(aclMap, caps, TargetMacOS)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r1.CommandScope[1]; !ok || len(r1.CommandScope) != 1 {
		t.Fatalf("expected CommandScope key [1], got %+v", r1.CommandScope)
	}
	if got := r1.AllowedCommands["plugin:http|fetch"][0].ScopeID; got == nil || *got != 1 {
		t.Fatalf("expected scope_id=1, got %v", got)
	}

	r2, err := ResolveWithBaseScopeID(aclMap, caps, TargetMacOS, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r2.CommandScope[11]; !ok || len(r2.CommandScope) != 1 {
		t.Fatalf("expected CommandScope key [11], got %+v", r2.CommandScope)
	}
	if got := r2.AllowedCommands["plugin:http|fetch"][0].ScopeID; got == nil || *got != 11 {
		t.Fatalf("expected scope_id=11, got %v", got)
	}
}

func TestDefaultMatchersFailClosed(t *testing.T) {
	aclMap := map[string]Manifest{
		AppACLKey: {
			Permissions: map[string]Permission{
				"allow-all": {Identifier: "allow-all", Commands: Commands{Allow: []string{"secret"}}},
			},
		},
	}
	var c Capability
	if err := json.Unmarshal([]byte(`{"identifier":"c","local":true,"remote":{"urls":["https://example.com"]},"windows":["*"],"webviews":["*"],"permissions":["allow-all"]}`), &c); err != nil {
		t.Fatal(err)
	}
	r, err := Resolve(aclMap, map[string]Capability{"c": c}, TargetMacOS)
	if err != nil {
		t.Fatal(err)
	}
	if r.ResolveAccess("secret", "main", "main", Origin{}) == nil {
		t.Fatal("default real glob matcher must allow matching local access")
	}
	if r.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://example.com"}) == nil {
		t.Fatal("default real URL pattern matcher must allow matching remote access")
	}
	if r.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://example.com/any/path"}) == nil {
		t.Fatal("RemoteURLPattern must treat empty/root pathname as *")
	}
	if r.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://evil.example.org"}) != nil {
		t.Fatal("default real URL pattern matcher must refuse non-matching remote access")
	}
	// Independently verify RejectAllURLPatternCompiler fails closed even when globs match.
	rGlobOnly, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       exactGlobCompiler{},
		URLPatternCompiler: RejectAllURLPatternCompiler{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rGlobOnly.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://example.com"}) != nil {
		t.Fatal("RejectAllURLPatternCompiler must refuse remote access even when glob matches")
	}
	// Independently verify RejectAllGlobCompiler fails closed even when URLPattern matches.
	rURLOnly, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       RejectAllGlobCompiler{},
		URLPatternCompiler: exactURLCompiler{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rURLOnly.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://example.com"}) != nil {
		t.Fatal("RejectAllGlobCompiler must refuse remote access even when URL pattern matches")
	}
	// Verify unsupported regex constructs in remote URL patterns are refused at compile time.
	var badCap Capability
	if err := json.Unmarshal([]byte(`{"identifier":"bad","local":false,"remote":{"urls":["https://example.com/(\\d+)"]},"windows":["*"],"webviews":["*"],"permissions":["allow-all"]}`), &badCap); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(aclMap, map[string]Capability{"bad": badCap}, TargetMacOS); err == nil {
		t.Fatal("expected unsupported regex construct in remote URL pattern to fail closed")
	}
}

type exactGlob string

func (g exactGlob) AsStr() string       { return string(g) }
func (g exactGlob) Matches(v string) bool { return string(g) == "*" || string(g) == v }

type exactGlobCompiler struct{}

func (exactGlobCompiler) CompileGlob(p string) (GlobPattern, error) { return exactGlob(p), nil }

type exactURL string

func (u exactURL) AsStr() string    { return string(u) }
func (u exactURL) Test(v string) bool { return string(u) == v }

type exactURLCompiler struct{}

func (exactURLCompiler) CompileURLPattern(r string) (URLPatternMatcher, error) {
	return exactURL(r), nil
}

func TestDenyBeforeAllowAndOriginIsolation(t *testing.T) {
	aclMap := map[string]Manifest{
		AppACLKey: {
			Permissions: map[string]Permission{
				"allow": {Identifier: "allow", Commands: Commands{Allow: []string{"cmd"}}},
				"deny":  {Identifier: "deny", Commands: Commands{Deny: []string{"cmd"}}},
			},
		},
	}
	var localAllow, localDeny, remoteAllow Capability
	_ = json.Unmarshal([]byte(`{"identifier":"la","local":true,"windows":["main"],"permissions":["allow"]}`), &localAllow)
	_ = json.Unmarshal([]byte(`{"identifier":"ld","local":true,"windows":["other"],"permissions":["deny"]}`), &localDeny)
	_ = json.Unmarshal([]byte(`{"identifier":"ra","local":false,"remote":{"urls":["https://a.test"]},"windows":["main"],"permissions":["allow"]}`), &remoteAllow)

	r, err := ResolveWithOptions(aclMap, map[string]Capability{
		"la": localAllow, "ld": localDeny, "ra": remoteAllow,
	}, TargetMacOS, 0, ResolveOptions{GlobCompiler: exactGlobCompiler{}, URLPatternCompiler: exactURLCompiler{}})
	if err != nil {
		t.Fatal(err)
	}
	// Local deny on "other" denies local "main" too (tauri authority.rs:455).
	if r.ResolveAccess("cmd", "main", "wv", Origin{}) != nil {
		t.Fatal("local deny must block local allow regardless of window label")
	}
	// Local deny does NOT block matching remote origin.
	if r.ResolveAccess("cmd", "main", "wv", Origin{Remote: true, RemoteURL: "https://a.test"}) == nil {
		t.Fatal("local deny must not block remote origin")
	}
	// Unmatched remote origin is refused.
	if r.ResolveAccess("cmd", "main", "wv", Origin{Remote: true, RemoteURL: "https://b.test"}) != nil {
		t.Fatal("unmatched remote origin must be refused")
	}
}

func TestSchemaAndBuildHelpers(t *testing.T) {
	tmp := t.TempDir()
	desc := "Test perm"
	pf := PermissionFile{
		Default: &DefaultPermission{
			Description: &desc,
			Permissions: []string{"allow-foo"},
		},
		Permission: []Permission{{Identifier: "allow-foo", Description: &desc, Commands: Commands{Allow: []string{"foo"}}}},
	}
	if err := GeneratePermissionsSchema([]PermissionFile{pf}, tmp); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tmp, PermissionSchemasFolderName, PermissionSchemaFileName)); err != nil {
		t.Fatal(err)
	}
	if err := GenerateDocs([]PermissionFile{pf}, tmp, "sample"); err != nil {
		t.Fatal(err)
	}
	docs, err := os.ReadFile(filepath.Join(tmp, PermissionDocsFileName))
	if err != nil || !strings.Contains(string(docs), "`sample:allow-foo`") {
		t.Fatalf("unexpected docs: err=%v content=%s", err, string(docs))
	}
	m := NewManifest([]PermissionFile{pf}, json.RawMessage(`{"type":"object","definitions":{"X":{"type":"string"}}}`))
	if err := GenerateCapabilitySchema(map[string]Manifest{"sample": m}, TargetMacOS, filepath.Join(tmp, "caps")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "caps", "desktop-schema.json")); err != nil {
		t.Fatal(err)
	}
	gen, err := AutogenerateCommandPermissions(filepath.Join(tmp, "auto"), []string{"do_thing"}, "", false)
	if err != nil || len(gen.Allowed) != 1 || gen.Allowed[0] != "allow-do-thing" {
		t.Fatalf("autogenerate: %+v err=%v", gen, err)
	}
}
