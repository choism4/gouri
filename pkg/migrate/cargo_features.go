package migrate

import (
	"slices"
	"strings"
)

// Cargo features are additive. A dep?/feature edge contributes a feature
// only when another edge enables that dependency. Resolve the two decisions
// separately so their order, duplicates and alias cycles do not matter.
type cargoSelection struct {
	enabled   map[string]bool
	forwarded map[string][]string
}

func selectCargoFeatures(manifest map[string]any, requested []string) cargoSelection {
	selected := cargoSelection{enabled: make(map[string]bool), forwarded: make(map[string][]string)}
	pkg, _ := manifest["package"].(map[string]any)
	name, _ := pkg["name"].(string)
	aliases, _ := manifest["features"].(map[string]any)
	seen := make(map[string]bool)
	queue := []string{"default"}
	for _, arg := range requested {
		queue = append(queue, strings.FieldsFunc(arg, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })...)
	}
	for len(queue) > 0 {
		feature := queue[0]
		queue = queue[1:]
		if feature == "" || seen[feature] {
			continue
		}
		seen[feature] = true
		if dep, ok := strings.CutPrefix(feature, "dep:"); ok {
			selected.enabled[dep] = true
			continue
		}
		if dep, f, ok := strings.Cut(feature, "/"); ok {
			if dep == name {
				queue = append(queue, f)
				continue
			}
			alias, weak := strings.CutSuffix(dep, "?")
			if !weak {
				selected.enabled[alias] = true
			}
			selected.forwarded[alias] = append(selected.forwarded[alias], f)
			continue
		}
		children, group := aliases[feature].([]any)
		if !group {
			selected.enabled[feature] = true
		}
		for _, c := range children {
			if s, ok := c.(string); ok {
				queue = append(queue, s)
			}
		}
	}
	return selected
}

// Use Cargo's dependency alias for feature references, then expose the
// package under its crates.io name to the plugin mapper.
func (s cargoSelection) dependencies(manifest map[string]any, build bool) map[string]crate {
	crates := make(map[string]crate)
	add := func(raw any) {
		deps, _ := raw.(map[string]any)
		for alias, dep := range deps {
			fields, _ := dep.(map[string]any)
			if optional, _ := fields["optional"].(bool); optional && !s.enabled[alias] {
				continue
			}
			name := alias
			if real, ok := fields["package"].(string); ok {
				name = real
			}
			c, known := crates[name]
			defaults, given := fields["default-features"].(bool)
			c.noDefaults = given && !defaults && (c.noDefaults || !known)
			features, _ := fields["features"].([]any)
			for _, f := range features {
				if feature, ok := f.(string); ok {
					c.features = append(c.features, feature)
				}
			}
			c.features = append(c.features, s.forwarded[alias]...)
			slices.Sort(c.features)
			c.features = slices.Compact(c.features)
			crates[name] = c
		}
	}
	add(manifest["dependencies"])
	if build {
		add(manifest["build-dependencies"])
	}
	targets, _ := manifest["target"].(map[string]any)
	for _, target := range targets {
		table, _ := target.(map[string]any)
		add(table["dependencies"])
		if build {
			add(table["build-dependencies"])
		}
	}
	return crates
}
