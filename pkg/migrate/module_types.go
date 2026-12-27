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
	path     string
	commands map[string]bool
	imports  map[string]string
	globs    []string
}

type moduleStruct struct {
	RustStruct
	scope    *rustModule
	rustName string
	generics map[string]bool
	goName   string
	used     bool
}

type moduleAlias struct {
	RustTypeAlias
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
	return &rustModule{path: path, commands: map[string]bool{}, imports: map[string]string{}}
}

func (m *rustModule) absolute(p string) string {
	first, rest, more := strings.Cut(p, "::")
	switch first {
	case "crate":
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

func (m *rustModule) recordUse(item string) {
	recordCommandImports(m.commands, item)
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

type moduleTypes struct {
	links      map[string]string
	paths      map[string]*moduleStruct
	duplicates map[string]bool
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
	idx := &moduleTypes{paths: map[string]*moduleStruct{}, duplicates: map[string]bool{}, links: map[string]string{}}
	for _, m := range raw.modules {
		for name, target := range m.imports {
			idx.links[m.path+"::"+name] = target
		}
	}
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
	return idx
}

var rustTypePath = regexp.MustCompile(`(?:r#)?[a-zA-Z_]\w*(?:::(?:r#)?[a-zA-Z_]\w*)*`)

// Follow explicit re-exports of a module or a type. A repeated link
// indicates a cycle, including one that keeps extending the path.
func (idx *moduleTypes) follow(p string) *moduleStruct {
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
				return nil
			}
			prefix = prefix[:i]
		}
	}
}

func (idx *moduleTypes) lookup(m *rustModule, p string) *moduleStruct {
	first, _, more := strings.Cut(p, "::")
	if target, ok := m.imports[first]; ok {
		return idx.follow(target + p[len(first):])
	}
	if s := idx.follow(m.absolute(p)); s != nil {
		return s
	}
	if more || first == "crate" || first == "self" || first == "super" {
		return nil
	}
	var found *moduleStruct
	for _, g := range m.globs {
		if s := idx.follow(g + "::" + p); s != nil {
			if found != nil && found != s {
				return nil
			}
			found = s
		}
	}
	return found
}

func (idx *moduleTypes) expression(m *rustModule, expr string, params map[string]bool) string {
	return rustTypePath.ReplaceAllStringFunc(pathSeparator.ReplaceAllString(expr, "::"), func(p string) string {
		if params[p] {
			return p
		}
		s := idx.lookup(m, p)
		if s != nil {
			s.used = true
			return s.goName
		}
		if idx.duplicates[lastRustName(p)] {
			idx.warnings = append(idx.warnings, fmt.Sprintf("ambiguous struct %q in %s mapped to any", p, m.path))
			return "serde_json::Value"
		}
		return p
	})
}

func (idx *moduleTypes) resolve(raw *rawRustScan) {
	for i := range raw.structs {
		s := &raw.structs[i]
		for j := range s.Fields {
			f := &s.Fields[j]
			expr := idx.expression(s.scope, f.RustType, s.generics)
			f.GoType, f.Optional = mapRustTypeWithGenerics(expr, s.generics)
			if f.GoType == "" || !IsValidGoType(f.GoType) {
				f.GoType = "any"
			}
		}
	}
	for i := range raw.typeAliases {
		a := &raw.typeAliases[i]
		a.GoTarget, _ = MapRustType(idx.expression(a.scope, a.RustTarget, nil))
	}
	for i := range raw.commands {
		rc := &raw.commands[i]
		cmd := &rc.cmd
		cmd.GoReturn, cmd.ReturnsResult = mapCommandReturnType(idx.expression(rc.scope, cmd.RustReturn, nil))
		for j := range rc.rawParams {
			p := &rc.rawParams[j]
			p.resolved = idx.expression(rc.scope, p.rustType, nil)
		}
	}
	for i := range raw.structs {
		s := &raw.structs[i]
		if s.used {
			s.Name = s.goName
		}
	}
	sort.SliceStable(raw.structs, func(i, j int) bool { return raw.structs[i].Name < raw.structs[j].Name })
	raw.warnings = append(raw.warnings, idx.warnings...)
}
