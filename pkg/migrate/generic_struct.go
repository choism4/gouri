package migrate

import (
	"fmt"
	"slices"
	"strings"
)

// Go's uint can stand for both u8 and u16. A single generic Go struct
// would lose that distinction in the field decoder. Materialize the
// concrete records actually named by Rust and retain their Serde names.
type structInstances struct {
	templates map[string]*moduleStruct
	reserved  map[string]bool
	names     map[string]string
	active    map[string]bool
	records   []moduleStruct
}

func (idx *moduleTypes) expression(m *rustModule, expr string, params map[string]bool) string {
	resolved := idx.qualify(m, expr, params)
	if len(params) > 0 {
		return resolved
	}
	return idx.instantiate(resolved)
}

// Resolve the caller's imports before substituting its type arguments.
// Leave other containers intact so the ordinary Vec, Option, tuple and
// result handling also applies around the generated type.
func (idx *moduleTypes) instantiate(expr string) string {
	g := &idx.instances
	if len(g.templates) == 0 || !strings.Contains(expr, "<") {
		return expr
	}
	var b strings.Builder
	start := 0
	for pos := 0; pos < len(expr); {
		loc := rustTypePath.FindStringIndex(expr[pos:])
		if loc == nil {
			break
		}
		begin := pos + loc[0]
		pos += loc[1]
		src := g.templates[expr[begin:pos]]
		if src == nil {
			continue
		}
		open := skipSpacesAndNewlines(expr, pos)
		if open >= len(expr) || expr[open] != '<' {
			continue
		}
		end, _ := matchBalanced(expr, open, '<', '>')
		if end <= open+1 || expr[end-1] != '>' {
			continue
		}
		var args []string
		for _, raw := range splitTopLevel(expr[open+1:end-1], ',') {
			arg := strings.TrimSpace(raw)
			if arg != "" && !strings.HasPrefix(arg, "'") {
				args = append(args, arg)
			}
		}
		if len(args) != len(src.parameters) {
			continue
		}
		for i, a := range args {
			args[i] = idx.instantiate(a)
		}
		b.WriteString(expr[start:begin])
		b.WriteString(idx.instance(src, args))
		start, pos = end, end
	}
	if start == 0 {
		return expr
	}
	b.WriteString(expr[start:])
	return b.String()
}

func (idx *moduleTypes) instance(src *moduleStruct, args []string) string {
	g := &idx.instances
	key := src.goName + "<" + strings.Join(args, ",") + ">"
	if name, ok := g.names[key]; ok {
		return name
	}
	if g.active[src.goName] {
		// A recursive reference using the same arguments hits the cache.
		// A type which keeps changing its own arguments is not finite.
		idx.warnings = append(idx.warnings, fmt.Sprintf("cannot expand recursive generic %s", key))
		return "serde_json::Value"
	}
	if g.names == nil {
		g.names = map[string]string{}
		g.active = map[string]bool{}
	}
	g.active[src.goName] = true
	defer delete(g.active, src.goName)
	values := make(map[string]string, len(args))
	base := src.goName
	for i, arg := range args {
		values[src.parameters[i]] = arg
		for _, id := range rustTypePath.FindAllString(arg, -1) {
			base += rustIdentToGoPascal(strings.TrimPrefix(lastRustName(id), "r#"))
		}
	}
	name := base
	for n := 2; g.reserved[name]; n++ {
		name = fmt.Sprintf("%s%d", base, n)
	}
	g.reserved[name] = true
	g.names[key] = name

	rec := src.RustStruct
	rec.Name = name
	rec.Fields = slices.Clone(src.Fields)
	for i := range rec.Fields {
		f := &rec.Fields[i]
		typ := idx.qualify(src.scope, f.RustType, src.generics)
		typ = rustTypePath.ReplaceAllStringFunc(typ, func(path string) string {
			if arg, ok := values[path]; ok {
				return arg
			}
			return path
		})
		f.RustType = typ
		resolveFieldType(f, idx.instantiate(typ), nil)
	}
	g.records = append(g.records, moduleStruct{RustStruct: rec, scope: src.scope, rustName: src.rustName, goName: name})
	return name
}

func resolveFieldType(f *RustField, expr string, params map[string]bool) {
	f.tupleExpr = resolvedTupleExpr(expr)
	f.GoType, f.Optional = mapRustTypeWithGenerics(expr, params)
	if f.GoType == "" || !IsValidGoType(f.GoType) {
		f.GoType = "any"
	}
}
