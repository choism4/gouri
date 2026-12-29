package migrate

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

// Cargo path dependencies can carry their own permission manifest and
// guest bundle. Both are linked at build time, independently of plugin().
// Only use files inside the project. Never run a dependency's build.rs.
type pathPlugin struct {
	crate
	name, alias, dir, source string
	manifest                 map[string]any
	permissions              json.RawMessage
	global                   string
}

func (m *cargoMember) readPathPlugins(project *os.Root, dir string) {
	deps, _ := m.manifest["dependencies"].(map[string]any)
	var active map[string]crate
	for _, alias := range slices.Sorted(maps.Keys(deps)) {
		dep, _ := deps[alias].(map[string]any)
		rel, _ := dep["path"].(string)
		if rel == "" || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || dep["optional"] == true {
			continue
		}
		name, _ := dep["package"].(string)
		if name == "" {
			name = alias
		}
		plugin, ok := strings.CutPrefix(name, "tauri-plugin-")
		if !ok || strings.ContainsAny(plugin, ":_") || slices.ContainsFunc(translatedPlugins, func(p translatedPlugin) bool { return p.name == plugin }) {
			continue
		}
		if _, err := acl.ParseIdentifier(plugin + ":default"); err != nil {
			continue
		}
		base := dir
		if dep["workspace"] == true {
			base = m.lockDir
		}
		sub := filepath.Join(base, filepath.FromSlash(rel))
		if !filepath.IsLocal(sub) || sub == dir {
			continue
		}
		root, err := project.OpenRoot(sub)
		if err != nil {
			continue
		}
		pkg := readManifest(root, ".")
		fields, _ := pkg["package"].(map[string]any)
		if fields["name"] != name || fields["links"] != name {
			root.Close()
			continue
		}
		if active == nil {
			active = selectCargoFeatures(m.manifest, nil).dependencies(m.manifest, false)
		}
		source, _ := filepath.Rel(dir, sub)
		p := &pathPlugin{crate: active[name], name: plugin, alias: strings.ReplaceAll(alias, "-", "_"), dir: root.Name(), source: filepath.ToSlash(source), manifest: pkg}
		err = p.build(root, fields)
		root.Close()
		if err != nil {
			m.pathWarnings = append(m.pathWarnings, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		m.pathPlugins = append(m.pathPlugins, p)
	}
}

var pathBuildMain = regexp.MustCompile(`\bfn\s+main\s*\(\s*\)\s*(?:->[^{};]+)?\{`)
var pathBuild = regexp.MustCompile(`\btauri_plugin\s*::\s*Builder\s*::\s*new\s*\(`)

// Resolve the public tauri_plugin::Builder surface, including the
// COMMANDS constant emitted by the plugin template. If the builder is
// computed, leave it for the porter instead of guessing any command.
func (p *pathPlugin) build(root *os.Root, fields map[string]any) error {
	file, _ := fields["build"].(string)
	if file == "" {
		file = "build.rs"
	}
	if fields["build"] == false || !filepath.IsLocal(file) {
		return fmt.Errorf("no local plugin build script")
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	code := stripRustCommentsPreserveLines(string(data))
	masked := maskRustLiterals(code)
	b := aclBuildScript{p.dir, code, masked}
	sites := pathBuild.FindAllStringIndex(masked, -1)
	if len(sites) != 1 {
		return fmt.Errorf("%s: expected a single tauri_plugin::Builder", file)
	}
	start := sites[0]
	head := masked[:start[0]]
	main := pathBuildMain.FindAllStringIndex(head, -1)
	if len(main) != 1 || cfgAttribute.MatchString(head) || !pathBuildEntry(head[main[0][1]:]) {
		return fmt.Errorf("%s: conditional plugin builder", file)
	}
	pos, _ := matchBalanced(masked, start[1]-1, '(', ')')
	if pos <= start[1] || masked[pos-1] != ')' {
		return fmt.Errorf("%s: incomplete plugin builder", file)
	}
	commands, err := b.strings(code[start[1] : pos-1])
	if err != nil {
		return fmt.Errorf("%s: commands: %w", file, err)
	}
	var script string
	for {
		method := setupMethod.FindStringSubmatch(masked[pos:])
		if method == nil {
			return fmt.Errorf("%s: cannot resolve plugin builder chain", file)
		}
		open := pos + len(method[0]) - 1
		pos, _ = matchBalanced(masked, open, '(', ')')
		if pos <= open+1 || masked[pos-1] != ')' {
			return fmt.Errorf("%s: incomplete %s", file, method[1])
		}
		arg := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(code[open+1:pos-1]), ","))
		if (method[1] == "build" || method[1] == "try_build") && arg == "" {
			break
		}
		switch method[1] {
		case "android_path", "ios_path", "global_scope_schema":
			// These options produce mobile bindings or a schema for editors.
		case "global_api_script_path":
			name, ok := decodeRustString(b.value(arg))
			if !ok || !filepath.IsLocal(name) || filepath.Ext(name) != ".js" {
				return fmt.Errorf("%s: cannot determine local global API script", file)
			}
			script = filepath.FromSlash(name)
		default:
			return fmt.Errorf("%s: unrecognized plugin builder method %s", file, method[1])
		}
	}
	if script != "" {
		info, err := root.Stat(script)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%s: missing API script %s", file, script)
		}
		js, err := root.ReadFile(script)
		if err != nil {
			return err
		}
		if !utf8.Valid(js) {
			return fmt.Errorf("invalid UTF-8 in %s", script)
		}
		p.global = string(js)
	}
	inputs, err := buildGlobFiles(p.dir, "permissions/**/*", permissionFilename)
	if err != nil {
		return err
	}
	files, err := readPermissionFiles(inputs)
	if err != nil {
		return err
	}
	p.permissions, err = pluginPermissionManifest(commands, files)
	return err
}

// The build script can bind the result or define constants before the
// call. A builder inside a helper, conditional or closure need not run.
func pathBuildEntry(head string) bool {
	head = strings.TrimSpace(head)
	for head != "" {
		if let := setupLet.FindString(head); let != "" && strings.TrimSpace(head[len(let):]) == "" {
			return true
		}
		id, _ := readIdent(head, 0)
		if id != "const" && id != "use" {
			return false
		}
		next := setupTerminator(head)
		if next < 0 {
			return false
		}
		head = strings.TrimSpace(head[next+1:])
	}
	return true
}

// Only follow files reachable from the dependency's library root. Binary
// targets, examples and standalone Rust files do not declare plugin IPC.
func (p *pathPlugin) scans() ([]rawRustScan, error) {
	root, err := os.OpenRoot(p.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	lib, _ := p.manifest["lib"].(map[string]any)
	if file, _ := lib["path"].(string); file != "" && filepath.ToSlash(filepath.Clean(file)) != "src/lib.rs" {
		return nil, fmt.Errorf("custom plugin library path %q", file)
	}
	var files []rustSourceFile
	err = fs.WalkDir(root.FS(), "src", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "target" || entry.Name() == "tests" || strings.HasPrefix(entry.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".rs") || isTestRustFile(name) {
			return nil
		}
		data, err := root.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		files = append(files, rustSourceFile{relPath: name, src: string(data)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(files, func(f rustSourceFile) bool { return f.relPath == "src/lib.rs" }) {
		return nil, fmt.Errorf("missing src/lib.rs")
	}
	features := projectFeatures(cargoMember{manifest: p.manifest}, nil)
	selection := cargoFeaturesWithDefaults(p.manifest, p.features, !p.noDefaults)
	flags := selection.rustFlags(p.manifest)
	for platform := range features.flags {
		features.flags[platform] = flags
	}
	scans := scanCrateModules(files, features, false, true, p)
	for i := range scans {
		scan := &scans[i]
		// A local dependency has its own crate-level permissions. Only its
		// plugin handlers can register commands automatically.
		scan.handlers = slices.DeleteFunc(scan.handlers, func(h invokeHandler) bool { return h.plugin == nil })
		for j := range scan.commands {
			cmd := &scan.commands[j].cmd
			cmd.scopePlugin = p.name
			cmd.SourceFile = path.Join(p.source, cmd.SourceFile)
		}
	}
	return scans, nil
}
