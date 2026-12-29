package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Track only the dependencies that affect translated behavior.
// These names must not contribute permissions or enable plugins.
var trackedLibraries = []struct{ parent, path string }{
	{"tauri-plugin-autostart", "auto-launch"},
	{"tauri-plugin-http", "reqwest"},
	{"tauri-plugin-http", "http"},
	{"tauri-plugin-single-instance", "zbus"},
	{"tauri-plugin-updater", "http"},
	{"tauri-plugin-upload", "reqwest/http"},
	{"tauri-plugin-websocket", "http"},
	{"tauri", "tauri-runtime-wry"},
	{"tauri", "serde_json"},
	{"tauri", "tauri-utils"},
	{"tauri", "http-range"},
}

func tauriDependency(name string) bool {
	return name == "tauri" || name == "tauri-build" || strings.HasPrefix(name, "tauri-plugin-")
}

// Resolve the direct dependency edges of this workspace member once.
// Several members can use different releases of Tauri or the same plugin.
// A registry package with the member's name is not the application.
func lockedVersions(project *os.Root, member cargoMember) map[string]string {
	pkg, _ := member.manifest["package"].(map[string]any)
	name, _ := pkg["name"].(string)
	value := pkg["version"]
	if inherited, _ := value.(map[string]any); inherited["workspace"] == true {
		value = member.fields["version"]
	}
	version, _ := value.(string)
	if member.lockDir == "" || name == "" || version == "" {
		return nil
	}
	data, err := project.ReadFile(filepath.Join(member.lockDir, "Cargo.lock"))
	if err != nil {
		return nil
	}
	raw, err := tauriutils.ParseTOMLValue(string(data), "Cargo.lock")
	if err != nil {
		return nil
	}
	table, _ := raw.(map[string]any)
	packages, _ := table["package"].([]any)
	versions := map[string][]string{}
	var deps []any
	for _, item := range packages {
		entry, _ := item.(map[string]any)
		n, _ := entry["name"].(string)
		v, _ := entry["version"].(string)
		if n != "" {
			versions[n] = append(versions[n], v)
		}
		if n == name && v == version && entry["source"] == nil {
			if deps != nil {
				return nil
			}
			deps, _ = entry["dependencies"].([]any)
		}
	}
	out := map[string]string{}
	for n, v := range lockedEdges(deps, versions) {
		// An app's Uuid visitor follows its direct dependency, which
		// may differ from the version used internally by Tauri.
		if n == "reqwest" || n == "uuid" && strings.HasPrefix(v, "1.") || tauriDependency(n) && strings.HasPrefix(v, "2.") {
			out[n] = v
		}
	}

	// Each crate can resolve a different version of the same library.
	// Follow its own edge, never a workspace sibling's.
	resolve := func(parent, path string) string {
		version := out[parent]
		for _, dep := range strings.Split(path, "/") {
			if version == "" {
				return ""
			}
			deps := lockedPackageDeps(packages, parent, version)
			version = lockedEdges(deps, versions)[dep]
			parent = dep
		}
		return version
	}
	for _, lib := range trackedLibraries {
		if v := resolve(lib.parent, lib.path); v != "" {
			out[lib.parent+"/"+lib.path] = v
		}
	}
	// WixConfig::upgrade_code uses the Uuid implementation selected by
	// tauri-utils. Only command binding generation needs this edge.
	if v := resolve("tauri", "tauri-utils/uuid"); v != "" {
		out["tauri/tauri-utils/uuid"] = v
	}
	return out
}

func lockedPackageDeps(packages []any, name, version string) []any {
	var found map[string]any
	for _, item := range packages {
		entry, _ := item.(map[string]any)
		if entry["name"] == name && entry["version"] == version {
			if found != nil {
				return nil // same version from several sources
			}
			found = entry
		}
	}
	deps, _ := found["dependencies"].([]any)
	return deps
}

func lockedEdges(deps []any, versions map[string][]string) map[string]string {
	out := map[string]string{}
	for _, item := range deps {
		edge, _ := item.(string)
		parts := strings.Fields(edge)
		if len(parts) == 0 {
			continue
		}
		n := parts[0]
		candidates := versions[n]
		if len(candidates) == 0 {
			continue
		}
		if _, seen := out[n]; seen {
			// Two different direct edges cannot be disambiguated here.
			out[n] = ""
			continue
		}
		var target string
		if len(parts) == 1 && len(candidates) == 1 {
			target = candidates[0]
		} else if len(parts) > 1 && slices.Contains(candidates, parts[1]) {
			target = parts[1]
		}
		out[n], _ = tauriutils.ParseSemver(target)
	}
	return out
}
