package migrate

import (
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// rustFeatures contains the application's cfg(feature = "...") flags by
// target OS. Dependency features such as tauri/tray-icon are not flags of
// the application. A nil table means there was no manifest to consult.
type rustFeatures map[string]map[string]bool

func projectFeatures(member cargoMember, configs map[string]core.Config) rustFeatures {
	if member.manifest == nil {
		return nil
	}
	features := rustFeatures{}
	for _, platform := range tauriPlatforms {
		cfg, ok := configs[core.PlatformConfigFileName(platform)]
		if !ok {
			cfg = configs[""]
		}
		selection := selectCargoFeatures(member.manifest, cfg.Build.Features)
		features[platform] = selection.rustFlags(member.manifest)
	}
	return features
}

// An optional dependency normally introduces a same-named public feature.
// An explicit dep:name reference anywhere in [features] suppresses it.
func (s cargoSelection) rustFlags(manifest map[string]any) map[string]bool {
	flags := map[string]bool{}
	for name := range s.local {
		flags[name] = true
	}
	implicit := map[string]bool{}
	for alias := range s.enabled {
		implicit[alias] = true
	}
	groups, _ := manifest["features"].(map[string]any)
	for _, g := range groups {
		names, _ := g.([]any)
		for _, raw := range names {
			name, _ := raw.(string)
			if dep, ok := strings.CutPrefix(name, "dep:"); ok {
				delete(implicit, dep)
			}
		}
	}
	add := func(table map[string]any) {
		for _, section := range []string{"dependencies", "build-dependencies"} {
			deps, _ := table[section].(map[string]any)
			for name := range implicit {
				dep, _ := deps[name].(map[string]any)
				if dep["optional"] == true && groups[name] == nil {
					flags[name] = true
				}
			}
		}
	}
	add(manifest)
	targets, _ := manifest["target"].(map[string]any)
	for _, raw := range targets {
		table, _ := raw.(map[string]any)
		add(table)
	}
	return flags
}

// Keep target selection and overlap detection on the same Cargo predicates.
// Never insert a feature name from the source into the generated Go code.
func (features rustFeatures) condition(expr string) string {
	var matches []cargoTarget
	total := 0
	for _, p := range tauriPlatforms {
		for _, arch := range cargoArchs(p) {
			target := cargoTarget{platform: p, arch: arch}
			total++
			if target.evalCfg(expr, true, features[p]) {
				matches = append(matches, target)
			}
		}
	}
	switch len(matches) {
	case 0:
		return "false"
	case total:
		return "true"
	}
	return "(" + conditionForTargets(matches) + ")"
}
