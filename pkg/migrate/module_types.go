package migrate

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Scopes stay private to the scanner. Reports retain the original Rust
// expressions, even when different paths require distinct Go type names.
type rustModule struct {
	dependency      *pathPlugin
	pluginAliases   map[string]string
	pluginFunctions []pluginFunction
	conditional     bool
	commandTarget   commandTarget
	defaults        []defaultItem
	defaultVariants map[string]string
	enumNames       []string
	path            string
	imports         map[string]string
	globs           []string
}

type moduleStruct struct {
	customOutput bool // shape depends on a serde tag or an application conversion
	defaultFunc  string
	RustStruct
	scope      *rustModule
	rustName   string
	generics   map[string]bool
	parameters []rustParameter
	goName     string
	used       bool
}

type moduleEnum struct {
	RustEnum
	scope      *rustModule
	goName     string
	generics   map[string]bool
	parameters []rustParameter
	used       bool
}

type moduleAlias struct {
	parameters []rustParameter
	generics   map[string]bool
	goName     string
	RustTypeAlias
	kind  string
	scope *rustModule
}

func sourceModule(file string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(file, "src/"), ".rs")
	switch name {
	case "lib", "main", "mod", "":
		return "crate"
	}
	return "crate::" + strings.ReplaceAll(strings.TrimSuffix(name, "/mod"), "/", "::")
}

func newRustModule(path string) *rustModule {
	return &rustModule{path: path, imports: map[string]string{}}
}

func (m *rustModule) absolute(p string) string {
	first, rest, more := strings.Cut(p, "::")
	switch first {
	case "crate":
		if m.dependency != nil {
			return "crate::" + m.dependency.alias + strings.TrimPrefix(p, "crate")
		}
		return p
	case "self":
		return m.path + strings.TrimPrefix(p, "self")
	case "super":
		base := m.path
		for first == "super" {
			i := strings.LastIndex(base, "::")
			if i < 0 {
				return ""
			}
			base = base[:i]
			if !more {
				return base
			}
			p = rest
			first, rest, more = strings.Cut(p, "::")
		}
		return base + "::" + p
	}
	return m.path + "::" + p
}

var pathSeparator = regexp.MustCompile(`\s*::\s*`)

// Follow explicit module or item aliases in a call such as
// use tauri as host; use host::generate_handler as register; register![].
// A root can appear at most once in a resolvable chain.
func (m *rustModule) importedPath(s string) string {
	path := pathSeparator.ReplaceAllString(s, "::")
	for depth := 0; depth < len(m.imports); depth++ {
		name, _, _ := strings.Cut(path, "::")
		target, ok := m.imports[name]
		if !ok {
			break
		}
		root := strings.TrimPrefix(target, m.path+"::")
		path = root + path[len(name):]
		if root == name || strings.HasPrefix(root, name+"::") {
			break
		}
	}
	return path
}

func (m *rustModule) recordUse(item string) {
	item = strings.TrimSpace(strings.TrimSuffix(item, ";"))
	m.importTree("", strings.TrimPrefix(pathSeparator.ReplaceAllString(item, "::"), "::"))
}

// Expand nested imports, including a renamed type or module and {self, ...}.
func (m *rustModule) importTree(prefix, item string) {
	item = strings.TrimSpace(item)
	if i := strings.IndexByte(item, '{'); i >= 0 && strings.HasSuffix(item, "}") {
		for _, entry := range splitTopLevel(item[i+1:len(item)-1], ',') {
			m.importTree(prefix+item[:i], entry)
		}
		return
	}
	tokens := strings.Fields(item)
	if len(tokens) != 1 && (len(tokens) != 3 || tokens[1] != "as") {
		return
	}
	path := prefix + tokens[0]
	if tokens[0] == "self" && prefix != "" {
		path = strings.TrimSuffix(prefix, "::")
	}
	if strings.HasSuffix(path, "::*") {
		m.globs = append(m.globs, m.absolute(strings.TrimSuffix(path, "::*")))
		return
	}
	name := lastRustName(path)
	if len(tokens) == 3 {
		name = tokens[2]
	}
	if name != "" && name != "_" {
		m.imports[name] = m.absolute(path)
	}
}

func lastRustName(path string) string {
	if i := strings.LastIndex(path, "::"); i >= 0 {
		return path[i+2:]
	}
	return path
}

// A module imports command functions and data types through the same paths.
type rustSymbols[T any] struct {
	// Optional lookup for external types once all application links are resolved.
	terminal func(string) *T
	links    map[string]string
	paths    map[string]*T
	globs    map[string][]string
}

func newRustSymbols[T any](modules []*rustModule) rustSymbols[T] {
	idx := rustSymbols[T]{paths: map[string]*T{}, links: map[string]string{}, globs: map[string][]string{}}
	for _, m := range modules {
		idx.globs[m.path] = append(idx.globs[m.path], m.globs...)
		for name, target := range m.imports {
			idx.links[m.path+"::"+name] = target
		}
	}
	return idx
}

type moduleTypes struct {
	rustSymbols[moduleStruct]
	ipcTypes   rustSymbols[string]
	bindings   rustSymbols[string]
	duplicates map[string]bool
	instances  genericInstances
	aliases    rustSymbols[moduleAlias]
	enums      rustSymbols[moduleEnum]
	warnings   []string
}

func indexModuleTypes(raw *rawRustScan) *moduleTypes {
	// Keep the historical short name for the richest definition. Only a
	// referenced alternative needs an additional declaration in Go.
	structs := raw.structs
	sort.SliceStable(structs, func(i, j int) bool {
		a, b := structs[i], structs[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if len(a.Fields) != len(b.Fields) {
			return len(a.Fields) > len(b.Fields)
		}
		if a.SourceFile != b.SourceFile {
			return a.SourceFile < b.SourceFile
		}
		return a.Line < b.Line
	})
	reserved := map[string]bool{"MigratedBackend": true, "MigratedCommandTarget": true}
	for _, s := range structs {
		reserved[s.Name] = true
	}
	for _, a := range raw.typeAliases {
		reserved[a.Name] = true
	}
	for _, e := range raw.enums {
		reserved[e.Name] = true
	}
	idx := &moduleTypes{rustSymbols: newRustSymbols[moduleStruct](raw.modules), duplicates: map[string]bool{}}
	for i := range structs {
		s := &structs[i]
		key := s.scope.path + "::" + s.rustName
		if idx.paths[key] != nil {
			continue
		}
		idx.paths[key] = s
		s.goName = s.Name
		if i == 0 || s.Name != structs[i-1].Name {
			continue
		}
		idx.duplicates[s.rustName] = true
		mod := rustIdentToGoPascal(lastRustName(s.scope.path))
		if strings.HasPrefix(s.Name, mod) {
			parent := strings.TrimSuffix(s.scope.path, "::"+lastRustName(s.scope.path))
			mod = rustIdentToGoPascal(lastRustName(parent))
		}
		base := sanitizeGoIdent(mod+s.Name, "Migrated"+s.Name)
		name := base
		for n := 2; reserved[name]; n++ {
			name = fmt.Sprintf("%s%d", base, n)
		}
		reserved[name] = true
		s.goName = name
	}
	idx.instances.reserved = reserved
	idx.instances.templates = map[string]*genericTemplate{}
	idx.enums = newRustSymbols[moduleEnum](raw.modules)
	for i := range structs {
		s := &structs[i]
		if len(s.parameters) > 0 && s.goName != "" {
			idx.instances.templates[s.goName] = &genericTemplate{scope: s.scope, goName: s.goName, parameters: s.parameters, generics: s.generics, record: s}
		}
	}
	seen := map[string]bool{}
	for _, s := range raw.structs {
		seen[s.Name] = true
	}
	for i := range raw.enums {
		e := &raw.enums[i]
		key := e.scope.absolute(e.RustName)
		if idx.enums.paths[key] != nil {
			continue
		}
		idx.enums.paths[key] = e
		e.goName = e.Name
		if seen[e.Name] {
			prefix := rustIdentToGoPascal(lastRustName(e.scope.path))
			e.goName = idx.instances.reserve(prefix + e.Name)
		}
		seen[e.Name] = true
		if len(e.parameters) > 0 && e.Tagged != nil {
			idx.instances.templates[e.goName] = &genericTemplate{scope: e.scope, goName: e.goName, parameters: e.parameters, generics: e.generics, enum: e}
		}
	}
	return idx
}

var rustTypePath = regexp.MustCompile(`(?:r#)?[a-zA-Z_]\w*(?:::(?:r#)?[a-zA-Z_]\w*)*`)

// Follow explicit re-exports of a module or a type. A repeated link
// indicates a cycle, including one that keeps extending the path.
func (idx *rustSymbols[T]) follow(p string) *T {
	var seen map[string]bool
	for {
		if s := idx.paths[p]; s != nil {
			return s
		}
		prefix := p
		for {
			if target, ok := idx.links[prefix]; ok {
				if seen[prefix] {
					return nil
				}
				if seen == nil {
					seen = make(map[string]bool)
				}
				seen[prefix] = true
				p = target + p[len(prefix):]
				break
			}
			i := strings.LastIndex(prefix, "::")
			if i < 0 {
				if idx.terminal != nil {
					return idx.terminal(p)
				}
				return nil
			}
			prefix = prefix[:i]
		}
	}
}

func (idx *rustSymbols[T]) lookup(m *rustModule, p string) *T {
	first, _, qualified := strings.Cut(p, "::")
	full := m.absolute(p)
	if target, ok := m.imports[first]; ok {
		full = target + p[len(first):]
		qualified = true
	}
	if s := idx.follow(full); s != nil {
		return s
	}
	// A module may publish the functions of a submodule using pub use
	// foo::*. Resolve one wildcard edge. Ambiguous names remain unresolved.
	// A glob may provide a module alias on the left of a qualified
	// path too, e.g. use super::* followed by paths::LAYOUT.
	var found *T
	if qualified && m.imports[first] == "" && first != "self" && first != "super" && first != "crate" {
		for _, g := range m.globs {
			if s := idx.follow(g + "::" + p); s != nil {
				if found != nil && found != s {
					return nil
				}
				found = s
			}
		}
	}
	globs := m.globs
	if qualified {
		i := strings.LastIndex(full, "::")
		if i < 0 {
			return nil
		}
		globs = idx.globs[full[:i]]
		p = full[i+2:]
	}
	for _, g := range globs {
		if s := idx.follow(g + "::" + p); s != nil {
			if found != nil && found != s {
				return nil
			}
			found = s
		}
	}
	return found
}

func (idx *moduleTypes) qualify(m *rustModule, expr string, params map[string]bool) string {
	return rustTypePath.ReplaceAllStringFunc(pathSeparator.ReplaceAllString(expr, "::"), func(p string) string {
		if params[p] {
			return p
		}
		s := idx.lookup(m, p)
		if s != nil {
			s.used = true
			return s.goName
		}
		if e := idx.enums.lookup(m, p); e != nil {
			e.used = true
			return e.goName
		}
		if a := idx.aliases.lookup(m, p); a != nil && a.kind == "" && a.goName != "" {
			return a.goName
		}
		if kind := idx.ipcTypes.lookup(m, p); kind != nil && *kind == "JavaScriptChannelId" {
			return *kind
		}
		if path := idx.bindings.lookup(m, p); path != nil {
			return *path
		}
		if idx.duplicates[lastRustName(p)] {
			idx.warnings = append(idx.warnings, fmt.Sprintf("ambiguous struct %q in %s mapped to any", p, m.path))
			return "serde_json::Value"
		}
		return p
	})
}

// External data types share the application's import graph. Only strip
// a known local module prefix. In particular, local::Size must not pick
// up tauri::Size merely because that type occurs elsewhere.
func (idx *moduleTypes) bindingSymbols(modules []*rustModule) rustSymbols[string] {
	// A use declaration is relative to the Cargo member that declared it.
	// Do not apply an app's dependency renames inside a path plugin.
	aliases := make(map[string]map[string]string)
	for _, m := range modules {
		if m.dependency == nil && len(m.pluginAliases) != 0 {
			aliases[m.path] = m.pluginAliases
		}
	}
	names := make(map[string]*string)
	lookup := rustSymbols[string]{links: idx.links, globs: idx.globs}
	lookup.terminal = func(path string) *string {
		// newRustSymbols records every declaring scope, including modules
		// with no glob imports. The longest match owns the external path.
		for end := strings.LastIndex(path, "::"); end > 0; end = strings.LastIndex(path[:end], "::") {
			if _, ok := idx.globs[path[:end]]; !ok {
				continue
			}
			name := path[end+2:]
			root, rest, qualified := strings.Cut(name, "::")
			if !qualified {
				return nil
			}
			if actual := aliases[path[:end]][root]; actual != "" {
				name = actual + "::" + rest
			}
			if v, ok := names[name]; ok {
				return v
			}
			var value *string
			if bindingPath(name) {
				value = &name
			}
			names[name] = value
			return value
		}
		return nil
	}
	return lookup
}

// Resolve imports and re-exports before the final component of a Tauri
// IPC type can collide with an application type.
func (idx *moduleTypes) ipcSymbols(modules []*rustModule) rustSymbols[string] {
	types := newRustSymbols[string](modules)
	for _, m := range modules {
		// A user enum named Window or State is still page data.
		for _, name := range m.enumNames {
			types.paths[m.absolute(name)] = new(string)
		}
		// Tauri supplies these handles from the invocation, even when a
		// use declaration gives the type a different local name.
		for _, path := range []string{"AppHandle", "State", "Window", "Webview", "WebviewWindow", "window::Window", "webview::Webview", "webview::WebviewWindow"} {
			name := lastRustName(path)
			if key := m.absolute("tauri::" + path); idx.paths[key] == nil && idx.links[key] == "" {
				types.paths[key] = &name
			}
		}
		for _, name := range []string{"Request", "Response", "InvokeResponseBody", "Channel", "JavaScriptChannelId", "CommandScope", "GlobalScope"} {
			for _, path := range []string{"tauri::ipc::", "ipc::"} {
				if key := m.absolute(path + name); idx.paths[key] == nil && idx.links[key] == "" {
					types.paths[key] = &name
				}
			}
		}
	}
	return types
}

// Follow a type alias in its declaring module, including its imports.
// Only the outer name identifies a Tauri argument. Containers such as
// Vec<Window> must not become framework handles.
func (idx *moduleTypes) resolveIPCAliases(raw *rawRustScan) {
	idx.aliases = newRustSymbols[moduleAlias](raw.modules)
	aliases := &idx.aliases
	for i := range raw.typeAliases {
		a := &raw.typeAliases[i]
		aliases.paths[a.scope.absolute(a.RustName)] = a
	}
	var visit func(*moduleAlias) string
	visit = func(a *moduleAlias) string {
		key := a.scope.absolute(a.RustName)
		if kind := idx.ipcTypes.paths[key]; kind != nil {
			return *kind
		}
		// Publish before following the target to break alias cycles. The
		// empty kind also shadows built-in names for ordinary data aliases.
		idx.ipcTypes.paths[key] = &a.kind
		base, _, generic := strings.Cut(stripRustRefAndLifetime(a.RustTarget), "<")
		base = strings.TrimSpace(base)
		switch {
		case injectedParamKind(a.RustTarget, raw.injectedTypes, false) != "":
			a.kind = "CommandArg"
		case idx.lookup(a.scope, base) != nil:
			return ""
		default:
			if kind := idx.ipcTypes.lookup(a.scope, base); kind != nil {
				a.kind = *kind
			} else if next := aliases.lookup(a.scope, base); next != nil {
				a.kind = visit(next)
			} else if isRequestParam(base, generic) {
				a.kind = "Request"
			} else if isCommandChannel(a.RustTarget) {
				a.kind = "Channel"
			} else if isInjectedTauriParam(a.RustTarget) {
				a.kind = lastRustName(base)
			}
		}
		return a.kind
	}
	seen := map[string]bool{}
	for _, s := range raw.structs {
		seen[s.goName] = true
	}
	for _, e := range raw.enums {
		seen[e.goName] = true
	}
	for i := range raw.typeAliases {
		a := &raw.typeAliases[i]
		if visit(a) != "" {
			continue
		}
		g := &idx.instances
		if seen[a.Name] {
			prefix := rustIdentToGoPascal(lastRustName(a.scope.path))
			a.Name = g.reserve(prefix + a.Name)
		}
		seen[a.Name] = true
		a.goName = a.Name
		if len(a.parameters) == 0 {
			continue
		}
		g.templates[a.goName] = &genericTemplate{scope: a.scope, goName: a.goName, parameters: a.parameters, generics: a.generics, alias: a}
	}
}

func (idx *moduleTypes) resolve(raw *rawRustScan) {
	idx.ipcTypes = idx.ipcSymbols(raw.modules)
	idx.bindings = idx.bindingSymbols(raw.modules)
	idx.resolveIPCAliases(raw)
	for _, s := range raw.records() {
		if s.managed {
			continue
		}
		for j := range s.Fields {
			f := &s.Fields[j]
			if f.serdeModule != "" {
				f.serdeModule = s.scope.pluginPath(strings.TrimPrefix(f.serdeModule, "::"))
			}
			expr := idx.expression(s.scope, f.RustType, s.generics)
			resolveFieldType(f, expr, s.generics)
		}
	}
	for i := range raw.typeAliases {
		a := &raw.typeAliases[i]
		expr := idx.expression(a.scope, a.RustTarget, a.generics)
		a.bindingExpr = resolvedBindingExpr(expr)
		a.GoTarget, _ = MapRustType(expr)
	}
	for i := range raw.commands {
		rc := &raw.commands[i]
		cmd := &rc.cmd
		ret, result := commandSuccessType(idx.expression(rc.scope, cmd.RustReturn, nil))
		cmd.bindingExpr = resolvedBindingExpr(ret)
		cmd.ReturnsResult = result
		cmd.GoReturn = mapCommandReturnType(ret, result)
		if kind := idx.ipcTypes.lookup(rc.scope, ret); kind != nil && (*kind == "Response" || *kind == "InvokeResponseBody") {
			cmd.GoReturn = "any"
			cmd.ReturnsIPCResponse = true
		}
		for j := range rc.rawParams {
			p := &rc.rawParams[j]
			p.resolved = idx.expression(rc.scope, p.rustType, nil)
			base, _, _ := strings.Cut(stripRustRefAndLifetime(p.rustType), "<")
			base = strings.TrimSpace(base)
			p.declared = idx.lookup(rc.scope, base) != nil
			if kind := idx.ipcTypes.lookup(rc.scope, base); kind != nil && !p.declared {
				switch *kind {
				case "Channel":
					p.channel = true
				case "":
					p.declared = true
				case "AppHandle", "State", "Window", "Webview", "WebviewWindow", "CommandArg", "Request", "CommandScope", "GlobalScope":
					p.injectedKind = *kind
				}
			}
			kind := p.injectedKind
			if !p.declared && kind == "" {
				kind = injectedParamKind(p.rustType, nil, true)
			}
			if kind == "State" || isScopeKind(kind) {
				p.stateType = idx.commandStateType(rc.scope, p.rustType)
			}
		}
	}
	// A plugin configuration can be the only reference to an otherwise
	// unused record with the same short name in another module.
	for _, p := range raw.sourcePlugins {
		if p.setup != nil && p.setup.recordPath != "" {
			if rec := idx.paths[p.setup.recordPath]; rec != nil {
				rec.used = true
				p.setup.typ = rec.goName
			}
		}
	}
	for i := range raw.structs {
		s := &raw.structs[i]
		if s.used {
			s.Name = s.goName
		}
	}
	usedEnums := map[string]bool{}
	for _, e := range raw.enums {
		if e.used {
			usedEnums[e.Name] = true
		}
	}
	for i := range raw.enums {
		e := &raw.enums[i]
		if usedEnums[e.Name] && e.goName != "" {
			e.Name = e.goName
		}
	}
	raw.enums = append(raw.enums, idx.instances.enums...)
	raw.structs = append(raw.structs, idx.instances.records...)
	raw.typeAliases = append(raw.typeAliases, idx.instances.aliases...)
	sort.SliceStable(raw.structs, func(i, j int) bool { return raw.structs[i].Name < raw.structs[j].Name })
	raw.warnings = append(raw.warnings, idx.warnings...)
}
