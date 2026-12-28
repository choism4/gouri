package migrate

import (
	"path"
	"strings"
)

type moduleDeclaration struct {
	name     string
	source   string // literal #[path] if present
	target   commandTarget
	testOnly bool
}

// A cfg_attr can introduce several attributes, including another cfg_attr.
// Keep the original Rust predicate so target overlap and emitted Go guards
// use the same feature and platform decisions.
func visitRustAttr(raw, when string, visit func(when, attr string)) {
	name, args, ok := strings.Cut(raw, "(")
	if !ok || strings.TrimSpace(name) != "cfg_attr" {
		visit(when, strings.TrimSpace(raw))
		return
	}
	args, ok = strings.CutSuffix(strings.TrimSpace(args), ")")
	if !ok {
		return
	}
	parts := splitTopLevel(args, ',')
	if len(parts) < 2 {
		return
	}
	pred := strings.TrimSpace(parts[0])
	if when != "" {
		pred = "all(" + when + "," + pred + ")"
	}
	for _, part := range parts[1:] {
		if part = strings.TrimSpace(part); part != "" {
			visitRustAttr(part, pred, visit)
		}
	}
}

// A conditional path replaces Rust's default module lookup only while its
// predicate holds. Resolve both choices even on a different migration host.
func (m *rustModule) externalModules(name string, attrs []rustAttr) []moduleDeclaration {
	base := moduleDeclaration{name: m.path + "::" + name, target: m.commandTarget.restrict(attrs), testOnly: hasCfgTest(attrs)}
	fallback := base
	var choices []moduleDeclaration
	for _, a := range attrs {
		visitRustAttr(a.content, "", func(when, attr string) {
			key, raw, ok := strings.Cut(attr, "=")
			if !ok || strings.TrimSpace(key) != "path" {
				return
			}
			source, ok := extractRustStringLiteral(raw)
			if !ok || source == "" {
				return
			}
			if when == "" {
				fallback.source = source
				return
			}
			sub := base
			sub.source = source
			sub.target = sub.target.restrict([]rustAttr{{content: "cfg(" + when + ")"}})
			choices = append(choices, sub)
			fallback.target = fallback.target.restrict([]rustAttr{{content: "cfg(not(" + when + "))"}})
		})
	}
	return append(choices, fallback)
}

// Resolve against files the caller already scanned. A path attribute
// neither reads another file nor expands the selected source directory.
func (sub moduleDeclaration) file(files map[string]int, parent, module string) (int, bool) {
	base := path.Dir(parent)
	child := strings.TrimPrefix(sub.name, module+"::")
	child = strings.ReplaceAll(child, "::", "/")
	if sub.source != "" && !strings.Contains(child, "/") {
		i, ok := files[path.Join(base, sub.source)]
		return i, ok
	}
	switch file := path.Base(parent); file {
	case "main.rs", "lib.rs", "mod.rs":
	default:
		base = path.Join(base, strings.TrimSuffix(file, ".rs"))
	}
	if sub.source != "" {
		i, ok := files[path.Join(base, path.Dir(child), sub.source)]
		return i, ok
	}
	stem := path.Join(base, child)
	if i, ok := files[stem+".rs"]; ok {
		return i, true
	}
	i, ok := files[path.Join(stem, "mod.rs")]
	return i, ok
}

// Visit mod declarations before their source files. Keep original file
// order when merging for stable type aliases and command names.
func scanModuleFiles(files []rustSourceFile, features rustFeatures, includeTests, inherit bool) []rawRustScan {
	out := make([]rawRustScan, len(files))
	known := map[string]int{}
	queue := make([]int, 0, len(files))
	declarations := make([][]moduleDeclaration, len(files))
	for i, f := range files {
		known[f.relPath] = i
		if !inherit || sourceModule(f.relPath) == "crate" {
			queue = append(queue, i)
		}
	}
	// Keep scanning standalone source trees that don't have lib.rs or main.rs.
	// A file can be referenced from more than one crate root. Parse it once.
	seen := make([]bool, len(files))
	for next := 0; len(queue) > 0 || next < len(files); {
		var i int
		if len(queue) > 0 {
			i, queue = queue[0], queue[1:]
		} else {
			i = next
			next++
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		src := files[i]
		module := sourceModule(src.relPath)
		parent := commandTarget{features: features}
		testOnly := false
		if decls := declarations[i]; len(decls) > 0 {
			module = decls[0].name
			var targets []commandTarget
			for _, d := range decls {
				if !d.testOnly {
					targets = append(targets, d.target)
				}
			}
			testOnly = len(targets) == 0
			if !testOnly {
				parent = moduleTarget(targets)
			}
		}
		scan := parent.parseRustSource(src.relPath, src.src, module, includeTests)
		if inherit {
			for _, sub := range scan.external {
				child, ok := sub.file(known, src.relPath, module)
				if !ok {
					continue
				}
				sub.testOnly = sub.testOnly || testOnly
				declarations[child] = append(declarations[child], sub)
				if len(declarations[child]) == 1 {
					queue = append(queue, child)
				}
			}
		}
		if !testOnly {
			out[i] = scan
		}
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
