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
