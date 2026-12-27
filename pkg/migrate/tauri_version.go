package migrate

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Use the dependency edge of this member in Cargo.lock. A workspace can
// contain several Tauri releases, and a version constraint in Cargo.toml
// cannot tell us which of them the frontend saw.
func lockedTauriVersion(project *os.Root, dir, name, version string) string {
	data, err := project.ReadFile(filepath.Join(dir, "Cargo.lock"))
	if err != nil {
		return ""
	}
	value, err := tauriutils.ParseTOMLValue(string(data), "Cargo.lock")
	if err != nil {
		return ""
	}
	table, _ := value.(map[string]any)
	packages, _ := table["package"].([]any)
	var versions []string
	var dependency string
	for _, item := range packages {
		pkg, _ := item.(map[string]any)
		n, _ := pkg["name"].(string)
		v, _ := pkg["version"].(string)
		if n == "tauri" {
			versions = append(versions, v)
		}
		if n != name || v != version || pkg["source"] != nil {
			continue
		}
		deps, _ := pkg["dependencies"].([]any)
		for _, dep := range deps {
			spec, _ := dep.(string)
			if spec == "tauri" || strings.HasPrefix(spec, "tauri ") {
				if dependency != "" {
					return ""
				}
				dependency = spec
			}
		}
	}
	if dependency == "" {
		return ""
	}
	var target string
	if dependency == "tauri" {
		if len(versions) != 1 {
			return ""
		}
		target = versions[0]
	} else {
		parts := strings.Fields(dependency)
		if len(parts) < 2 {
			return ""
		}
		for _, v := range versions {
			if v == parts[1] {
				target = v
			}
		}
	}
	if !strings.HasPrefix(target, "2.") {
		return ""
	}
	resolved, _ := tauriutils.ParseSemver(target)
	return resolved
}
