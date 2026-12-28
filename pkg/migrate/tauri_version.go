package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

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
		if n == "tauri" || n == "tauri-build" || strings.HasPrefix(n, "tauri-plugin-") {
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
		out[n] = ""
		if strings.HasPrefix(target, "2.") {
			out[n], _ = tauriutils.ParseSemver(target)
		}
	}
	return out
}
