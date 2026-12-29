package ipc

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/choism4/gouri/pkg/core"
)

func sourcePluginPolicy(t *testing.T, plugin, version string, permissions ...string) *IPCPolicy {
	t.Helper()
	var cfg core.Config
	cfg.App.TauriWindowDefaults = true
	cfg.Build.TauriPluginVersions = map[string]string{plugin: version}
	cfg.Build.RemoveUnusedCommands = true
	ids, err := json.Marshal(permissions)
	if err != nil {
		t.Fatal(err)
	}
	files := capFS(map[string]string{"main.json": `{"identifier":"main","windows":["main"],"permissions":` + string(ids) + `}`})
	policy, err := LoadProjectCapabilities(files, "capabilities", cfg)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestPluginCommandIntroductions(t *testing.T) {
	for _, tc := range []struct {
		plugin, permission, cmd, last, first string
	}{
		{"http", "default", "fetch_cancel_body", "2.5.4", "2.5.5"},
		{"notification", "default", "remove_listener", "2.4.0", "2.5.0"},
		{"fs", "allow-write-file", "open", "2.0.3", "2.1.0"},
		{"fs", "allow-write-file", "write", "2.0.3", "2.1.0"},
		{"fs", "allow-read-text-file-lines", "read_text_file_lines_next", "2.0.3", "2.1.0"},
		{"fs", "read-meta", "size", "2.0.3", "2.1.0"},
		{"fs", "write-files", "open", "2.7.0", "2.7.1"},
		{"fs", "allow-appdata-write-recursive", "open", "2.7.0", "2.7.1"},
	} {
		t.Run(tc.plugin+"/"+tc.permission+"/"+tc.cmd, func(t *testing.T) {
			name := "plugin:" + tc.plugin + "|" + tc.cmd
			for v, want := range map[string]bool{tc.last: false, tc.first: true, "": true} {
				p := sourcePluginPolicy(t, tc.plugin, v, tc.plugin+":"+tc.permission).Clone()
				if got := p.Authorize("main", "gouri://localhost", "gouri://localhost/", name) == nil; got != want || p.RetainsCommand(name) != want {
					t.Errorf("source %q: allowed %t retained %t, want %t", v, got, p.RetainsCommand(name), want)
				}
			}
		})
	}
	// 2.5.2 replaced literal command names with references to scopes.
	for version, want := range map[string]bool{"2.5.1": true, "2.5.2": false} {
		p := sourcePluginPolicy(t, "fs", version, "fs:default")
		for _, name := range []string{"plugin:fs|scope-app-index", "plugin:fs|scope-app-recursive"} {
			if p.RetainsCommand(name) != want {
				t.Errorf("%q has unexpected selection of %s", version, name)
			}
		}
	}
}

func TestUnavailablePluginPermissions(t *testing.T) {
	for _, tc := range []struct{ plugin, version, permission string }{
		{"http", "2.5.4", "allow-fetch-cancel-body"},
		{"notification", "2.4.0", "deny-remove-listener"},
		{"clipboard-manager", "2.4.2", "allow-write-secret"},
		{"fs", "2.0.3", "allow-size"},
		{"fs", "2.4.5", "allow-start-accessing-security-scoped-resource"},
		{"fs", "2.4.5", "deny-stop-accessing-security-scoped-resource"},
		{"store", "2.0.0", "allow-get-store"},
		{"store", "2.0.1", "deny-reload"},
		{"store", "2.1.0", "allow-create-store"},
		{"positioner", "2.0.1", "deny-set-tray-icon-state"},
		{"positioner", "2.0.2", "default"},
		{"positioner", "2.0.2", "allow-move-window-constrained"},
	} {
		var cfg core.Config
		cfg.Build.TauriPluginVersions = map[string]string{tc.plugin: tc.version}
		id := tc.plugin + ":" + tc.permission
		files := capFS(map[string]string{"main.json": `{"identifier":"main","windows":["main"],"permissions":["` + id + `"]}`})
		if p, err := LoadProjectCapabilities(files, "capabilities", cfg); err == nil {
			t.Errorf("accepted %s on %s: %+v", id, tc.version, p)
		}
	}
}

func TestProjectStorePermissions(t *testing.T) {
	for _, v := range []string{"2.0.0", "2.0.1", "2.1.0", "2.5.1", ""} {
		p := sourcePluginPolicy(t, "store", v, "store:default")
		legacy := v == "2.0.0" || v == "2.0.1"
		for cmd, want := range map[string]bool{
			"create_store": legacy, "get_store": !legacy, "reload": !legacy, "load": true,
			"set": true, "get": true, "has": true, "clear": true, "delete": true,
			"keys": true, "values": true, "entries": true, "length": true, "reset": true, "save": true,
		} {
			name := "plugin:store|" + cmd
			if got := p.Authorize("main", "gouri://localhost", "gouri://localhost/", name) == nil; got != want || p.RetainsCommand(name) != want {
				t.Errorf("store %q %s: allowed %t retained %t, want %t", v, cmd, got, p.RetainsCommand(name), want)
			}
		}
	}
	p := sourcePluginPolicy(t, "store", "2.0.1", "store:default", "store:deny-create-store")
	if p.Authorize("main", "gouri://localhost", "gouri://localhost/", "plugin:store|create_store") == nil {
		t.Error("allowed a denied create_store")
	}
}

func TestProjectDialogPermissions(t *testing.T) {
	commands := []string{"ask", "confirm", "message"}
	for _, allowed := range commands {
		legacy := sourcePluginPolicy(t, "dialog", "2.6.0", "dialog:allow-"+allowed)
		modern := sourcePluginPolicy(t, "dialog", "2.7.0", "dialog:allow-"+allowed)
		for _, cmd := range commands {
			name := "plugin:dialog|" + cmd
			for _, p := range []*IPCPolicy{legacy, legacy.Clone()} {
				want := cmd == allowed
				got := p.Authorize("main", "gouri://localhost", "gouri://localhost/", name) == nil
				if got != want || p.IsGatedCommand(name) || p.RetainsCommand(name) != want || p.registerPlugin(name) != want {
					t.Errorf("source allow-%s: %s allowed %t, retained %t, gated %t", allowed, name, got, p.RetainsCommand(name), p.IsGatedCommand(name))
				}
			}
			// The permission aliases in 2.7 and above select message only.
			if modern.RetainsCommand(name) != (cmd == "message") || modern.IsGatedCommand(name) != (cmd != "message") {
				t.Errorf("2.7.0 allow-%s: unexpected selection for %s", allowed, cmd)
			}
		}
	}
	for _, denied := range commands {
		p := sourcePluginPolicy(t, "dialog", "2.0.0", "dialog:default", "dialog:deny-"+denied)
		for _, cmd := range append(slices.Clone(commands), "open", "save") {
			name := "plugin:dialog|" + cmd
			got := p.Authorize("main", "gouri://localhost", "gouri://localhost/", name) == nil
			if got != (cmd != denied) || !p.RetainsCommand(name) {
				t.Errorf("deny-%s: %s allowed %t, retained %t", denied, name, got, p.RetainsCommand(name))
			}
		}
	}
}

// The published notification guest used listChannels and registerListener
// in several releases. The desktop permission names have snake_case.
func TestSourcePluginCommandNames(t *testing.T) {
	const prefix = "plugin:notification|"
	original := sourcePluginPolicy(t, "notification", "2.4.0", "notification:default")
	for _, p := range []*IPCPolicy{original, original.Clone()} {
		for _, pair := range [][2]string{{"list_channels", "listChannels"}, {"register_listener", "registerListener"}} {
			name, alias := prefix+pair[0], prefix+pair[1]
			if !p.CommandCovers(name, name) || p.Authorize("main", "gouri://localhost", "gouri://localhost/", name) != nil {
				t.Errorf("missing declared command %s", name)
			}
			if p.CommandCovers(name, alias) || p.Authorize("main", "gouri://localhost", "gouri://localhost/", alias) == nil {
				t.Errorf("undeclared name %s matched %s", alias, name)
			}
			if !CommandCovers(name, alias) {
				t.Errorf("lost native Gouri alias for %s", name)
			}
		}
	}
	legacy := sourcePluginPolicy(t, "notification", "2.0.0", "notification:allow-list-channels")
	if legacy.Authorize("main", "gouri://localhost", "gouri://localhost/", prefix+"listChannels") == nil {
		t.Fatal("explicit permission matched an undeclared name")
	}
	legacy.Rules[0].DeniedCommands = []string{prefix + "listChannels"}
	if legacy.Authorize("main", "gouri://localhost", "gouri://localhost/", prefix+"list_channels") == nil {
		t.Fatal("lost an explicit host denial")
	}
}

func TestSourcePluginKeepsCompatibilityGates(t *testing.T) {
	p := sourcePluginPolicy(t, "fs", "2.5.1", "fs:allow-watch")
	if !p.CommandCovers("plugin:fs|watch", "plugin:fs|watch_immediate") {
		t.Fatal("explicit watch alias not recognized")
	}
	if p.CommandCovers("plugin:fs|read_text_file", "plugin:fs|readTextFile") {
		t.Fatal("undeclared name accepted")
	}
	if !p.CommandCovers("plugin:fs|read_text_file", "plugin:fs|read_text_file") {
		t.Fatal("declared name not recognized")
	}
}

func TestTauriProjectPermissions(t *testing.T) {
	old := TauriProjectPermissions("2.0.6", map[string]string{"dialog": "2.0.0", "store": "2.0.0"})
	current := TauriProjectPermissions("2.13.1", map[string]string{"dialog": "2.7.0", "store": "2.1.0"})
	if !slices.Equal(old["dialog:allow-ask"].Allow, []string{"plugin:dialog|ask"}) ||
		!slices.Equal(current["dialog:allow-ask"].Allow, []string{"plugin:dialog|message"}) ||
		!slices.Equal(old["dialog:deny-confirm"].Deny, []string{"plugin:dialog|confirm"}) ||
		!slices.Equal(current["dialog:deny-confirm"].Deny, []string{"plugin:dialog|message"}) {
		t.Fatal("wrong dialog command names across the 2.7 boundary")
	}
	for _, id := range []string{"store:allow-create-store", "store:deny-create-store"} {
		_, before := old[id]
		_, after := current[id]
		if !before || after {
			t.Errorf("%s: old %v, current %v", id, before, after)
		}
	}
	for _, id := range []string{"core:path:allow-resolve-external-bin", "store:allow-get-store"} {
		_, before := old[id]
		_, after := current[id]
		if before || !after {
			t.Errorf("%s: old %v, current %v", id, before, after)
		}
	}
	old["core:app:allow-name"].Allow[0] = "changed"
	if got := current["core:app:allow-name"].Allow; !slices.Equal(got, []string{"plugin:app|name"}) {
		t.Errorf("permissions shared by projects: %q", got)
	}
	if got, _ := TauriPermission("core:app:allow-name"); got.Allow[0] != "plugin:app|name" {
		t.Fatal("changed the bundled manifest")
	}
}
