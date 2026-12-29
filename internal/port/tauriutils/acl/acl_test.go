package acl

import (
	"encoding/json"
	"math"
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

	for _, field := range []string{"local", "description", "windows", "webviews"} {
		body := `{"identifier":"docs","permissions":[],"` + field + `":null}`
		if err := json.Unmarshal([]byte(body), &c); err == nil {
			t.Errorf("accepted null %s", field)
		}
	}
	if err := json.Unmarshal([]byte(`{"identifier":"docs","permissions":[],"remote":null,"platforms":null}`), &c); err != nil {
		t.Fatal(err)
	}

	// Serde matches exact keys and never treats a null element as "".
	for _, body := range []string{
		`{"Identifier":"docs","permissions":[]}`,
		`{"identifier":"docs","Permissions":[]}`,
		`{"identifier":"docs","permissions":[{"Identifier":"core:default"}]}`,
		`{"identifier":"docs","permissions":[],"remote":{"Urls":[]}}`,
		`{"identifier":"docs","permissions":[],"remote":{"urls":[null]}}`,
		`{"identifier":"docs","permissions":[],"windows":[null]}`,
		`{"identifier":"docs","permissions":[],"webviews":["main",null]}`,
	} {
		if err := json.Unmarshal([]byte(body), &c); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
	if err := json.Unmarshal([]byte(`{"identifier":"docs","permissions":[],"Local":false,"Windows":123,"Platforms":["wrong"]}`), &c); err != nil || !c.Local || len(c.Windows) != 0 || c.Platforms != nil {
		t.Errorf("expected unknown fields to be ignored, got %+v, %v", c, err)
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

	recOpts := ResolveOptions{GlobCompiler: RecordingOnlyGlobCompiler{}, URLPatternCompiler: RecordingOnlyURLPatternCompiler{}}
	r1, err := ResolveWithOptions(aclMap, caps, TargetMacOS, 0, recOpts)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r1.CommandScope[1]; !ok || len(r1.CommandScope) != 1 {
		t.Fatalf("expected CommandScope key [1], got %+v", r1.CommandScope)
	}
	if got := r1.AllowedCommands["plugin:http|fetch"][0].ScopeID; got == nil || *got != 1 {
		t.Fatalf("expected scope_id=1, got %v", got)
	}

	r2, err := ResolveWithOptions(aclMap, caps, TargetMacOS, 10, recOpts)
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
	if !r.IsOperational() {
		t.Fatal("default real matcher Resolved must report IsOperational() == true")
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
	// Independently verify RejectAllURLPatternCompiler returns an explicit error even when globs match.
	if _, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       exactGlobCompiler{},
		URLPatternCompiler: RejectAllURLPatternCompiler{},
	}); err == nil {
		t.Fatal("RejectAllURLPatternCompiler must return an explicit error")
	}
	// Independently verify RejectAllGlobCompiler returns an explicit error even when URLPattern matches.
	if _, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       RejectAllGlobCompiler{},
		URLPatternCompiler: exactURLCompiler{},
	}); err == nil {
		t.Fatal("RejectAllGlobCompiler must return an explicit error")
	}
	// RecordingOnly compilers preserve pattern strings and refuse every operational match.
	rRec, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       RecordingOnlyGlobCompiler{},
		URLPatternCompiler: RecordingOnlyURLPatternCompiler{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rRec.IsOperational() {
		t.Fatal("RecordingOnly Resolved must report IsOperational() == false")
	}
	if rRec.ResolveAccess("secret", "main", "main", Origin{}) != nil {
		t.Fatal("RecordingOnlyGlobCompiler must refuse local access")
	}
	if rRec.ResolveAccess("secret", "main", "main", Origin{Remote: true, RemoteURL: "https://example.com"}) != nil {
		t.Fatal("RecordingOnlyURLPatternCompiler must refuse remote access")
	}
	// Pointer forms of RecordingOnly compilers must also be refused.
	rRecPtr, err := ResolveWithOptions(aclMap, map[string]Capability{"c": c}, TargetMacOS, 0, ResolveOptions{
		GlobCompiler:       &RecordingOnlyGlobCompiler{},
		URLPatternCompiler: &RecordingOnlyURLPatternCompiler{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rRecPtr.IsOperational() || rRecPtr.ResolveAccess("secret", "main", "main", Origin{}) != nil {
		t.Fatal("pointer RecordingOnly compilers must be non-operational and refuse access")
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
	permSchemaBytes, err := os.ReadFile(filepath.Join(tmp, PermissionSchemasFolderName, PermissionSchemaFileName))
	if err != nil {
		t.Fatal(err)
	}
	var permSchema map[string]any
	if err := json.Unmarshal(permSchemaBytes, &permSchema); err != nil {
		t.Fatal(err)
	}
	if permSchema["title"] != "PermissionFile" || permSchema["type"] != "object" || permSchema["properties"] == nil {
		t.Fatalf("incomplete permission schema root: %v", permSchema["title"])
	}
	pdefs, _ := permSchema["definitions"].(map[string]any)
	for _, k := range []string{"Commands", "DefaultPermission", "Number", "Permission", "PermissionKind", "PermissionSet", "Scopes", "Target", "Value"} {
		if _, ok := pdefs[k]; !ok {
			t.Fatalf("permission schema missing definition %s", k)
		}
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
	capSchemaBytes, err := os.ReadFile(filepath.Join(tmp, "caps", "desktop-schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var capSchema map[string]any
	if err := json.Unmarshal(capSchemaBytes, &capSchema); err != nil {
		t.Fatal(err)
	}
	if capSchema["title"] != "CapabilityFile" || capSchema["anyOf"] == nil {
		t.Fatalf("incomplete capability schema root: %v", capSchema["title"])
	}
	cdefs, _ := capSchema["definitions"].(map[string]any)
	for _, k := range []string{"Capability", "CapabilityRemote", "Identifier", "Number", "PermissionEntry", "Target", "Value", "X"} {
		if _, ok := cdefs[k]; !ok {
			t.Fatalf("capability schema missing definition %s", k)
		}
	}
	// Verify PermissionEntry was not double-extended (no null properties, fallback identifier kept).
	pe, _ := cdefs["PermissionEntry"].(map[string]any)
	peAnyOf, _ := pe["anyOf"].([]any)
	extEntry, _ := peAnyOf[len(peAnyOf)-1].(map[string]any)
	allOf, _ := extEntry["allOf"].([]any)
	if len(allOf) != 2 {
		t.Fatalf("expected 2 allOf clauses (scoped plugin + fallback), got %d", len(allOf))
	}
	clause0, _ := allOf[0].(map[string]any)
	props0, ok := clause0["properties"].(map[string]any)
	if !ok || props0["identifier"] == nil {
		t.Fatalf("scoped plugin clause properties missing or null: %#v", clause0["properties"])
	}
	then0, _ := clause0["then"].(map[string]any)
	thenProps, _ := then0["properties"].(map[string]any)
	for _, field := range []string{"allow", "deny"} {
		fSchema, ok := thenProps[field].(map[string]any)
		if !ok || fSchema["items"] == nil {
			t.Fatalf("scoped plugin %s schema missing items: %#v", field, thenProps[field])
		}
		if _, hasType := fSchema["type"]; hasType {
			t.Fatalf("scoped plugin %s schema must not add type constraint (Rust emits items only so null is allowed): %#v", field, fSchema)
		}
	}
	fallbackClause, _ := allOf[1].(map[string]any)
	fbProps, ok := fallbackClause["properties"].(map[string]any)
	if !ok || fbProps["identifier"] == nil {
		t.Fatalf("fallback clause missing identifier property: %#v", fallbackClause["properties"])
	}
	// Empty manifest list produces Identifier.oneOf == [] (not null).
	emptyDir := filepath.Join(tmp, "caps-empty")
	if err := GenerateCapabilitySchema(map[string]Manifest{}, TargetMacOS, emptyDir); err != nil {
		t.Fatal(err)
	}
	emptyBytes, err := os.ReadFile(filepath.Join(emptyDir, "desktop-schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var emptySchema map[string]any
	if err := json.Unmarshal(emptyBytes, &emptySchema); err != nil {
		t.Fatal(err)
	}
	emptyID := emptySchema["definitions"].(map[string]any)["Identifier"].(map[string]any)
	oneOf, ok := emptyID["oneOf"].([]any)
	if !ok || oneOf == nil || len(oneOf) != 0 {
		t.Fatalf("expected empty non-nil Identifier.oneOf [], got %#v", emptyID["oneOf"])
	}
	gen, err := AutogenerateCommandPermissions(filepath.Join(tmp, "auto"), []string{"do_thing"}, "", false)
	if err != nil || len(gen.Allowed) != 1 || gen.Allowed[0] != "allow-do-thing" {
		t.Fatalf("autogenerate: %+v err=%v", gen, err)
	}
}

func TestPR171ReviewFixes(t *testing.T) {
	// 1. AllowedCommands round-trips as a sorted JSON array matching Rust.
	tmp := t.TempDir()
	ac := AllowedCommands{
		Commands:  map[string]struct{}{"b": {}, "a": {}, "c": {}},
		HasAppACL: true,
	}
	data, err := json.Marshal(ac)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"commands":["a","b","c"],"has_app_acl":true}`
	if string(data) != want {
		t.Fatalf("AllowedCommands JSON=%s, want %s", string(data), want)
	}
	if err := os.WriteFile(filepath.Join(tmp, AllowedCommandsFileName), []byte(`{"commands":["z","x"],"has_app_acl":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ReadAllowedCommands(tmp)
	if got == nil || len(got.Commands) != 2 || got.HasAppACL {
		t.Fatalf("ReadAllowedCommands=%+v", got)
	}
	if _, ok := got.Commands["x"]; !ok {
		t.Fatalf("missing command x: %+v", got)
	}
	// Missing or null required fields in AllowedCommands must fail.
	for _, bad := range []string{`{}`, `{"commands":null,"has_app_acl":true}`, `{"commands":["a"],"has_app_acl":null}`, `{"commands":["a"]}`, `{"has_app_acl":false}`} {
		var dst AllowedCommands
		if err := json.Unmarshal([]byte(bad), &dst); err == nil {
			t.Fatalf("expected error for AllowedCommands input %s", bad)
		}
	}

	// 2. Target accepts only exact Rust spellings.
	for _, valid := range []string{`"macOS"`, `"windows"`, `"linux"`, `"android"`, `"iOS"`} {
		var tgt Target
		if err := json.Unmarshal([]byte(valid), &tgt); err != nil {
			t.Fatalf("valid target %s rejected: %v", valid, err)
		}
	}
	for _, bad := range []string{`"macos"`, `"win32"`, `"ios"`, `"unknown"`, `123`} {
		var tgt Target
		if err := json.Unmarshal([]byte(bad), &tgt); err == nil {
			t.Fatalf("invalid target %s accepted as %q", bad, tgt)
		}
	}

	// 3. Value serde_json formatting (floats, negative zero, unescaped HTML).
	// Call MarshalJSON directly (and Encoder with SetEscapeHTML(false)) because
	// Go's encoding/json.Marshal re-escapes '<', '>', '&' after MarshalJSON returns.
	negZero := math.Copysign(0, -1)
	for _, tc := range []struct {
		v    Value
		want string
	}{
		{NumberValue(NewFloat(1000000.0)), "1000000.0"},
		{NumberValue(NewFloat(1e-7)), "1e-7"},
		{NumberValue(NewFloat(negZero)), "-0.0"},
		{StringValue("a<b"), `"a<b"`},
	} {
		b, err := tc.v.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != tc.want {
			t.Fatalf("Value.MarshalJSON()=%s, want %s", string(b), tc.want)
		}
		var sb strings.Builder
		enc := json.NewEncoder(&sb)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(tc.v); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSuffix(sb.String(), "\n"); got != tc.want {
			t.Fatalf("Value Encode(SetEscapeHTML(false))=%s, want %s", got, tc.want)
		}
	}
	// Parsing "-0" preserves negative zero sign.
	var negZeroVal Value
	if err := json.Unmarshal([]byte("-0"), &negZeroVal); err != nil {
		t.Fatal(err)
	}
	if b, err := negZeroVal.MarshalJSON(); err != nil || string(b) != "-0.0" {
		t.Fatalf("parsed -0 marshaled as %q (err=%v), want -0.0", string(b), err)
	}

	// 4. ParseCapabilityFileFromStr tries JSON then falls back to TOML.
	cf, err := ParseCapabilityFileFromStr(`{"identifier":"c1","permissions":[]}`, nil)
	if err != nil || cf.Kind != CapabilityFileSingle || cf.Capability.Identifier != "c1" {
		t.Fatalf("ParseCapabilityFileFromStr JSON failed: %+v err=%v", cf, err)
	}
	if _, err := ParseCapabilityFileFromStr("not json", nil); err == nil {
		t.Fatal("expected TOML fallback error when parser is nil")
	}

	// 5. DefinePermissions resolves relative paths to absolute paths.
	permFile := filepath.Join(tmp, "perm.json")
	if err := os.WriteFile(permFile, []byte(`{"permission":[{"identifier":"allow-x","commands":{"allow":["x"]}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(tmp)
	rel := filepath.Base(permFile)
	outDir := filepath.Join(tmp, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	finder := staticFinder{paths: []string{rel}}
	if _, err := DefinePermissions(rel, "pkg", outDir, finder, nil, nil); err != nil {
		t.Fatal(err)
	}
	listBytes, err := os.ReadFile(filepath.Join(outDir, "pkg-permission-files"))
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	if err := json.Unmarshal(listBytes, &listed); err != nil || len(listed) != 1 {
		t.Fatalf("listed=%v err=%v", listed, err)
	}
	if !filepath.IsAbs(listed[0]) {
		t.Fatalf("expected absolute path when outside outDir, got %q", listed[0])
	}
	// In-tree filename beginning with ".." stays relative.
	dotDotName := filepath.Join(outDir, "..perm.json")
	if err := os.WriteFile(dotDotName, []byte(`{"permission":[{"identifier":"allow-y","commands":{"allow":["y"]}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DefinePermissions(dotDotName, "pkg2", outDir, staticFinder{paths: []string{dotDotName}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	list2Bytes, err := os.ReadFile(filepath.Join(outDir, "pkg2-permission-files"))
	if err != nil {
		t.Fatal(err)
	}
	var listed2 []string
	if err := json.Unmarshal(list2Bytes, &listed2); err != nil || len(listed2) != 1 || listed2[0] != "..perm.json" {
		t.Fatalf("expected relative ..perm.json, got %v err=%v", listed2, err)
	}
	// Missing path failing canonicalization is skipped (matching build.rs:78 flat_map).
	missingPath := filepath.Join(tmp, "does-not-exist.json")
	if gotSkip, err := DefinePermissions(missingPath, "pkg3", outDir, staticFinder{paths: []string{missingPath}}, nil, nil); err != nil || len(gotSkip) != 0 {
		t.Fatalf("expected missing path skipped without error, got %+v err=%v", gotSkip, err)
	}
}

type staticFinder struct{ paths []string }

func (f staticFinder) GlobPaths(string) ([]string, error) { return f.paths, nil }
