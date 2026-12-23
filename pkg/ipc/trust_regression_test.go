package ipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

// This file uses only functions that existed before the rules changed, so it
// can be run against older versions.

func capabilityDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func policyFrom(t *testing.T, files map[string]string) *IPCPolicy {
	t.Helper()
	pol, err := ParseTauriCapabilitiesDir(capabilityDir(t, files))
	if err != nil {
		t.Fatal(err)
	}
	if pol == nil {
		t.Fatal("no policy")
	}
	return pol
}

const ownPage = "gouri://localhost"

func TestOriginPatternsCompareParts(t *testing.T) {
	for _, tc := range []struct {
		pattern, address string
		want             bool
	}{
		{"http://localhost:*", "http://localhost:1@evil.example/", false},
		{"http://localhost:*", "http://localhost:x@evil.example/", false},
		{"https://127.0.0.1:*", "https://127.0.0.1:x@evil.example/", false},
		{"https://e.com:*", "https://e.com:443@evil.example/", false},
		{"https://e.com/app/*", "https://e.com@evil.example/app/x", false},
		{"http://localhost:*", "http://localhost.evil.example:80/", false},
		{"http://localhost:*", "http://localhost:3000/", true},
		{"http://localhost:*", "http://localhost/", true},
		{"http://localhost:*", "http://user:pw@localhost:3000/", true},
		{"http://localhost:*", "https://localhost:3000/", false},
		{"http://[::1]:*", "http://[::1]:3000/", true},
		{"http://[::1]:*", "http://[::2]:3000/", false},
		{"https://e.com", "https://e.com:8443/", false},
		{"https://e.com:443", "https://e.com/", true},
		{"https://e.com:443", "https://e.com:444/", false},
		{"https://*.e.com:*", "https://a.e.com:9/", true},
		{"https://*.e.com:*", "https://e.com:9/", false},
		{"https://*.e.com:*", "https://a.e.com:9@evil.example/", false},
		{"HTTP://LocalHost:*", "http://localhost:3000/", true},
		{"https://e.com/app/*", "https://e.com/app/x", true},
		{"https://e.com/app/*", "https://e.com/other", false},
		{"https://e.com/app/*", "https://evil.example/?https://e.com/app/x", false},
	} {
		if got := MatchOrigin(tc.pattern, "", tc.address); got != tc.want {
			t.Errorf("MatchOrigin(%q, page %q) = %v, want %v", tc.pattern, tc.address, got, tc.want)
		}
		if strings.Contains(tc.pattern, "/app/") {
			continue
		}
		if got := MatchOrigin(tc.pattern, OriginFromURL(tc.address), tc.address); got != tc.want {
			t.Errorf("MatchOrigin(%q, origin of %q) = %v, want %v", tc.pattern, tc.address, got, tc.want)
		}
	}
}

func TestOtherServersOnThisMachineAreNotLocal(t *testing.T) {
	pol := policyFrom(t, map[string]string{"default.json": `{"identifier":"d","windows":["*"],"permissions":["fs:allow-remove"]}`})
	for _, page := range []string{
		"http://localhost:1@evil.example/", "http://localhost:3000/", "http://127.0.0.1:8080/", "http://[::1]/",
		"https://localhost/", "about:blank", "http://192.168.0.10:1420/",
	} {
		for _, cmd := range []string{"plugin:fs|remove", "own_command"} {
			for _, p := range []*IPCPolicy{nil, pol} {
				if err := p.AuthorizeNative("main", OriginFromURL(page), page, cmd); err == nil {
					t.Errorf("%s may call %s (policy set: %v)", page, cmd, p != nil)
				}
			}
		}
	}
	if err := pol.AuthorizeNative("main", ownPage, ownPage+"/", "plugin:fs|remove"); err != nil {
		t.Errorf("own page: %v", err)
	}
}

func TestNoPolicyRefusesCoreAndPluginCommands(t *testing.T) {
	for name, pol := range map[string]*IPCPolicy{"nil": nil, "empty": {}} {
		r := NewRouter()
		ran := map[string]int{}
		for _, cmd := range []string{"plugin:shell|execute", "plugin:window|close", "own_command"} {
			r.Bind(cmd, func(context.Context, json.RawMessage) (any, error) { ran[cmd]++; return nil, nil })
		}
		r.SetPolicy(pol)
		call := func(cmd string) core.InvokeResponse {
			return r.HandleWithOrigin(context.Background(), "main", ownPage, core.InvokeRequest{ID: "1", Cmd: cmd})
		}
		for _, cmd := range []string{"plugin:shell|execute", "plugin:window|close"} {
			resp := call(cmd)
			if resp.OK || ran[cmd] != 0 {
				t.Errorf("%s policy: %s ran", name, cmd)
			}
			for _, want := range []string{"capabilities/default.json", `"core:default"`, cmd} {
				if !strings.Contains(resp.Error, want) {
					t.Errorf("%s policy: the error does not name %s: %s", name, want, resp.Error)
				}
			}
		}
		if resp := call("own_command"); !resp.OK {
			t.Errorf("%s policy: own command refused: %s", name, resp.Error)
		}
	}
}

func TestCapabilityFilesInSubfoldersAndOtherFormats(t *testing.T) {
	for name, body := range map[string]string{
		"nested/deeper/fs.json": `{"identifier":"a","windows":["main"],"permissions":["fs:allow-remove"]}`,
		"fs.json5":              `{identifier: 'a', windows: ['main'], permissions: ['fs:allow-remove'], /* why */}`,
		"nested/fs.toml":        "identifier = \"a\"\nwindows = [\"main\"]\npermissions = [\"fs:allow-remove\"]\n",
	} {
		pol := policyFrom(t, map[string]string{
			"default.json": `{"identifier":"d","windows":["main"],"permissions":[]}`,
			name:           body,
		})
		if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|remove"); err != nil {
			t.Errorf("%s is not read: %v", name, err)
		}
		if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|mkdir"); err == nil {
			t.Errorf("%s grants more than it says", name)
		}
	}
	// A broken file is an error wherever it stands.
	for _, name := range []string{"nested/x.json", "x.json5", "x.toml"} {
		if _, err := ParseTauriCapabilitiesDir(capabilityDir(t, map[string]string{name: "{{"})); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// Generated schemas are not capabilities.
	if pol, err := ParseTauriCapabilitiesDir(capabilityDir(t, map[string]string{"schemas/x.json": "{{"})); err != nil || pol != nil {
		t.Errorf("schemas: %v, %v", pol, err)
	}
}

func TestDenyCountsInEveryWindow(t *testing.T) {
	allow := `{"identifier":"a","windows":["main"],"permissions":["fs:allow-remove","fs:allow-mkdir","allow-own-command"]}`
	for name, deny := range map[string]string{
		"another window": `{"identifier":"b","windows":["other"],"permissions":["fs:deny-remove","deny-own-command"]}`,
		"no window":      `{"identifier":"b","permissions":["fs:deny-remove","deny-own-command"]}`,
	} {
		pol := policyFrom(t, map[string]string{"a.json": allow, "b.json": deny})
		for _, cmd := range []string{"plugin:fs|remove", "own_command"} {
			if err := pol.AuthorizeNative("main", ownPage, "", cmd); err == nil {
				t.Errorf("%s: %s allowed in main", name, cmd)
			}
		}
		if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|mkdir"); err != nil {
			t.Errorf("%s: another command is refused: %v", name, err)
		}
	}
	// A deny for remote pages does not touch the application's own page.
	remote := `{"identifier":"b","windows":["main"],"local":false,"remote":{"urls":["https://e.com"]},"permissions":["fs:deny-remove"]}`
	pol := policyFrom(t, map[string]string{"a.json": allow, "b.json": remote})
	if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|remove"); err != nil {
		t.Errorf("a deny for a remote origin refuses the own page: %v", err)
	}
}

func TestEmptyPlatformListTurnsACapabilityOff(t *testing.T) {
	pol := policyFrom(t, map[string]string{
		"a.json": `{"identifier":"a","windows":["main"],"permissions":["fs:allow-remove"]}`,
		"b.json": `{"identifier":"b","windows":["main"],"platforms":[],"permissions":["fs:allow-mkdir","fs:deny-remove"]}`,
	})
	if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|mkdir"); err == nil {
		t.Error("an inactive capability allows")
	}
	if err := pol.AuthorizeNative("main", ownPage, "", "plugin:fs|remove"); err != nil {
		t.Errorf("an inactive capability denies: %v", err)
	}
}
