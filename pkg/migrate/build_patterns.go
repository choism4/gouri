package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/choism4/gouri/internal/port/glob"
)

// buildACLPattern reads the static paths accepted by tauri-build's
// Attributes and AppManifest builders without executing the build script.
func buildACLPattern(dir, method string) (string, bool, error) {
	src, err := os.ReadFile(filepath.Join(dir, "build.rs"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	code := stripRustCommentsPreserveLines(string(src))
	masked := maskRustLiterals(code)
	calls, unresolved := buildMethodCalls(masked, method)
	if unresolved {
		return "", true, fmt.Errorf("build.rs: cannot identify the receiver of %s", method)
	}
	if len(calls) == 0 {
		return "", false, nil
	}
	loc := calls[0]
	end, _ := matchBalanced(masked, loc[1]-1, '(', ')')
	if len(calls) == 1 && end > loc[1] && end <= len(code) {
		arg := strings.TrimSuffix(strings.TrimSpace(code[loc[1]:end-1]), ",")
		if value, ok := buildPathValue(code, masked, arg, dir, 0); ok {
			return value, true, nil
		}
	}
	return "", true, fmt.Errorf("build.rs: cannot determine the active %s argument", method)
}

// AppManifest and InlinedPlugin both define commands and
// permissions_path_pattern. Follow the receiver, including a builder
// bound to a local name, instead of matching across unrelated statements.
func buildMethodCalls(masked, method string) ([][]int, bool) {
	calls := regexp.MustCompile(`\.\s*`+regexp.QuoteMeta(method)+`\s*\(`).FindAllStringIndex(masked, -1)
	if len(calls) == 0 || method == "capabilities_path_pattern" {
		return calls, false
	}
	types := map[string]bool{"AppManifest": true, "InlinedPlugin": false}
	if method == "plugin" || method == "plugins" {
		types = map[string]bool{"Attributes": true}
	}
	for _, m := range buildAlias.FindAllStringSubmatch(masked, -1) {
		if match, ok := types[m[1]]; ok {
			types[m[2]] = match
		}
	}
	receivers := make(map[int]bool)
	for _, loc := range rustConstructor.FindAllStringSubmatchIndex(masked, -1) {
		name := masked[loc[2]:loc[3]]
		if i := strings.LastIndex(name, "::"); i >= 0 {
			name = strings.TrimSpace(name[i+2:])
		}
		app, ok := types[name]
		if !ok {
			continue
		}
		receivers[loc[1]] = app
		if b := buildLet.FindStringSubmatch(masked[:loc[0]]); b != nil {
			for _, use := range regexp.MustCompile(`\b`+b[1]+`\b`).FindAllStringIndex(masked[loc[1]:], -1) {
				receivers[loc[1]+use[1]] = app
			}
		}
	}
	appCalls := make(map[int]bool)
	for pos, app := range receivers {
		for {
			loc := buildMethod.FindStringIndex(masked[pos:])
			if loc == nil {
				break
			}
			open := pos + loc[1] - 1
			appCalls[open] = app
			pos, _ = matchBalanced(masked, open, '(', ')')
			if pos <= open || pos >= len(masked) {
				break
			}
		}
	}
	selected := calls[:0]
	for _, call := range calls {
		app, known := appCalls[call[1]-1]
		if !known && method == "permissions_path_pattern" {
			return nil, true
		}
		if app {
			selected = append(selected, call)
		}
	}
	return selected, false
}

var (
	buildLet    = regexp.MustCompile(`\blet\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*(?::\s*[^=;{}]+)?=\s*$`)
	buildAlias  = regexp.MustCompile(`\b(AppManifest|InlinedPlugin|Attributes)\s+as\s+(\w+)`)
	buildMethod = regexp.MustCompile(`^\s*\.\s*\w+\s*\(`)
)

// The type may contain an array length, as in const NAMES: [&str; 2].
var buildStringBinding = regexp.MustCompile(`\b(?:const|static|let)\s+([A-Za-z_]\w*)\s*(?::\s*(?:[^=;{}\[]|\[[^\]{}=]*\])+)?=`)

// Only join literal fragments. The manifest directory comes from the
// selected project, never the process environment of the migration tool.
func buildPathValue(code, masked, expr, dir string, depth int) (string, bool) {
	expr = strings.TrimSpace(expr)
	if depth > 16 || expr == "" {
		return "", false
	}
	if value, ok := extractRustStringLiteral(expr); ok {
		return value, true
	}
	if strings.HasPrefix(expr, "concat!(") && strings.HasSuffix(expr, ")") {
		var path strings.Builder
		for _, part := range splitTopLevel(expr[len("concat!("):len(expr)-1], ',') {
			if strings.TrimSpace(part) == "" {
				continue
			}
			v, ok := buildPathValue(code, masked, part, dir, depth+1)
			if !ok {
				return "", false
			}
			path.WriteString(v)
		}
		return path.String(), true
	}
	if expr == `env!("CARGO_MANIFEST_DIR")` {
		abs, err := filepath.Abs(dir)
		return abs, err == nil
	}
	if !isCleanRustIdent(expr) {
		return "", false
	}
	binding, ok := buildBinding(code, masked, expr)
	if !ok {
		return "", false
	}
	return buildPathValue(code, masked, binding, dir, depth+1)
}

func buildBinding(code, masked, expr string) (string, bool) {
	var binding string
	for _, pos := range buildStringBinding.FindAllStringSubmatchIndex(masked, -1) {
		if code[pos[2]:pos[3]] != expr {
			continue
		}
		end := strings.IndexByte(masked[pos[1]:], ';')
		if end < 0 || binding != "" {
			return "", false
		}
		binding = code[pos[1] : pos[1]+end]
	}
	return strings.TrimSpace(binding), binding != ""
}

type aclInput struct {
	source string // project path relative to the manifest
	name   string // relative to the non-pattern directory
	data   []byte
}

// The upstream glob walks from the package working directory. Read its
// selected files through the project root, preserving nested file names.
func buildGlobFiles(dir, pattern string, accept func(string) bool) ([]aclInput, error) {
	return matchBuildGlob(dir, pattern, accept, true)
}

func matchBuildGlob(dir, pattern string, accept func(string) bool, read bool) ([]aclInput, error) {
	manifest, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	project, _, err := ResolveSourcePaths(manifest)
	if err != nil {
		project = manifest
	}
	if !filepath.IsAbs(pattern) {
		pattern = filepath.Join(manifest, pattern)
	}
	rel, err := filepath.Rel(project, pattern)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("build.rs: pattern %q is outside the selected project", pattern)
	}
	base := filepath.Dir(rel)
	if i := strings.IndexAny(rel, "?*["); i >= 0 {
		base = filepath.Dir(rel[:i])
	}
	matches, err := glob.Glob(filepath.Join(glob.Escape(project), rel))
	if err != nil {
		return nil, fmt.Errorf("build.rs: invalid file pattern %q: %w", rel, err)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var files []aclInput
	for _, m := range matches {
		// tauri-utils flattens glob::Paths before filtering extensions.
		if m.Err != nil {
			continue
		}
		p, err := filepath.Rel(project, m.Path)
		if err != nil {
			return nil, err
		}
		if !accept(filepath.ToSlash(p)) {
			continue
		}
		var data []byte
		if read {
			data, err = root.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", p, err)
			}
		}
		name, err := filepath.Rel(base, p)
		if err != nil || !filepath.IsLocal(name) {
			return nil, fmt.Errorf("unexpected path %q for pattern %q", p, rel)
		}
		source, err := filepath.Rel(manifest, m.Path)
		if err != nil {
			return nil, err
		}
		files = append(files, aclInput{filepath.ToSlash(source), filepath.ToSlash(name), data})
	}
	return files, nil
}
