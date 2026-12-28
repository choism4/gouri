package migrate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type rustParameter struct {
	name     string
	fallback string
	constant bool
}

// Only the angle list immediately after a declaration introduces type
// parameters. Bounds may themselves contain generic types and equalities.
func genericParameters(src string, start int) ([]rustParameter, map[string]bool, int, int) {
	if start >= len(src) || src[start] != '<' {
		return nil, nil, start, 0
	}
	end, lines := matchBalanced(src, start, '<', '>')
	if end <= start+1 || src[end-1] != '>' {
		return nil, nil, end, lines
	}
	names := map[string]bool{}
	var params []rustParameter
	for _, part := range splitTopLevel(src[start+1:end-1], ',') {
		part = strings.TrimSpace(part)
		name, pos := readIdent(part, 0)
		constant := name == "const"
		if constant {
			name, _ = readIdent(part, skipSpacesAndNewlines(part, pos))
		}
		// Lifetimes do not appear in the Go type.
		if name == "" {
			continue
		}
		name = strings.TrimPrefix(name, "r#")
		param := rustParameter{name: name, constant: constant}
		if terms := splitTopLevel(part, '='); len(terms) == 2 {
			param.fallback = strings.TrimSpace(terms[1])
		}
		names[name] = true
		params = append(params, param)
	}
	return params, names, end, lines
}

// Go's uint can stand for both u8 and u16. A single generic Go struct
// would lose that distinction in the field decoder. Materialize the
// concrete records actually named by Rust and retain their Serde names.
type genericTemplate struct {
	enum       *moduleEnum
	scope      *rustModule
	goName     string
	parameters []rustParameter
	generics   map[string]bool
	record     *moduleStruct
	alias      *moduleAlias
}

type genericInstances struct {
	enums      []moduleEnum
	aliases    []moduleAlias
	templates  map[string]*genericTemplate
	reserved   map[string]bool
	names      map[string]string
	active     map[string]bool
	completing map[string]bool
	records    []moduleStruct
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
	if len(g.templates) == 0 {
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
		end := pos
		var args []string
		if open < len(expr) && expr[open] == '<' {
			end, _ = matchBalanced(expr, open, '<', '>')
			if end <= open+1 || expr[end-1] != '>' {
				continue
			}
			for _, raw := range splitTopLevel(expr[open+1:end-1], ',') {
				arg := strings.TrimSpace(raw)
				if arg != "" && !strings.HasPrefix(arg, "'") {
					args = append(args, idx.instantiate(arg))
				}
			}
		}
		if len(args) < len(src.parameters) {
			args = idx.defaultArguments(src, args)
		}
		if len(args) != len(src.parameters) {
			continue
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

func substituteParams(typ string, values map[string]string) string {
	return rustTypePath.ReplaceAllStringFunc(typ, func(path string) string {
		if arg, ok := values[strings.TrimPrefix(path, "r#")]; ok {
			return arg
		}
		return path
	})
}

// Default arguments are resolved in the declaration's module. A later
// default can refer to any of the earlier concrete arguments.
func (idx *moduleTypes) defaultArguments(src *genericTemplate, args []string) []string {
	g := &idx.instances
	if src.parameters[len(args)].fallback == "" || g.completing[src.goName] {
		return nil
	}
	if g.completing == nil {
		g.completing = map[string]bool{}
	}
	g.completing[src.goName] = true
	defer delete(g.completing, src.goName)
	values := map[string]string{}
	for i, p := range src.parameters {
		if i == len(args) {
			if p.fallback == "" {
				return nil
			}
			typ := idx.qualify(src.scope, p.fallback, src.generics)
			args = append(args, idx.instantiate(substituteParams(typ, values)))
		}
		values[p.name] = args[i]
	}
	return args
}

func (idx *moduleTypes) instance(src *genericTemplate, args []string) string {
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
		param := src.parameters[i]
		values[param.name] = arg
		if param.constant {
			if n, err := strconv.ParseUint(strings.TrimSuffix(arg, "usize"), 10, 32); err == nil {
				base += strconv.FormatUint(n, 10)
				continue
			}
		}
		for _, id := range rustTypePath.FindAllString(arg, -1) {
			base += rustIdentToGoPascal(strings.TrimPrefix(lastRustName(id), "r#"))
		}
	}
	name := g.reserve(base)
	g.names[key] = name
	if src.alias != nil {
		alias := src.alias.RustTypeAlias
		alias.Name = name
		target := idx.qualify(src.scope, alias.RustTarget, src.generics)
		target = idx.instantiate(substituteParams(target, values))
		if _, result := commandSuccessType(target); result {
			// The caller still needs to split off the command error type.
			g.names[key] = target
			return target
		}
		alias.RustTarget = target
		alias.bindingExpr = resolvedBindingExpr(target)
		alias.GoTarget, _ = MapRustType(target)
		g.aliases = append(g.aliases, moduleAlias{RustTypeAlias: alias, scope: src.scope, goName: name})
		return name
	}

	if src.enum != nil {
		e := src.enum.RustEnum
		e.Name = name
		layout := *e.Tagged
		layout.Variants = slices.Clone(layout.Variants)
		for i := range layout.Variants {
			v := &layout.Variants[i]
			if v.Payload != nil {
				payload := idx.specializeFields(src, *v.Payload, values)
				v.Payload = &payload
			}
		}
		e.Tagged = &layout
		g.enums = append(g.enums, moduleEnum{RustEnum: e, scope: src.scope, goName: name})
		return name
	}
	rec := idx.specializeFields(src, src.record.RustStruct, values)
	rec.Name = name
	g.records = append(g.records, moduleStruct{RustStruct: rec, scope: src.scope, rustName: src.record.rustName, goName: name})
	return name
}

// Variant payloads and named records use the same field resolution. Each
// instance owns its fields so different concrete arguments cannot leak.
func (idx *moduleTypes) specializeFields(src *genericTemplate, rec RustStruct, values map[string]string) RustStruct {
	rec.Fields = slices.Clone(rec.Fields)
	for i := range rec.Fields {
		f := &rec.Fields[i]
		typ := idx.qualify(src.scope, f.RustType, src.generics)
		f.RustType = substituteParams(typ, values)
		resolveFieldType(f, idx.instantiate(f.RustType), nil)
	}
	return rec
}

func (g *genericInstances) reserve(base string) string {
	name := base
	for n := 2; g.reserved[name]; n++ {
		name = fmt.Sprintf("%s%d", base, n)
	}
	g.reserved[name] = true
	return name
}

func resolveFieldType(f *RustField, expr string, params map[string]bool) {
	f.bindingExpr = resolvedBindingExpr(expr)
	f.GoType, f.Optional = mapRustTypeWithGenerics(expr, params)
	if f.GoType == "" || !IsValidGoType(f.GoType) {
		f.GoType = "any"
	}
}
