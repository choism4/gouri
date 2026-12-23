// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translates the dependency parsing and workspace inheritance subset of
// cargo_toml 1.0.1 (src/cargo_toml.rs, src/inheritable.rs, src/afs.rs)
// used by tauri-build 2.7.6.

package tauribuild

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/choism4/gouri/internal/port/toml"
)

type parsedDepKind uint8

const (
	parsedDepSimple parsedDepKind = iota
	parsedDepDetailed
	parsedDepInherited
)

type parsedDep struct {
	kind     parsedDepKind
	features []string
	optional bool
	path     string
	hasPath  bool
}

type parsedTargetDeps struct {
	deps      map[string]parsedDep
	buildDeps map[string]parsedDep
	devDeps   map[string]parsedDep
}

type parsedWorkspace struct {
	dependencies map[string]parsedDep
	packageName  string
	hasPkgName   bool
}

type parsedManifest struct {
	hasPackage    bool
	packageName   string
	pkgWorkspace  string
	hasWorkspace  bool
	workspace     parsedWorkspace
	deps          map[string]parsedDep
	buildDeps     map[string]parsedDep
	devDeps       map[string]parsedDep
	targets       map[string]parsedTargetDeps
	nameInherited bool
}

// defaultManifestParser parses Cargo.toml via internal/port/toml with
// workspace dependency inheritance and strict dependency validation matching
// cargo_toml::Manifest::from_path_with_metadata.
type defaultManifestParser struct{}

func (defaultManifestParser) ParseManifest(path string) (CargoManifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CargoManifest{}, err
	}
	pm, err := parseCargoTOML(string(raw))
	if err != nil {
		return CargoManifest{}, err
	}
	if err := completeManifestFromPath(&pm, path); err != nil {
		return CargoManifest{}, err
	}
	return pm.toCargoManifest(), nil
}

func (pm *parsedManifest) toCargoManifest() CargoManifest {
	m := CargoManifest{
		PackageName:       pm.packageName,
		HasPackage:        pm.hasPackage,
		Dependencies:      toCargoDepMap(pm.deps),
		BuildDependencies: toCargoDepMap(pm.buildDeps),
	}
	if len(pm.targets) > 0 {
		m.TargetDeps = make(map[string]CargoTargetDeps, len(pm.targets))
		for k, td := range pm.targets {
			m.TargetDeps[k] = CargoTargetDeps{
				Dependencies:      toCargoDepMap(td.deps),
				BuildDependencies: toCargoDepMap(td.buildDeps),
			}
		}
	}
	return m
}

func toCargoDepMap(in map[string]parsedDep) map[string]CargoDependency {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]CargoDependency, len(in))
	for k, d := range in {
		out[k] = CargoDependency{Features: append([]string(nil), d.features...)}
	}
	return out
}

func parseCargoTOML(content string) (parsedManifest, error) {
	tbl, err := toml.Parse(content)
	if err != nil {
		return parsedManifest{}, err
	}
	var pm parsedManifest

	if pkgVal, ok := tbl.Get("package"); ok {
		pkgTbl, ok := pkgVal.(*toml.Table)
		if !ok {
			return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: [package] must be a table")
		}
		pm.hasPackage = true
		if nVal, ok := pkgTbl.Get("name"); ok {
			switch nv := nVal.(type) {
			case toml.StringValue:
				pm.packageName = string(nv)
			case *toml.Table:
				wsFlag, err := expectOptionalBool(nv, "workspace", "package.name")
				if err != nil || !wsFlag {
					return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: package.name must be a string or { workspace = true }")
				}
				pm.nameInherited = true
			default:
				return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: package.name must be a string")
			}
		}
		if wVal, ok := pkgTbl.Get("workspace"); ok {
			s, ok := wVal.(toml.StringValue)
			if !ok {
				return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: package.workspace must be a string")
			}
			pm.pkgWorkspace = string(s)
		}
	}

	if wsVal, ok := tbl.Get("workspace"); ok {
		wsTbl, ok := wsVal.(*toml.Table)
		if !ok {
			return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: [workspace] must be a table")
		}
		pm.hasWorkspace = true
		if depsVal, ok := wsTbl.Get("dependencies"); ok {
			wsDeps, err := parseDepTable(depsVal, "workspace.dependencies", false)
			if err != nil {
				return parsedManifest{}, err
			}
			pm.workspace.dependencies = wsDeps
		}
		if wpVal, ok := wsTbl.Get("package"); ok {
			wpTbl, ok := wpVal.(*toml.Table)
			if !ok {
				return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: [workspace.package] must be a table")
			}
			if nVal, ok := wpTbl.Get("name"); ok {
				s, ok := nVal.(toml.StringValue)
				if !ok {
					return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: workspace.package.name must be a string")
				}
				pm.workspace.packageName = string(s)
				pm.workspace.hasPkgName = true
			}
		}
	}

	var errParse error
	if v, ok := tbl.Get("dependencies"); ok {
		pm.deps, errParse = parseDepTable(v, "dependencies", true)
		if errParse != nil {
			return parsedManifest{}, errParse
		}
	}
	if v, ok := tbl.Get("build-dependencies"); ok {
		pm.buildDeps, errParse = parseDepTable(v, "build-dependencies", true)
		if errParse != nil {
			return parsedManifest{}, errParse
		}
	}
	if v, ok := tbl.Get("dev-dependencies"); ok {
		pm.devDeps, errParse = parseDepTable(v, "dev-dependencies", true)
		if errParse != nil {
			return parsedManifest{}, errParse
		}
	}

	if tVal, ok := tbl.Get("target"); ok {
		tTbl, ok := tVal.(*toml.Table)
		if !ok {
			return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: [target] must be a table")
		}
		pm.targets = make(map[string]parsedTargetDeps, tTbl.Len())
		for _, e := range tTbl.Entries() {
			sub, ok := e.Value.(*toml.Table)
			if !ok {
				return parsedManifest{}, fmt.Errorf("invalid Cargo.toml: target.%s must be a table", e.Key)
			}
			var td parsedTargetDeps
			if v, ok := sub.Get("dependencies"); ok {
				td.deps, errParse = parseDepTable(v, "target."+e.Key+".dependencies", true)
				if errParse != nil {
					return parsedManifest{}, errParse
				}
			}
			if v, ok := sub.Get("build-dependencies"); ok {
				td.buildDeps, errParse = parseDepTable(v, "target."+e.Key+".build-dependencies", true)
				if errParse != nil {
					return parsedManifest{}, errParse
				}
			}
			if v, ok := sub.Get("dev-dependencies"); ok {
				td.devDeps, errParse = parseDepTable(v, "target."+e.Key+".dev-dependencies", true)
				if errParse != nil {
					return parsedManifest{}, errParse
				}
			}
			pm.targets[e.Key] = td
		}
	}

	return pm, nil
}

func parseDepTable(v toml.Value, section string, allowWorkspace bool) (map[string]parsedDep, error) {
	tbl, ok := v.(*toml.Table)
	if !ok {
		return nil, fmt.Errorf("invalid Cargo.toml: %s must be a table", section)
	}
	out := make(map[string]parsedDep, tbl.Len())
	for _, e := range tbl.Entries() {
		dep, err := parseOneDep(e.Value, section+"."+e.Key, allowWorkspace)
		if err != nil {
			return nil, err
		}
		out[e.Key] = dep
	}
	return out, nil
}

func parseOneDep(v toml.Value, label string, allowWorkspace bool) (parsedDep, error) {
	switch dv := v.(type) {
	case toml.StringValue:
		return parsedDep{kind: parsedDepSimple}, nil
	case *toml.Table:
		if wsVal, hasWS := dv.Get("workspace"); hasWS {
			wsBool, ok := wsVal.(toml.BooleanValue)
			if !ok {
				return parsedDep{}, fmt.Errorf("invalid Cargo.toml: %s.workspace must be a boolean", label)
			}
			if !allowWorkspace {
				return parsedDep{}, fmt.Errorf("invalid Cargo.toml: %s cannot use workspace inheritance", label)
			}
			if !bool(wsBool) {
				return parsedDep{}, fmt.Errorf("inherited field with `workspace = false` is not allowed (%s)", label)
			}
			features, err := parseOptionalFeatures(dv, label)
			if err != nil {
				return parsedDep{}, err
			}
			opt, err := expectOptionalBool(dv, "optional", label)
			if err != nil {
				return parsedDep{}, err
			}
			if _, err := expectOptionalBool(dv, "default-features", label); err != nil {
				return parsedDep{}, err
			}
			return parsedDep{
				kind:     parsedDepInherited,
				features: features,
				optional: opt,
			}, nil
		}

		features, err := parseOptionalFeatures(dv, label)
		if err != nil {
			return parsedDep{}, err
		}
		opt, err := expectOptionalBool(dv, "optional", label)
		if err != nil {
			return parsedDep{}, err
		}
		if _, err := expectOptionalBool(dv, "default-features", label); err != nil {
			return parsedDep{}, err
		}
		depPath, hasPath, err := expectOptionalString(dv, "path", label)
		if err != nil {
			return parsedDep{}, err
		}
		for _, k := range []string{"version", "git", "branch", "tag", "rev", "package", "registry", "registry-index"} {
			if _, _, err := expectOptionalString(dv, k, label); err != nil {
				return parsedDep{}, err
			}
		}
		return parsedDep{
			kind:     parsedDepDetailed,
			features: features,
			optional: opt,
			path:     depPath,
			hasPath:  hasPath,
		}, nil
	default:
		return parsedDep{}, fmt.Errorf("invalid Cargo.toml: %s must be a version string or table, got %s", label, v.TypeName())
	}
}

func parseOptionalFeatures(tbl *toml.Table, label string) ([]string, error) {
	fv, ok := tbl.Get("features")
	if !ok {
		return nil, nil
	}
	arr, ok := fv.(*toml.ArrayValue)
	if !ok {
		return nil, fmt.Errorf("invalid type: %s, expected a sequence (%s.features)", fv.TypeName(), label)
	}
	features := make([]string, 0, len(arr.Items))
	for i, item := range arr.Items {
		s, ok := item.(toml.StringValue)
		if !ok {
			return nil, fmt.Errorf("invalid type: %s, expected a string (%s.features[%d])", item.TypeName(), label, i)
		}
		features = append(features, string(s))
	}
	return features, nil
}

func expectOptionalBool(tbl *toml.Table, key, label string) (bool, error) {
	v, ok := tbl.Get(key)
	if !ok {
		return false, nil
	}
	b, ok := v.(toml.BooleanValue)
	if !ok {
		return false, fmt.Errorf("invalid type: %s, expected a boolean (%s.%s)", v.TypeName(), label, key)
	}
	return bool(b), nil
}

func expectOptionalString(tbl *toml.Table, key, label string) (string, bool, error) {
	v, ok := tbl.Get(key)
	if !ok {
		return "", false, nil
	}
	s, ok := v.(toml.StringValue)
	if !ok {
		return "", false, fmt.Errorf("invalid type: %s, expected a string (%s.%s)", v.TypeName(), label, key)
	}
	return string(s), true, nil
}

func (pm *parsedManifest) needsWorkspaceInheritance() bool {
	if pm.nameInherited {
		return true
	}
	if anyParsedDepInherited(pm.deps) || anyParsedDepInherited(pm.buildDeps) || anyParsedDepInherited(pm.devDeps) {
		return true
	}
	for _, td := range pm.targets {
		if anyParsedDepInherited(td.deps) || anyParsedDepInherited(td.buildDeps) || anyParsedDepInherited(td.devDeps) {
			return true
		}
	}
	return false
}

func anyParsedDepInherited(m map[string]parsedDep) bool {
	for _, d := range m {
		if d.kind == parsedDepInherited {
			return true
		}
	}
	return false
}

// completeManifestFromPath translates cargo_toml::Manifest::complete_from_path
// and _inherit_workspace (src/cargo_toml.rs:347-460, 701-723).
func completeManifestFromPath(pm *parsedManifest, manifestPath string) error {
	manifestDir, ok := rustParent(manifestPath)
	if !ok {
		return fmt.Errorf("bad path: %s", manifestPath)
	}
	if manifestDir == "" {
		manifestDir = "."
	}

	if pm.hasWorkspace {
		return inheritWorkspace(pm, &pm.workspace, "")
	}
	if !pm.needsWorkspaceInheritance() {
		return nil
	}

	wsManifest, wsBasePath, err := findAndParseRootWorkspace(manifestDir, pm.pkgWorkspace)
	if err != nil {
		return err
	}
	return inheritWorkspace(pm, &wsManifest.workspace, wsBasePath)
}

func findAndParseRootWorkspace(manifestDir, hint string) (*parsedManifest, string, error) {
	if hint != "" {
		wsDir := rustJoin(manifestDir, hint)
		wsPath := rustJoin(wsDir, "Cargo.toml")
		data, err := os.ReadFile(wsPath)
		if err != nil {
			return nil, "", err
		}
		m, err := parseCargoTOML(string(data))
		if err != nil {
			return nil, "", err
		}
		if !m.hasWorkspace {
			return nil, "", fmt.Errorf("Manifest at %s was expected to be a workspace.", wsPath)
		}
		return &m, wsDir, nil
	}

	if m, p, err := findWorkspaceInAncestors(manifestDir); err == nil {
		return m, p, nil
	} else {
		sys := rustSystemFor(manifestDir)
		if sys.IsAbsolute(manifestDir) {
			return nil, "", err
		}
		abs, absErr := filepath.Abs(manifestDir)
		if absErr != nil {
			return nil, "", err
		}
		return findWorkspaceInAncestors(abs)
	}
}

func findWorkspaceInAncestors(dir string) (*parsedManifest, string, error) {
	sys := rustSystemFor(dir)
	ancs := sys.Ancestors(dir)
	if len(ancs) <= 1 {
		return nil, "", fmt.Errorf("Can't find workspace in '%s', because it has no parent directories", dir)
	}
	var lastErr error
	for _, parent := range ancs[1:] {
		p := rustJoin(parent, "Cargo.toml")
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		m, err := parseCargoTOML(string(data))
		if err != nil {
			lastErr = err
			continue
		}
		if !m.hasWorkspace {
			lastErr = fmt.Errorf("Manifest at %s was expected to be a workspace.", p)
			continue
		}
		return &m, parent, nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", fmt.Errorf("Can't find workspace in '%s/..'", dir)
}

func inheritWorkspace(pm *parsedManifest, ws *parsedWorkspace, wsBasePath string) error {
	if err := inheritDependencies(pm.deps, ws, wsBasePath); err != nil {
		return err
	}
	if err := inheritDependencies(pm.buildDeps, ws, wsBasePath); err != nil {
		return err
	}
	if err := inheritDependencies(pm.devDeps, ws, wsBasePath); err != nil {
		return err
	}

	targetKeys := make([]string, 0, len(pm.targets))
	for k := range pm.targets {
		targetKeys = append(targetKeys, k)
	}
	sort.Strings(targetKeys)
	for _, k := range targetKeys {
		td := pm.targets[k]
		if err := inheritDependencies(td.deps, ws, wsBasePath); err != nil {
			return err
		}
		if err := inheritDependencies(td.buildDeps, ws, wsBasePath); err != nil {
			return err
		}
		if err := inheritDependencies(td.devDeps, ws, wsBasePath); err != nil {
			return err
		}
		pm.targets[k] = td
	}

	if pm.nameInherited {
		if ws == nil || !ws.hasPkgName {
			return fmt.Errorf("not all fields of package have been present in workspace.package")
		}
		pm.packageName = ws.packageName
		pm.nameInherited = false
	}
	return nil
}

// inheritDependencies translates cargo_toml::inherit_dependencies
// (src/cargo_toml.rs:701-723).
func inheritDependencies(deps map[string]parsedDep, ws *parsedWorkspace, wsBasePath string) error {
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		dep := deps[key]
		if dep.kind != parsedDepInherited {
			continue
		}
		if ws == nil {
			return fmt.Errorf("workspace dependencies are missing `%s`", key)
		}
		tmpl, ok := ws.dependencies[key]
		if !ok {
			return fmt.Errorf("workspace dependencies are missing `%s`", key)
		}
		merged := parsedDep{
			kind:     parsedDepDetailed,
			features: append([]string(nil), tmpl.features...),
			optional: tmpl.optional || dep.optional,
			path:     tmpl.path,
			hasPath:  tmpl.hasPath,
		}
		if len(dep.features) > 0 {
			merged.features = append(merged.features, dep.features...)
		}
		if merged.hasPath && wsBasePath != "" {
			merged.path = rustJoin(wsBasePath, merged.path)
		}
		deps[key] = merged
	}
	return nil
}
