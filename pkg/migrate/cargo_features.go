package migrate

import (
	"slices"
	"strings"
)

// Cargo features are additive. A dep?/feature edge contributes a feature
// only when another edge enables that dependency. Resolve the two decisions
// separately so their order, duplicates and alias cycles do not matter.
type cargoSelection struct {
	local     map[string]bool
	enabled   map[string]bool
	forwarded map[string][]string
}

func selectCargoFeatures(manifest map[string]any, requested []string) cargoSelection {
	return cargoFeaturesWithDefaults(manifest, requested, true)
}

func cargoFeaturesWithDefaults(manifest map[string]any, requested []string, defaults bool) cargoSelection {
	selected := cargoSelection{local: make(map[string]bool), enabled: make(map[string]bool), forwarded: make(map[string][]string)}
	pkg, _ := manifest["package"].(map[string]any)
	name, _ := pkg["name"].(string)
	aliases, _ := manifest["features"].(map[string]any)
	seen := make(map[string]bool)
	var queue []string
	if _, defined := aliases["default"]; defaults && defined {
		queue = append(queue, "default")
	}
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
		if group {
			selected.local[feature] = true
		} else {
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
	return s.dependenciesFor(manifest, build, cargoTarget{platform: "*"})
}

func (s cargoSelection) dependenciesFor(manifest map[string]any, build bool, dest cargoTarget) map[string]crate {
	crates := make(map[string]crate)
	s.eachDependency(manifest, build, dest, func(name string, dep crate, _ map[string]any) {
		if c, ok := crates[name]; ok {
			dep = mergeCrate(c, dep)
		}
		crates[name] = dep
	})
	return crates
}

// Features from active edges are additive, including default features.
func mergeCrate(c, dep crate) crate {
	if c.requirement != dep.requirement {
		c.requirement = ""
	}
	c.noDefaults = c.noDefaults && dep.noDefaults
	c.features = append(slices.Clone(c.features), dep.features...)
	slices.Sort(c.features)
	c.features = slices.Compact(c.features)
	return c
}

// Visit each edge before merging by package name. Path dependencies can
// refer to distinct packages under different aliases.
func (s cargoSelection) eachDependency(manifest map[string]any, build bool, dest cargoTarget, visit func(name string, c crate, fields map[string]any)) {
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
			var c crate
			c.requirement, _ = dep.(string)
			if fields != nil {
				c.requirement, _ = fields["version"].(string)
			}
			defaults, given := fields["default-features"].(bool)
			c.noDefaults = given && !defaults
			features, _ := fields["features"].([]any)
			for _, f := range features {
				if feature, ok := f.(string); ok {
					c.features = append(c.features, feature)
				}
			}
			c.features = append(c.features, s.forwarded[alias]...)
			slices.Sort(c.features)
			c.features = slices.Compact(c.features)
			visit(name, c, fields)
		}
	}
	// Cargo's resolver v2 does not unify the application's regular
	// dependencies with those of its build script.
	section := "dependencies"
	if build {
		section = "build-dependencies"
	}
	add(manifest[section])
	targets, _ := manifest["target"].(map[string]any)
	for selector, target := range targets {
		if !dest.matches(selector) {
			continue
		}
		table, _ := target.(map[string]any)
		add(table[section])
	}
}

// A workspace dependency is inherited only where the member explicitly
// requests it. Features add together, optional is local to the member and
// defaults enabled at the workspace level cannot be disabled by a member.
func inheritCargoDependencies(member, shared map[string]any) {
	inherit := func(table map[string]any) {
		for _, key := range []string{"dependencies", "build-dependencies"} {
			deps, _ := table[key].(map[string]any)
			for alias, dep := range deps {
				local, _ := dep.(map[string]any)
				if local["workspace"] != true || shared[alias] == nil {
					continue
				}
				common, _ := shared[alias].(map[string]any)
				if name, ok := common["package"].(string); ok {
					local["package"] = name
				}
				if path, ok := common["path"].(string); ok {
					local["path"] = path
				}
				base, _ := common["features"].([]any)
				extra, _ := local["features"].([]any)
				local["features"] = append(slices.Clone(base), extra...)
				local["default-features"] = common["default-features"] != false || local["default-features"] == true
			}
		}
	}
	inherit(member)
	targets, _ := member["target"].(map[string]any)
	for _, raw := range targets {
		target, _ := raw.(map[string]any)
		inherit(target)
	}
}
