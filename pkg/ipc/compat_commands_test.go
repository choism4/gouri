package ipc

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// compatEventNames are "plugin:<x>|<y>" literals in the compat package that
// name events (listen targets), not invoked commands.
var compatEventNames = map[string]bool{
	"plugin:notification|action": true,
}

var compatCommandLiteral = regexp.MustCompile("['\"`](plugin:[a-z0-9-]+\\|[a-z0-9_]+)['\"`]")

func compatInvokedCommands(t *testing.T) map[string][]string {
	t.Helper()
	dirs := []string{filepath.Join("..", "..", "js", "@gouri-apps", "tauri-compat"), "."}
	found := make(map[string][]string)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".js") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "//") {
					continue
				}
				for _, m := range compatCommandLiteral.FindAllStringSubmatch(line, -1) {
					if !compatEventNames[m[1]] {
						found[m[1]] = append(found[m[1]], name)
					}
				}
			}
		}
	}
	if len(found) == 0 {
		t.Fatal("no plugin:* command literals found in the compat package")
	}
	return found
}

// Regression: the compat shims invoked commands that do not exist upstream
// (plugin:path|home_dir, plugin:dialog|ask, plugin:process|relaunch,
// plugin:window|set_close_listener, ...). No Tauri permission grants them, so
// once a migrated app's capabilities were enforced those calls were denied
// (appDataDir(), ask(), relaunch(), onCloseRequested(), FileHandle.close()).
// Every command the compat package invokes must be granted by an upstream
// permission, either directly or through the gate it is authorized as.
func TestCompatCommandsAreGrantableByUpstreamPermissions(t *testing.T) {
	upstream := make(map[string]bool)
	for _, def := range tauriPermissionTable {
		for _, c := range def.Allow {
			upstream[c] = true
		}
	}
	var bad []string
	for cmd, files := range compatInvokedCommands(t) {
		gate := cmd
		if g, ok := compatCommandGates[cmd]; ok {
			gate = g
		}
		if !upstream[gate] {
			bad = append(bad, cmd+" ("+strings.Join(files, ", ")+")")
		}
	}
	for cmd, gate := range compatCommandGates {
		if !upstream[gate] {
			bad = append(bad, "gate "+cmd+" -> "+gate+" is not an upstream command")
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("compat invokes commands no Tauri permission can grant:\n  %s", strings.Join(bad, "\n  "))
	}
}

func TestCompatCommandsAuthorizedLikeTheirUpstreamCommand(t *testing.T) {
	pol := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default", "windows": ["main"],
	  "permissions": ["core:default", "dialog:allow-ask", "process:allow-restart", "window-state:allow-restore-state"]
	}`})
	for _, cmd := range []string{
		"plugin:window|exists", "plugin:window|list", "plugin:window|set_close_listener",
		"plugin:dialog|ask", "plugin:process|relaunch", "plugin:fs|close", "plugin:updater|close",
		"plugin:window-state|restore_state_current", "plugin:path|resolve_directory", "plugin:path|home_dir",
	} {
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err != nil {
			t.Errorf("%s denied although its upstream command is granted: %v", cmd, err)
		}
	}
	for _, cmd := range []string{"plugin:dialog|confirm", "plugin:fs|watch_immediate"} {
		// dialog:allow-ask grants plugin:dialog|message, so confirm is granted
		// too (upstream ask and confirm both invoke message).
		if cmd == "plugin:dialog|confirm" {
			if err := pol.Authorize("main", "gouri://localhost", "", cmd); err != nil {
				t.Errorf("%s denied: %v", cmd, err)
			}
			continue
		}
		if err := pol.Authorize("main", "gouri://localhost", "", cmd); err == nil {
			t.Errorf("%s allowed without fs:allow-watch", cmd)
		}
	}

	denied := mustPolicyFromCapabilities(t, map[string]string{"default.json": `{
	  "identifier": "default", "windows": ["main"],
	  "permissions": ["core:default", "core:resources:deny-close", "core:event:deny-listen"]
	}`})
	for _, cmd := range []string{"plugin:fs|close", "plugin:window|set_close_listener"} {
		if err := denied.Authorize("main", "gouri://localhost", "", cmd); err == nil {
			t.Errorf("%s allowed although its upstream command is denied", cmd)
		}
	}
}

func TestCompatCommandGateKeepsRulesNamingTheGouriCommand(t *testing.T) {
	pol := &IPCPolicy{Rules: []CapabilityRule{{
		ID: "native", Windows: []string{"main"}, Local: true,
		AllowedCommands: []string{"plugin:path|home_dir"},
	}}}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:path|home_dir"); err != nil {
		t.Fatalf("rule naming the Gouri command denied: %v", err)
	}
	if err := pol.Authorize("main", "gouri://localhost", "", "plugin:path|resolve_directory"); err == nil {
		t.Fatal("a rule naming a Gouri command must not grant its upstream gate")
	}
}
