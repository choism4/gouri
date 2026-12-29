package migrate

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/appacl"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
)

type aclBuildScript struct{ dir, code, masked string }

// InlinedPlugin is declared on tauri_build::Attributes, independently of
// Cargo dependencies and of runtime registrations on tauri::Builder.
func scanInlinedPlugins(dir string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(filepath.Join(dir, "build.rs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	code := stripRustCommentsPreserveLines(string(data))
	b := aclBuildScript{dir, code, maskRustLiterals(code)}
	// Attributes::plugin inserts one entry, Attributes::plugins extends
	// the same map. Preserve source order across both methods.
	calls, _ := buildMethodCalls(b.masked, "plugin")
	many, _ := buildMethodCalls(b.masked, "plugins")
	calls = append(calls, many...)
	slices.SortFunc(calls, func(a, b []int) int { return cmp.Compare(a[0], b[0]) })
	var declarations []string
	for _, loc := range calls {
		method := strings.TrimSpace(b.masked[loc[0]+1 : loc[1]-1])
		end, _ := matchBalanced(b.masked, loc[1]-1, '(', ')')
		if end <= loc[1] || b.masked[end-1] != ')' {
			return nil, fmt.Errorf("build.rs: incomplete Attributes::%s", method)
		}
		args := strings.TrimSpace(code[loc[1] : end-1])
		if method == "plugin" {
			declarations = append(declarations, args)
			continue
		}
		items, ok := b.list(args)
		if !ok {
			return nil, fmt.Errorf("build.rs: cannot determine Attributes::plugins list")
		}
		for _, item := range items {
			item = b.value(item)
			if !strings.HasPrefix(item, "(") || !strings.HasSuffix(item, ")") {
				return nil, fmt.Errorf("build.rs: expected plugin name and definition")
			}
			declarations = append(declarations, item[1:len(item)-1])
		}
	}
	if len(declarations) == 0 {
		return nil, nil
	}
	builders := make(map[string]string)
	for _, decl := range declarations {
		parts := inlineArgs(decl)
		if len(parts) != 2 {
			return nil, fmt.Errorf("build.rs: expected plugin name and definition")
		}
		name, ok := buildPathValue(code, b.masked, parts[0], dir, 0)
		if _, err := acl.ParseIdentifier(name + ":default"); !ok || err != nil || strings.Contains(name, ":") || name == "core" {
			return nil, fmt.Errorf("build.rs: invalid inlined plugin name %q", parts[0])
		}
		builders[name] = parts[1]
	}
	out := make(map[string]json.RawMessage, len(builders))
	for _, name := range slices.Sorted(maps.Keys(builders)) {
		manifest, err := b.manifest(name, builders[name])
		if err != nil {
			return nil, fmt.Errorf("build.rs: inlined plugin %q: %w", name, err)
		}
		out[name] = manifest
	}
	return out, nil
}

func inlineArgs(s string) []string {
	parts := splitTopLevel(s, ',')
	for i, v := range parts {
		parts[i] = strings.TrimSpace(v)
	}
	return slices.DeleteFunc(parts, func(v string) bool { return v == "" })
}

func (b aclBuildScript) value(expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	for depth := 0; depth < 16 && isCleanRustIdent(expr); depth++ {
		v, ok := buildBinding(b.code, b.masked, expr)
		if !ok {
			break
		}
		expr = v
	}
	return expr
}

func (b aclBuildScript) list(expr string) ([]string, bool) {
	expr = b.value(expr)
	expr = b.value(strings.TrimPrefix(expr, "&"))
	expr = strings.TrimSpace(strings.TrimPrefix(expr, "vec!"))
	if !strings.HasPrefix(expr, "[") || !strings.HasSuffix(expr, "]") {
		return nil, false
	}
	return inlineArgs(expr[1 : len(expr)-1]), true
}

func (b aclBuildScript) strings(expr string) ([]string, error) {
	args, ok := b.list(expr)
	if !ok {
		return nil, fmt.Errorf("expected a static string list")
	}
	out := make([]string, len(args))
	for i, expr := range args {
		v, ok := buildPathValue(b.code, b.masked, expr, b.dir, 0)
		if !ok {
			return nil, fmt.Errorf("expected a string at position %d", i)
		}
		out[i] = v
	}
	return out, nil
}

// Stop at the first unknown expression. Guessing a permission or treating a
// plugin's files as application permissions can change command access.
func (b aclBuildScript) manifest(name, expr string) (json.RawMessage, error) {
	expr = b.value(expr)
	// A partially configured builder can be bound to a local name
	// before more methods are chained at registration.
	for depth := 0; depth < 16; depth++ {
		receiver, tail, chained := strings.Cut(expr, ".")
		name := strings.TrimSpace(receiver)
		if !chained || !isCleanRustIdent(name) {
			break
		}
		value := b.value(name)
		if value == name {
			break
		}
		expr = value + "." + tail
	}
	masked := maskRustLiterals(expr)
	start := rustConstructor.FindStringSubmatchIndex(masked)
	if start == nil || start[0] != 0 {
		return nil, fmt.Errorf("expected an InlinedPlugin builder")
	}
	constructor := strings.TrimSpace(masked[start[2]:start[3]])
	if i := strings.LastIndex(constructor, "::"); i >= 0 {
		constructor = strings.TrimSpace(constructor[i+2:])
	}
	if constructor != "InlinedPlugin" && !slices.ContainsFunc(buildAlias.FindAllStringSubmatch(b.masked, -1), func(alias []string) bool { return alias[1] == "InlinedPlugin" && alias[2] == constructor }) {
		return nil, fmt.Errorf("unrecognized builder %q", constructor)
	}
	var commands []string
	var defaultRule string
	pattern := "permissions/" + name + "/**/*"
	for pos := start[1]; pos < len(masked); {
		loc := buildMethod.FindStringIndex(masked[pos:])
		if loc == nil {
			return nil, fmt.Errorf("expected a builder method")
		}
		open := pos + loc[1] - 1
		method := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(masked[pos:open]), "."))
		end, _ := matchBalanced(masked, open, '(', ')')
		if end <= open+1 || masked[end-1] != ')' {
			return nil, fmt.Errorf("incomplete %s", method)
		}
		arg := b.value(expr[open+1 : end-1])
		switch method {
		case "commands":
			list, err := b.strings(arg)
			if err != nil {
				return nil, fmt.Errorf("commands: %w", err)
			}
			commands = list
		case "default_permission":
			defaultRule = arg
		case "permissions_path_pattern":
			path, ok := buildPathValue(b.code, b.masked, arg, b.dir, 0)
			if !ok {
				return nil, fmt.Errorf("cannot determine permissions_path_pattern")
			}
			pattern = path
		default:
			return nil, fmt.Errorf("unrecognized InlinedPlugin method %q", method)
		}
		pos = end
	}
	inputs, err := buildGlobFiles(b.dir, pattern, permissionFilename)
	if err != nil {
		return nil, err
	}
	files, err := readPermissionFiles(inputs)
	if err != nil {
		return nil, err
	}
	if len(commands) != 0 && defaultRule != "" {
		ids, err := b.defaultPermissions(commands, defaultRule)
		if err != nil {
			return nil, err
		}
		generated, err := json.Marshal(acl.PermissionFile{Default: &acl.DefaultPermission{Permissions: ids}})
		if err != nil {
			return nil, err
		}
		files = append([]json.RawMessage{generated}, files...)
	}
	return pluginPermissionManifest(commands, files)
}
func pluginPermissionManifest(commands []string, files []json.RawMessage) (json.RawMessage, error) {
	manifest, err := appacl.Manifest(commands, files)
	if err != nil {
		return nil, err
	}
	if manifest == nil {
		empty := acl.NewManifest(nil, nil)
		manifest = &empty
	}
	return json.Marshal(manifest)
}

func (b aclBuildScript) defaultPermissions(commands []string, rule string) ([]string, error) {
	kind, args, call := strings.Cut(rule, "(")
	if i := strings.LastIndex(kind, "::"); i >= 0 {
		kind = kind[i+2:]
	}
	switch strings.TrimSpace(kind) {
	case "AllowAllCommands":
		if !call {
			ids := make([]string, len(commands))
			for i, cmd := range commands {
				ids[i] = "allow-" + strings.ReplaceAll(cmd, "_", "-")
			}
			return ids, nil
		}
	case "Allow":
		if call && strings.HasSuffix(args, ")") {
			return b.strings(strings.TrimSuffix(args, ")"))
		}
	}
	return nil, fmt.Errorf("cannot determine default_permission")
}
