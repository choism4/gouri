package migrate

import (
	"slices"
	"strings"
)

type moduleDeclaration struct {
	path   string
	target commandTarget
}

// mod settings; refers to settings.rs or settings/mod.rs. Visit the
// declaring file first even when its child's name sorts earlier. Keep
// the original merge order for stable source names, aliases and reports.
func scanModuleFiles(files []rustSourceFile, features rustFeatures, includeTests, inherit bool) []rawRustScan {
	type file struct {
		index  int
		module string
	}
	order := make([]file, len(files))
	for i, f := range files {
		order[i] = file{i, sourceModule(f.relPath)}
	}
	if inherit {
		slices.SortStableFunc(order, func(a, b file) int { return strings.Count(a.module, "::") - strings.Count(b.module, "::") })
	}
	targets := map[string][]commandTarget{}
	out := make([]rawRustScan, len(files))
	for _, item := range order {
		src := files[item.index]
		parent := commandTarget{features: features}
		if paths := targets[item.module]; len(paths) > 0 {
			parent = moduleTarget(paths)
		}
		scanned := parent.parseRustSource(src.relPath, src.src, includeTests)
		if inherit {
			for _, sub := range scanned.external {
				targets[sub.path] = append(targets[sub.path], sub.target)
			}
		}
		out[item.index] = scanned
	}
	return out
}

// Multiple mutually exclusive declarations can include the same file.
// Its definitions exist on the union of the declared targets.
func moduleTarget(paths []commandTarget) commandTarget {
	if len(paths) == 1 {
		return paths[0]
	}
	t := commandTarget{features: paths[0].features}
	var guards []string
	for _, path := range paths {
		if !path.unknown && path.guard == "" {
			return t
		}
		t.unknown = t.unknown || path.unknown
		guards = append(guards, "all("+strings.Join(path.predicates, ",")+")")
	}
	return t.restrict([]rustAttr{{content: "cfg(any(" + strings.Join(guards, ",") + "))"}})
}
