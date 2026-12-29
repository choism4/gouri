package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/pkg/core"
)

// A dependency of a local crate can enable features of a shared crate for the
// application. Read manifests once inside the selected project. Never run
// Cargo, inspect the user's registry or load a build script.
type sourceCrate struct {
	dir, workspace string
	manifest       map[string]any
}

type cargoSources struct {
	root     *os.Root
	byDir    map[string]*sourceCrate
	unified  bool
	versions map[string]string
}

func (g *cargoSources) dependency(parent *sourceCrate, name string, fields map[string]any) *sourceCrate {
	path, _ := fields["path"].(string)
	if g.root == nil || path == "" || filepath.IsAbs(path) {
		return nil
	}
	base := parent.dir
	if fields["workspace"] == true {
		if parent.workspace == "" {
			return nil
		}
		base = parent.workspace
	}
	dir := filepath.Join(base, filepath.FromSlash(path))
	if !filepath.IsLocal(dir) {
		return nil
	}
	node, seen := g.byDir[dir]
	if !seen {
		manifest := readManifest(g.root, dir)
		lib, _ := manifest["lib"].(map[string]any)
		if manifest != nil && (g.unified || lib["proc-macro"] != true && lib["proc_macro"] != true) {
			ws, _ := resolveWorkspace(g.root, dir, manifest)
			node = &sourceCrate{dir, ws, manifest}
		}
		g.byDir[dir] = node
	}
	if node != nil {
		pkg, _ := node.manifest["package"].(map[string]any)
		if pkg["name"] == name {
			return node
		}
	}
	return nil
}

type sourceFeatures struct {
	serdejson.Features
	compression []string
}

// Tauri HTTP 2.x uses reqwest 0.12. A second reqwest version in the
// application has its own features. Prefer resolved dependency edges.
func (g *cargoSources) sharedHTTPClient(direct bool, c crate, fields map[string]any) bool {
	if fields["path"] != nil || fields["git"] != nil {
		return false
	}
	client := g.versions["tauri-plugin-http/reqwest"]
	if app := g.versions["reqwest"]; direct && client != "" && app != "" {
		return client == app
	}
	req := strings.TrimSpace(c.requirement)
	if exact, ok := strings.CutPrefix(req, "="); ok && client != "" && strings.Count(exact, ".") == 2 {
		return strings.TrimSpace(exact) == client
	}
	if client == "" {
		client = "0.12"
	}
	want := strings.SplitN(client, ".", 3)
	have := strings.SplitN(strings.TrimLeft(req, "=~^ "), ".", 3)
	return len(have) >= 2 && len(want) >= 2 && have[0] == want[0] && have[1] == want[1]
}

// Cargo combines features of each package in a dependency graph,
// including features forwarded down separate paths. Only reconsider a
// package when a new feature arrives or default features become enabled.
func (g *cargoSources) forTarget(app *sourceCrate, requested []string, target cargoTarget, build bool) (f sourceFeatures) {
	if g.unified {
		// Resolver 1 unifies build and normal dependencies, proc macros
		// and target-specific edges even for inactive platforms. Restrict
		// the union to JSON features and codecs. Plugin activation and
		// permissions still follow the actual compilation target.
		target = cargoTarget{platform: "*"}
	}
	active := map[*sourceCrate]crate{app: {features: requested}}
	queue := []*sourceCrate{app}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		c := active[node]
		s := cargoFeaturesWithDefaults(node.manifest, c.features, !c.noDefaults)
		visit := func(name string, dep crate, fields map[string]any) {
			if name == "serde_json" {
				f.PreserveOrder = f.PreserveOrder || dep.has("preserve_order")
				f.FloatRoundtrip = f.FloatRoundtrip || dep.has("float_roundtrip")
				f.ArbitraryPrecision = f.ArbitraryPrecision || dep.has("arbitrary_precision")
				return
			}
			if name == "tauri-plugin-http" || name == "reqwest" && g.sharedHTTPClient(node == app, dep, fields) {
				// Only content decoders are additive here. Never forward
				// permissions or plugin options from an unrelated crate.
				for _, key := range []string{"gzip", "deflate", "brotli", "zstd"} {
					if dep.has(key) && !slices.Contains(f.compression, key) {
						f.compression = append(f.compression, key)
					}
				}
			}
			child := g.dependency(node, name, fields)
			if child == nil || child == app {
				return
			}
			if previous, ok := active[child]; ok {
				dep = mergeCrate(previous, dep)
				if previous.noDefaults == dep.noDefaults && slices.Equal(previous.features, dep.features) {
					return
				}
			}
			active[child] = dep
			queue = append(queue, child)
		}
		// A build script starts at [build-dependencies]. The crates it
		// imports in turn use their normal [dependencies] in the host graph.
		if g.unified || !build || node != app {
			s.eachDependency(node.manifest, false, target, visit)
		}
		if g.unified || build && node == app {
			s.eachDependency(node.manifest, true, target, visit)
		}
	}
	return
}

// A local dependency can have its own target table even when the
// application's Cargo.toml has none. Workspace entries are resolved by
// loadCargoMember before this check.
func mayHaveTargetFeatures(manifest map[string]any) bool {
	if manifest["target"] != nil {
		return true
	}
	for _, section := range []string{"dependencies", "build-dependencies"} {
		deps, _ := manifest[section].(map[string]any)
		for _, spec := range deps {
			fields, _ := spec.(map[string]any)
			if path, _ := fields["path"].(string); path != "" {
				return true
			}
		}
	}
	return false
}

type sourceConditions struct {
	order, roundtrip, arbitrary string
	http                        map[cargoTarget][]string
}

func cargoFeatureConditions(root, src string, member cargoMember, configs map[string]core.Config) (result sourceConditions) {
	if member.manifest == nil {
		return result
	}
	dir, err := filepath.Rel(root, src)
	if err != nil || !filepath.IsLocal(dir) {
		return result
	}
	project, _ := os.OpenRoot(root)
	if project != nil {
		defer project.Close()
	}
	app := &sourceCrate{dir, member.lockDir, member.manifest}
	graph := cargoSources{root: project, byDir: map[string]*sourceCrate{dir: app}, unified: member.unifiedFeatures, versions: member.versions}
	var ordered, exact, precision []cargoTarget
	total := 0
	for _, platform := range tauriPlatforms {
		cfg, ok := configs[core.PlatformConfigFileName(platform)]
		if !ok {
			cfg = configs[""]
		}
		for _, arch := range cargoArchs(platform) {
			target := cargoTarget{platform: platform, arch: arch}
			total++
			f := graph.forTarget(app, cfg.Build.Features, target, false)
			if len(f.compression) > 0 {
				if result.http == nil {
					result.http = make(map[cargoTarget][]string)
				}
				result.http[target] = f.compression
			}
			if f.PreserveOrder {
				ordered = append(ordered, target)
			}
			if f.FloatRoundtrip {
				exact = append(exact, target)
			}
			if f.ArbitraryPrecision {
				precision = append(precision, target)
			}
		}
	}
	condition := func(targets []cargoTarget) string {
		if len(targets) == total {
			return "true"
		}
		return conditionForTargets(targets)
	}
	result.order, result.roundtrip, result.arbitrary = condition(ordered), condition(exact), condition(precision)
	return result
}
