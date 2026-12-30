package ipc

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func sourceConfig() core.Config {
	var c core.Config
	c.App.TauriWindowDefaults = true
	c.Build.TauriCrateVersion = "2.12.7"
	c.Build.TauriFeatures = &core.TauriFeatures{}
	return c
}

func TestSourceCapabilitySelection(t *testing.T) {
	const version = `{"identifier":"library","windows":["main"],"permissions":["core:app:allow-version"]}`
	const name = `{"identifier":"library","windows":["main"],"permissions":["core:app:allow-name"]}`
	const unused = `{"identifier":"unused","permissions":["core:app:deny-misspelled"]}`
	const ref = `"library"`
	for _, tc := range []struct {
		name     string
		files    map[string]string
		selected []json.RawMessage
		want     string
	}{
		{"referenced", map[string]string{"one.json": "[" + version + "," + unused + "]"}, raws(ref), "version"},
		{"inline replaces reference", map[string]string{"lib.json": version}, raws(ref, name), "name"},
		{"reference replaces inline", map[string]string{"lib.json": version}, raws(name, ref), "version"},
		{"last inline", nil, raws(version, name), "name"},
		{"ignore replaced permissions", nil, raws(unused, strings.ReplaceAll(name, "library", "unused")), "name"},
		{"whitespace", map[string]string{"lib.json": strings.ReplaceAll(version, "library", " library ")}, raws(`" library "`), "version"},
		{"named list", map[string]string{"lib.json": `{"capabilities":[` + name + `]}`}, nil, "name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := sourceConfig()
			cfg.Build.RemoveUnusedCommands = true
			cfg.App.Security.Capabilities = tc.selected
			p, err := LoadProjectCapabilities(capFS(tc.files), "capabilities", cfg)
			if err != nil {
				t.Fatal(err)
			}
			if p == nil || len(p.Rules) != 1 || !slices.Equal(p.Rules[0].AllowedCommands, []string{"plugin:app|" + tc.want}) {
				t.Fatalf("selected %+v", p)
			}
			for _, cmd := range []string{"name", "version"} {
				if p.RetainsCommand("plugin:app|"+cmd) != (cmd == tc.want) {
					t.Errorf("unexpected selection for %s", cmd)
				}
			}
		})
	}
}

func TestSourceCapabilityFileErrors(t *testing.T) {
	const cap = `{"identifier":"s","permissions":["core:default"]}`
	for _, tc := range []struct {
		name, content string
		refs          []json.RawMessage
		want          string
	}{
		{"duplicate reference", cap, raws(`"s"`, `"s"`), "not found"},
		{"missing reference", cap, raws(`"unknown"`), "unknown"},
		{"duplicate file entry", "[" + cap + "," + cap + "]", nil, "already exists"},
		{"missing id", `{"permissions":[]}`, nil, "identifier"},
		{"missing permissions", `{"identifier":"s"}`, nil, "permissions"},
		{"missing URLs", `{"identifier":"s","remote":{},"permissions":[]}`, nil, "urls"},
		{"null local", `{"identifier":"s","local":null,"permissions":[]}`, nil, "local"},
		{"null labels", `{"identifier":"s","windows":null,"permissions":[]}`, nil, "windows"},
		{"wrong platform case", `{"identifier":"s","platforms":["macos"],"permissions":[]}`, nil, "macos"},
		{"bad unused file", `{"identifier":"s","platforms":["IOS"],"permissions":[]}`, raws(cap), "IOS"},
		{"unknown command permission", `{"identifier":"s","permissions":["core:app:allow-versiom"]}`, nil, "allow-versiom"},
		{"bad remote URL", `{"identifier":"s","remote":{"urls":["not a url"]},"permissions":["core:default"]}`, nil, "not a url"},
		{"bad window glob", `{"identifier":"s","windows":["[oops"],"permissions":["core:default"]}`, nil, "[oops"},
		{"bad webview glob", `{"identifier":"s","webviews":["[oops"],"permissions":["core:app:deny-name"]}`, nil, "[oops"},
		{"missing app manifest", `{"identifier":"s","permissions":["allow-save"]}`, nil, "allow-save"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := sourceConfig()
			c.App.Security.Capabilities = tc.refs
			_, err := LoadProjectCapabilities(capFS(map[string]string{"one.json": tc.content}), "capabilities", c)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSourceCapabilityDuplicatesAcrossFiles(t *testing.T) {
	files := capFS(map[string]string{"one.json": `{"identifier":"s","permissions":[]}`, "sub/two.toml": "identifier='s'\npermissions=[]\n"})
	_, err := LoadProjectCapabilities(files, "capabilities", sourceConfig())
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v", err)
	}
}

func TestSourceBuildValidationOrder(t *testing.T) {
	const file = `{"identifier":"unused","permissions":["core:app:allow-typo"]}`
	const other = `{"identifier":"other","permissions":["core:app:allow-typo"],"platforms":["windows"]}`
	const selected = `{"identifier":"selected","permissions":["core:app:allow-name"]}`
	for _, tc := range []struct {
		build, os, content string
		valid              bool
	}{
		{"2.0.0", "linux", file, false},
		{"2.6.3", "linux", file, false},
		{"2.6.3", "linux", other, true},
		{"2.6.3", "windows", other, false},
		{"2.7.0", "windows", other, true},
		{"2.7.6", "linux", file, true},
	} {
		t.Run(tc.build+"-"+tc.os, func(t *testing.T) {
			c := sourceConfig()
			c.Build.TauriACL = &core.TauriACL{BuildVersion: tc.build}
			c.App.Security.Capabilities = raws(selected)
			_, err := LoadProjectCapabilitiesForTarget(capFS(map[string]string{"a.json": tc.content}), "capabilities", c, tc.os, "amd64")
			if (err == nil) != tc.valid {
				t.Errorf("accepted=%v want %v, err %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestSourceCapabilityContextValidation(t *testing.T) {
	for _, tc := range []struct {
		content string
		valid   bool
	}{
		{`{"identifier":"a","permissions":[],"remote":{"urls":["bad"]}}`, true},
		{`{"identifier":"a","permissions":["core:default"],"local":false,"remote":{"urls":[""]}}`, false},
		{`{"identifier":"a","permissions":["core:default"],"remote":{"urls":["*"]}}`, false},
		{`{"identifier":"a","permissions":["core:default"],"remote":{"urls":["http://localhost:*","https://*.example.org/*","tauri://localhost"]}}`, true},
		{`{"identifier":"a","permissions":["core:default"],"local":false,"windows":["["]}`, true},
		{`{"identifier":"a","permissions":["core:default"],"local":false,"windows":["["],"remote":{"urls":[]}}`, true},
		{`{"identifier":"a","permissions":["core:default"],"local":false,"windows":["["],"remote":{"urls":["https://example.com"]}}`, false},
		{`{"identifier":"a","permissions":["core:default"],"platforms":["windows"],"webviews":["["],"remote":{"urls":["bad"]}}`, true},
	} {
		c := sourceConfig()
		_, err := LoadProjectCapabilitiesForTarget(capFS(map[string]string{"a.json": tc.content}), "capabilities", c, "linux", "arm64")
		if (err == nil) != tc.valid {
			t.Errorf("%s accepted=%t, err %v", tc.content, err == nil, err)
		}
	}
}

func TestSourceDenialsBeforeTauri212(t *testing.T) {
	files := capFS(map[string]string{"acl.json": `[
 {"identifier":"local","windows":["main"],"permissions":["core:app:allow-name","core:app:allow-version"]},
 {"identifier":"docs","local":false,"remote":{"urls":["https://docs.example.invalid"]},"windows":["other"],"permissions":["core:app:deny-name"]}
 ]`})
	for _, tc := range []struct {
		version string
		name    bool
	}{
		{"2.0.6", false}, {"2.11.6", false}, {"2.12.0", true}, {"2.12.7", true}, {"2.13.1", true}, {"", true},
	} {
		cfg := sourceConfig()
		cfg.Build.TauriCrateVersion = tc.version
		p, err := LoadProjectCapabilities(files, "capabilities", cfg)
		if err != nil {
			t.Fatal(err)
		}
		p.LocalOrigins = []string{"tauri://localhost"}
		for _, policy := range []*IPCPolicy{p, p.Clone()} {
			for cmd, want := range map[string]bool{"plugin:app|name": tc.name, "plugin:app|version": true} {
				err := policy.AuthorizeNative("main", "tauri://localhost", "tauri://localhost/", cmd)
				if (err == nil) != want {
					t.Errorf("%s %s allowed=%t want %t, error %v", tc.version, cmd, err == nil, want, err)
				}
			}
		}
	}
}

func TestSourcePermissionSetDependencies(t *testing.T) {
	for _, tc := range []struct {
		id              string
		plugin, version string
		accepted        bool
	}{
		{"guest:allow-ping", "", "", false},
		{"dialog:default", "", "", false},
		{"dialog:allow-message", "", "", false},
		{"dialog:allow-message", "dialog", "2.7.0", true},
		{"store:allow-get", "", "", false},
		{"store:allow-get", "store", "2.1.0", true},
		{"store:allow-get-store", "store", "2.0.0", false},
		{"store:default", "store", "2.0.0", true},
		{"fs:allow-size", "fs", "2.0.0", false},
		{"core:default", "", "", true},
		{"core:path:default", "", "", true},
		{"core:path:allow-resolve-external-bin", "", "", false},
		{"core:app:allow-name", "", "", true},
		{"core:tray:allow-set-icon-templated", "", "", false},
		{"extra:allow-read", "", "", true},
		{"extra:other", "", "", false},
	} {
		for _, id := range []string{"group", "reader:group"} {
			t.Run(id+"/"+tc.id+"/"+tc.plugin, func(t *testing.T) {
				c := sourceConfig()
				c.Build.TauriACL = &core.TauriACL{BuildVersion: "2.7.6"}
				if tc.plugin != "" {
					c.Build.TauriACL.Plugins = []string{tc.plugin}
					c.Build.TauriPluginVersions = map[string]string{tc.plugin: tc.version}
				}
				c.App.Security.AppPermissions = raws(`{"set":[{"identifier":"group","description":"test","permissions":["` + tc.id + `"]}]}`)
				c.App.Security.InlinedPlugins = map[string]json.RawMessage{
					"reader": json.RawMessage(`{"permission_sets":{"group":{"identifier":"group","permissions":["` + tc.id + `"]}}}`),
					"extra":  json.RawMessage(`{"permissions":{"allow-read":{"identifier":"allow-read","commands":{"allow":["read"]}}}}`),
				}
				c.App.Security.Capabilities = raws(`{"identifier":"library","windows":["main"],"permissions":["` + id + `"]}`)
				p, err := LoadProjectCapabilities(capFS(nil), "capabilities", c)
				if (err == nil) != tc.accepted {
					t.Fatalf("expected build success %v, got %v", tc.accepted, err)
				}
				if !tc.accepted {
					if !strings.Contains(err.Error(), tc.id) {
						t.Errorf("missing member %s in %v", tc.id, err)
					}
					return
				}
				if tc.id == "core:path:default" && slices.Contains(p.Rules[0].AllowedCommands, "plugin:path|resolve_external_bin") {
					t.Fatal("2.12 default included a 2.13 command")
				}
			})
		}
	}
}

func TestSourceUnusedPermissionSet(t *testing.T) {
	for _, build := range []string{"2.0.2", "2.6.3", "2.7.6"} {
		for _, mode := range []string{"selected", "omitted", "replaced"} {
			t.Run(build+"/"+mode, func(t *testing.T) {
				c := sourceConfig()
				c.Build.TauriACL = &core.TauriACL{BuildVersion: build}
				c.App.Security.AppPermissions = raws(`{"set":[{"identifier":"actions","description":"on request","permissions":["unknown"]}]}`)
				files := capFS(map[string]string{"a.json": `{"identifier":"reader","permissions":["actions"]}`})
				switch mode {
				case "omitted":
					c.App.Security.Capabilities = raws(`{"identifier":"library","permissions":["core:default"]}`)
				case "replaced":
					c.App.Security.Capabilities = raws(`{"identifier":"reader","permissions":["core:default"]}`)
				}
				_, err := LoadProjectCapabilities(files, "capabilities", c)
				if (err != nil) != (mode == "selected") {
					t.Errorf("unexpected validation result: %v", err)
				}
			})
		}
	}
}

func TestRuntimeCapabilitiesKeepProjectRules(t *testing.T) {
	cfg := sourceConfig()
	cfg.Build.RemoveUnusedCommands = true
	cfg.App.Security.Capabilities = raws(`{"identifier":"main","windows":["main"],"permissions":["core:window:allow-title"]}`)
	p, err := LoadProjectCapabilitiesForTarget(capFS(nil), "capabilities", cfg, "linux", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	const origin = "gouri://localhost"
	const cmd = "plugin:window|inner_size"
	q, err := p.WithRuntimeCapabilities([]byte(`{"identifier":"runtime","windows":["main"],"permissions":[{"identifier":"core:window:allow-inner-size","allow":[{"tab":1}],"deny":[{"tab":2}]}]}`), cfg, "linux", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if p.RetainsCommand(cmd) || q.RetainsCommand(cmd) {
		t.Fatal("runtime rule changed build-time selection")
	}
	if p.AuthorizeNative("main", origin, origin+"/", cmd) == nil {
		t.Fatal("original policy changed")
	}
	if err = q.AuthorizeNative("main", origin, origin+"/", "plugin:window|title"); err != nil {
		t.Fatal(err)
	}
	if q.AuthorizeNative("reader", origin, origin+"/", cmd) == nil {
		t.Fatal("wrong window")
	}
	scope, err := q.AuthorizeScoped("main", origin, origin+"/", cmd)
	if err != nil || scope == nil || len(scope.Allow) != 1 || len(scope.Deny) != 1 {
		t.Fatalf("scope=%+v err=%v", scope, err)
	}
	if err := CheckSecurityConfig(q, cfg.App.Security); err != nil {
		t.Fatal(err)
	}
	deny, err := q.WithRuntimeCapabilities([]byte(`{"identifier":"runtime","windows":["main"],"permissions":["core:window:deny-inner-size"]}`), cfg, "linux", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if deny.AuthorizeNative("main", origin, origin+"/", cmd) == nil {
		t.Fatal("explicit denial lost")
	}
	if err = q.AuthorizeNative("main", origin, origin+"/", cmd); err != nil {
		t.Fatal("prior policy mutated", err)
	}
	for _, bad := range []string{`{`, `{"identifier":"bad","windows":["main"],"permissions":["core:window:misspelled"]}`} {
		if next, err := q.WithRuntimeCapabilities([]byte(bad), cfg, "linux", "arm64"); err == nil || next != nil {
			t.Error("bad definition accepted")
		}
	}
	if _, err := AllowAll().WithRuntimeCapabilities([]byte("[]"), cfg, "linux", "arm64"); err == nil {
		t.Error("replaced custom policy")
	}
}

func TestRuntimeCapabilitiesFirstGrant(t *testing.T) {
	cfg := sourceConfig()
	var p *IPCPolicy
	data := []byte(`{"capabilities":[{"identifier":"one","platforms":["macOS"],"webviews":["main"],"permissions":["core:window:allow-title"]},{"identifier":"two","windows":["main"],"permissions":["core:window:allow-inner-size"]}]}`)
	for _, target := range []string{"darwin", "windows", "linux"} {
		q, err := p.WithRuntimeCapabilities(data, cfg, target, "arm64")
		if err != nil {
			t.Fatal(err)
		}
		const origin = "gouri://localhost"
		if err = q.AuthorizeNative("main", origin, origin+"/", "plugin:window|title"); (err == nil) != (target == "darwin") {
			t.Fatalf("platform %s: %v", target, err)
		}
		if err = q.AuthorizeNative("main", origin, origin+"/", "plugin:window|inner_size"); err != nil {
			t.Fatal(err)
		}
		if err = q.AuthorizeNative("main", origin, origin+"/", "open_document"); err != nil {
			t.Fatal(err)
		}
	}
}
