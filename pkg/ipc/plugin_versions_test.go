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
