package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

type cargoDefaults struct {
	acl                                     *core.TauriACL
	runnerDevFeatures                       []string
	plugins, dependencies                   map[string]string
	name, version, binary, tauri, workspace string
	authors                                 []string
	description, homepage, license          string
	tauriFeatures                           *core.TauriFeatures
	tauriTargets                            map[string]core.TauriTarget
	ambiguous, trayIcon                     bool
}

func readManifest(root *os.Root, dir string) map[string]any {
	data, err := root.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return nil
	}
	value, err := tauriutils.ParseTOMLValue(string(data), "Cargo.toml")
	if err != nil {
		return nil
	}
	table, _ := value.(map[string]any)
	return table
}

// Cargo supplies metadata even when the Tauri config omits it. Read the
// manifest directly, without invoking Cargo or following a workspace outside
// the project the caller selected.
func (c translateContext) cargoDefaults(features []string) cargoDefaults {
	var out cargoDefaults
	project, err := os.OpenRoot(c.projectRoot)
	if err != nil {
		return out
	}
	defer project.Close()
	dir, err := filepath.Rel(c.projectRoot, c.srcTauriDir)
	if err != nil || !filepath.IsLocal(dir) {
		return out
	}
	src, err := project.OpenRoot(dir)
	if err != nil {
		return out
	}
	defer src.Close()
	manifest, lockDir, ws := c.cargo.manifest, c.cargo.lockDir, c.cargo.fields
	selected := selectCargoFeatures(manifest, features)
	app := &sourceCrate{dir, lockDir, manifest}
	graph := cargoSources{root: project, byDir: map[string]*sourceCrate{dir: app}, unified: c.cargo.unifiedFeatures}
	selection := func(arch string) (core.TauriTarget, bool) {
		dest := cargoTarget{platform: c.platform, arch: arch}
		value, ok := selected.tauri(manifest, dest)
		if ok {
			f := graph.forTarget(app, features, dest, false)
			value.Features.JSONPreserveOrder = f.PreserveOrder
			// generate_context! builds JSON values in the host and the
			// application builds them again when expanding the emitted code.
			value.Features.JSONConfigOrder = f.PreserveOrder && (graph.unified || graph.forTarget(app, features, dest, true).PreserveOrder)
			value.Features.JSONFloatRoundtrip = f.FloatRoundtrip
			value.Features.JSONArbitraryPrecision = f.ArbitraryPrecision
		}
		return value, ok
	}
	base, available := selection("")
	if available {
		out.trayIcon, out.tauriFeatures = base.TrayIcon, &base.Features
	}
	if mayHaveTargetFeatures(manifest) {
		for _, arch := range cargoArchs(c.platform) {
			target, ok := selection(arch)
			if ok && (!available || target != base) {
				if out.tauriTargets == nil {
					out.tauriTargets = make(map[string]core.TauriTarget)
				}
				out.tauriTargets[arch] = target
			}
		}
	}
	// tauri-cli's dev_options enables each default except the custom
	// protocol and named features that directly enable it.
	names, _ := manifest["features"].(map[string]any)
	defaults, _ := names["default"].([]any)
	for _, f := range defaults {
		name, _ := f.(string)
		children, _ := names[name].([]any)
		if name != "" && name != "tauri/custom-protocol" && !slices.Contains(children, any("tauri/custom-protocol")) {
			out.runnerDevFeatures = append(out.runnerDevFeatures, name)
		}
	}
	pkg, _ := manifest["package"].(map[string]any)
	out.name, _ = pkg["name"].(string)
	out.workspace = lockDir
	field := func(key string) any {
		if inherited, _ := pkg[key].(map[string]any); inherited["workspace"] == true {
			return ws[key]
		}
		return pkg[key]
	}
	authors, _ := field("authors").([]any)
	for _, a := range authors {
		if s, ok := a.(string); ok {
			out.authors = append(out.authors, s)
		}
	}
	out.description, _ = field("description").(string)
	out.homepage, _ = field("homepage").(string)
	out.license, _ = field("license").(string)
	version, _ := field("version").(string)
	out.version, _ = tauriutils.ParseSemver(version)
	out.tauri = c.cargo.versions["tauri"]
	// Only a source build with an identified build script version has a
	// known manifest set. Missing or ambiguous plugin versions do not
	// imply that a dependency was absent.
	if version := c.cargo.versions["tauri-build"]; version != "" && out.tauri != "" {
		deps := selected.dependenciesFor(manifest, false, cargoTarget{platform: c.platform})
		out.acl = &core.TauriACL{BuildVersion: version, Plugins: permissionPlugins(deps)}
	}
	// Package names in the lock are canonical even for an aliased or
	// inherited dependency. Keep only linked plugins on the selected OS.
	archs := cargoArchs(c.platform)
	if len(archs) == 0 || manifest["target"] == nil {
		archs = []string{""}
	}
	for _, arch := range archs {
		deps := selected.dependenciesFor(manifest, false, cargoTarget{platform: c.platform, arch: arch})
		if out.acl != nil && arch != "" {
			if names := permissionPlugins(deps); !slices.Equal(out.acl.Plugins, names) {
				if out.acl.TargetPlugins == nil {
					out.acl.TargetPlugins = make(map[string][]string)
				}
				out.acl.TargetPlugins[arch] = names
			}
		}
		for _, plugin := range translatedPlugins {
			name := "tauri-plugin-" + plugin.name
			if _, ok := deps[name]; !ok {
				continue
			}
			if version := c.cargo.versions[name]; version != "" {
				if out.plugins == nil {
					out.plugins = make(map[string]string)
				}
				out.plugins[plugin.name] = version
			}
		}
	}
	for _, lib := range trackedLibraries {
		if plugin, ok := strings.CutPrefix(lib.parent, "tauri-plugin-"); ok && out.plugins[plugin] == "" {
			continue
		}
		key := lib.parent + "/" + lib.path
		if v := c.cargo.versions[key]; v != "" {
			if out.dependencies == nil {
				out.dependencies = make(map[string]string)
			}
			out.dependencies[key] = v
		}
	}
	if out.name != "" {
		preferred, _ := pkg["default-run"].(string)
		bins, _ := manifest["bin"].([]any)
		out.binary = selectCargoBinary(src, out.name, preferred, bins, features)
		out.ambiguous = out.binary == ""
	}
	return out
}

// Cargo passes links metadata from direct dependencies to the build
// script even when the plugin is not registered by the application.
func permissionPlugins(deps map[string]crate) []string {
	names := []string{}
	for name := range deps {
		if plugin, ok := strings.CutPrefix(name, "tauri-plugin-"); ok {
			names = append(names, plugin)
		}
	}
	slices.Sort(names)
	return names
}

// Resolve features of the tauri dependency, including renamed crates.
func (s cargoSelection) tauri(manifest map[string]any, dest cargoTarget) (core.TauriTarget, bool) {
	deps := s.dependenciesFor(manifest, false, dest)
	c, ok := deps["tauri"]
	if !ok {
		// Forwarded features can be explicit even without a local dependencies table.
		if _, listed := manifest["dependencies"].(map[string]any); listed || !s.enabled["tauri"] {
			return core.TauriTarget{}, false
		}
		c.features = s.forwarded["tauri"]
	}
	return core.TauriTarget{TrayIcon: c.has("tray-icon"), Features: core.TauriFeatures{
		Unstable: c.has("unstable"), Devtools: c.has("devtools"),
		ImagePNG: c.has("image-png"), ImageICO: c.has("image-ico"),
		WebviewDataURL: c.has("webview-data-url"), URLPattern: c.has("url-pattern"), MacOSProxy: c.has("macos-proxy"),
		ConfigJSON5: configJSON5(c, deps["tauri-macros"], s.dependenciesFor(manifest, true, dest)),
	}}, true
}

// The macros and the build script share the host copy of tauri-utils.
// A direct runtime dependency on tauri-utils does not enable JSON5 there.
func configJSON5(tauri, macros crate, build map[string]crate) bool {
	return tauri.has("config-json5") || macros.has("config-json5") ||
		build["tauri-build"].has("config-json5") || build["tauri-utils"].has("config-json5") ||
		build["tauri-codegen"].has("config-json5")
}

// resolveWorkspace expands the member's dependency tables and returns the
// matching workspace package fields. The member is a private parse tree.
func resolveWorkspace(project *os.Root, dir string, member map[string]any) (string, map[string]any) {
	pkg, _ := member["package"].(map[string]any)
	name, _ := pkg["workspace"].(string)
	lockDir, ws := cargoWorkspace(project, dir, name)
	shared, _ := ws["dependencies"].(map[string]any)
	if len(shared) != 0 {
		inheritCargoDependencies(member, shared)
	}
	fields, _ := ws["package"].(map[string]any)
	return lockDir, fields
}

// Plugin generation and capability selection use the same Cargo feature
// sources as config translation, including workspace dependency aliases.
func projectCrates(srcTauriDir string, requested []string, build bool) map[string]crate {
	abs, err := filepath.Abs(srcTauriDir)
	if err != nil {
		return nil
	}
	root, _, err := ResolveSourcePaths(abs)
	if err != nil {
		root = abs
	}
	member := loadCargoMember(root, abs)
	return selectCargoFeatures(member.manifest, requested).dependencies(member.manifest, build)
}

type cargoMember struct {
	pathPlugins      []*pathPlugin
	pathWarnings     []string
	versions         map[string]string
	manifest, fields map[string]any
	lockDir          string
	unifiedFeatures  bool // workspace uses Cargo resolver 1
}

func loadCargoMember(root, abs string) cargoMember {
	dir, err := filepath.Rel(root, abs)
	if err != nil || !filepath.IsLocal(dir) {
		return cargoMember{}
	}
	project, err := os.OpenRoot(root)
	if err != nil {
		return cargoMember{}
	}
	defer project.Close()
	src, err := project.OpenRoot(dir)
	if err != nil {
		return cargoMember{}
	}
	defer src.Close()
	manifest := readManifest(src, ".")
	lockDir, fields := resolveWorkspace(project, dir, manifest)
	rootManifest := manifest
	if manifest != nil && lockDir != "" && lockDir != dir {
		// Cargo ignores profiles and resolver settings in workspace members.
		rootManifest = readManifest(project, lockDir)
		manifest["profile"] = rootManifest["profile"]
	}
	member := cargoMember{manifest: manifest, lockDir: lockDir, fields: fields, unifiedFeatures: cargoResolverOne(rootManifest)}
	member.versions = lockedVersions(project, member)
	member.readPathPlugins(project, dir)
	return member
}

// Resolver selection belongs to the workspace root. A virtual workspace
// has no root edition to infer it from. Cargo defaults it to resolver 1.
func cargoResolverOne(root map[string]any) bool {
	if root == nil {
		return false
	}
	ws, _ := root["workspace"].(map[string]any)
	pkg, _ := root["package"].(map[string]any)
	for _, table := range []map[string]any{ws, pkg} {
		if resolver, ok := table["resolver"].(string); ok {
			return resolver == "1"
		}
	}
	if pkg == nil {
		return ws != nil
	}
	edition, _ := pkg["edition"].(string)
	if inherit, _ := pkg["edition"].(map[string]any); inherit["workspace"] == true {
		defaults, _ := ws["package"].(map[string]any)
		edition, _ = defaults["edition"].(string)
	}
	return edition == "" || edition == "2015" || edition == "2018"
}

func cargoWorkspace(root *os.Root, dir, workspace string) (string, map[string]any) {
	local := dir
	if workspace != "" {
		local = ""
		if filepath.IsAbs(workspace) {
			return "", nil
		}
		dir = filepath.Join(dir, filepath.FromSlash(workspace))
	}
	for filepath.IsLocal(dir) {
		ws, ok := readManifest(root, dir)["workspace"].(map[string]any)
		if ok {
			return dir, ws
		}
		if workspace != "" || dir == "." {
			break
		}
		dir = filepath.Dir(dir)
	}
	return local, nil
}

// The CLI uses cargo metadata's target_directory for useLocalToolsDir.
// Read only the selected project's Cargo configs, nearest first. Relative
// build.target-dir paths are relative to the parent of .cargo, whereas
// environment overrides are resolved at build time against src-tauri.
func (c translateContext) cargoTargetDir(workspace string) string {
	if c.projectRoot == "" || c.srcTauriDir == "" {
		return ""
	}
	root, err := os.OpenRoot(c.projectRoot)
	if err != nil {
		return ""
	}
	defer root.Close()
	dir, err := filepath.Rel(c.projectRoot, c.srcTauriDir)
	if err != nil || !filepath.IsLocal(dir) {
		return ""
	}
	relative := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.ToSlash(p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "target" {
			return ""
		}
		return filepath.ToSlash(rel)
	}
	for parent := dir; ; parent = filepath.Dir(parent) {
		for _, name := range []string{"config", "config.toml"} {
			file := filepath.Join(parent, ".cargo", name)
			data, err := root.ReadFile(file)
			if err != nil {
				continue
			}
			value, _ := tauriutils.ParseTOMLValue(string(data), file)
			toml, _ := value.(map[string]any)
			build, _ := toml["build"].(map[string]any)
			if target, _ := build["target-dir"].(string); target != "" {
				target = filepath.FromSlash(target)
				if filepath.IsAbs(target) {
					return filepath.ToSlash(target)
				}
				return relative(filepath.Join(parent, target))
			}
			break // Cargo prefers the extensionless file when both exist.
		}
		if parent == "." {
			break
		}
	}
	if workspace != "" {
		return relative(filepath.Join(workspace, "target"))
	}
	return ""
}

// Mirror tauri-cli's get_binaries: an explicit main target wins, then
// default-run, then the only remaining binary. Never guess between targets.
func selectCargoBinary(src *os.Root, name, preferred string, bins []any, features []string) string {
	targets := map[string]bool{}
	paths := map[string]bool{}
declared:
	for _, value := range bins {
		bin, _ := value.(map[string]any)
		requires, _ := bin["required-features"].([]any)
		for _, v := range requires {
			f, _ := v.(string)
			if !slices.Contains(features, f) {
				continue declared
			}
		}
		filename, _ := bin["filename"].(string)
		target, _ := bin["name"].(string)
		target = firstNonEmpty(filename, target)
		if target == "" {
			continue
		}
		if target == name || target == preferred {
			return target
		}
		targets[target] = true
		if path, ok := bin["path"].(string); ok {
			paths[filepath.Clean(filepath.FromSlash(path))] = true
		}
	}
	if preferred != "" {
		return preferred
	}
	add := func(target, path string) {
		if targets[target] || paths[path] {
			return
		}
		if info, err := src.Stat(path); err == nil && info.Mode().IsRegular() {
			targets[target] = true
		}
	}
	add(name, filepath.Join("src", "main.rs"))
	if dir, err := src.Open(filepath.Join("src", "bin")); err == nil {
		entries, _ := dir.ReadDir(-1)
		dir.Close()
		for _, entry := range entries {
			path := filepath.Join("src", "bin", entry.Name())
			if entry.IsDir() {
				add(entry.Name(), filepath.Join(path, "main.rs"))
			} else if stem, ok := strings.CutSuffix(entry.Name(), ".rs"); ok {
				add(stem, path)
			}
		}
	}
	switch len(targets) {
	case 0:
		return name
	case 1:
		for target := range targets {
			return target
		}
	}
	return ""
}
