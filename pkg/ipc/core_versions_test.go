package ipc

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/choism4/gouri/pkg/core"
)

// The fixture is generated from the Rust PLUGINS tables by
// scripts/acl/gen_core_history.py. Check the policy a project actually uses,
// including nested defaults and explicit allow and deny identifiers.
func TestProjectCorePermissions(t *testing.T) {
	data, err := os.ReadFile("testdata/core-permissions.json")
	if err != nil {
		t.Fatal(err)
	}
	var additions map[int]map[string]bool
	if err := json.Unmarshal(data, &additions); err != nil {
		t.Fatal(err)
	}
	all := map[string]bool{}
	for _, group := range additions {
		maps.Copy(all, group)
	}
	if len(all) != 172 {
		t.Fatalf("unexpected command count %d", len(all))
	}
	available := map[string]bool{}
	for minor := 0; minor <= 13; minor++ {
		maps.Copy(available, additions[minor])
		version := fmt.Sprintf("2.%d.0", minor)
		t.Run(version, func(t *testing.T) {
			var cfg core.Config
			cfg.App.TauriWindowDefaults = true
			cfg.Build.TauriCrateVersion = version
			var want []string
			for name, enabled := range available {
				if enabled {
					want = append(want, name)
				}
			}
			slices.Sort(want)
			const entry = `{"identifier":"main","windows":["main"],"permissions":["core:default"]}`
			files := capFS(map[string]string{"default.json": entry})
			policy, err := LoadProjectCapabilities(files, "capabilities", cfg)
			if err != nil {
				t.Fatal(err)
			}
			if len(policy.Rules) != 1 || !slices.Equal(slices.Sorted(slices.Values(policy.Rules[0].AllowedCommands)), want) {
				t.Fatalf("core:default got %+v, want %v", policy.Rules, want)
			}
			groups := map[string][]string{}
			for command, enabled := range available {
				group, _, _ := strings.Cut(strings.TrimPrefix(command, "plugin:"), "|")
				if _, seen := groups[group]; !seen {
					groups[group] = nil
				}
				if enabled {
					groups[group] = append(groups[group], command)
				}
			}
			for group, commands := range groups {
				id := "core:" + group + ":default"
				cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(strings.Replace(entry, "core:default", id, 1))}
				policy, err := LoadProjectCapabilities(fstest.MapFS{}, "capabilities", cfg)
				if err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				slices.Sort(commands)
				if len(policy.Rules) != 1 || !slices.Equal(slices.Sorted(slices.Values(policy.Rules[0].AllowedCommands)), commands) {
					t.Fatalf("%s got %+v, want %v", id, policy.Rules, commands)
				}
			}
			for command := range all {
				group, operation, _ := strings.Cut(strings.TrimPrefix(command, "plugin:"), "|")
				for _, action := range []string{"allow", "deny"} {
					id := "core:" + group + ":" + action + "-" + strings.ReplaceAll(operation, "_", "-")
					cfg.App.Security.Capabilities = []json.RawMessage{json.RawMessage(strings.Replace(entry, "core:default", id, 1))}
					policy, err := LoadProjectCapabilities(fstest.MapFS{}, "capabilities", cfg)
					if _, ok := available[command]; !ok {
						if err == nil || !strings.Contains(err.Error(), id) {
							t.Fatalf("future permission %s: got %v", id, err)
						}
						continue
					}
					if err != nil {
						t.Fatalf("%s: %v", id, err)
					}
					rule := policy.Rules[0]
					included, excluded := rule.AllowedCommands, rule.DeniedCommands
					if action == "deny" {
						included, excluded = excluded, included
					}
					if !slices.Equal(included, []string{command}) || len(excluded) != 0 {
						t.Fatalf("%s: unexpected rule %+v", id, rule)
					}
				}
			}
		})
	}
}

func TestProjectCoreVersionSelection(t *testing.T) {
	files := capFS(map[string]string{"core.json": `[{"identifier":"path","windows":["*"],"permissions":["core:path:default"]},{"identifier":"tray","windows":["*"],"permissions":["core:tray:default"]}]`})
	for _, tc := range []struct {
		version     string
		migrated    bool
		newCommands bool
	}{
		{"2.12.7", true, false},
		{"2.13.1", true, true},
		{"", true, false},
		{"", false, true},
		{"2.12.1", true, false},
		{"2.13.", true, false},
		{"2.13.1+build.1", true, true},
	} {
		var cfg core.Config
		cfg.App.TauriWindowDefaults = tc.migrated
		cfg.Build.TauriCrateVersion = tc.version
		cfg.Version = "2.13.1"
		cfg.Build.TauriCLIVersion = "2.13.1"
		policy, err := LoadProjectCapabilities(files, "capabilities", cfg)
		if err != nil {
			t.Fatal(err)
		}
		for i, name := range []string{"plugin:path|resolve_external_bin", "plugin:tray|show_menu"} {
			if slices.Contains(policy.Rules[i].AllowedCommands, name) != tc.newCommands {
				t.Errorf("%+v: wrong %s decision", tc, name)
			}
		}
	}
}
