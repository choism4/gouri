package migrate

import (
	"strconv"
	"strings"
)

// A managed value doesn't need to implement Serialize or Deserialize. Keep
// its declaration private to the state scanner until a whole initializer
// can be translated. Ordinary non-Serde structs stay out of the wire schema.
type stateRecords struct {
	rustSymbols[moduleStruct]
	private []moduleStruct
}

func indexStateRecords(scan *rawRustScan) *stateRecords {
	r := &stateRecords{rustSymbols: newRustSymbols[moduleStruct](scan.modules)}
	names := map[string]bool{}
	for _, s := range scan.structs {
		names[s.Name] = true
	}
	for _, s := range scan.typeAliases {
		names[s.Name] = true
	}
	for _, s := range scan.enums {
		names[s.Name] = true
	}
	for _, s := range scan.stateRecords {
		if len(s.parameters) > 0 || s.scope.conditional {
			continue
		}
		stem := "Managed" + s.Name
		s.Name = stem
		for n := 2; names[s.Name]; n++ {
			s.Name = stem + strconv.Itoa(n)
		}
		names[s.Name] = true
		s.managed = true
		r.private = append(r.private, s)
	}
	seen := map[string]bool{}
	add := func(s *moduleStruct) {
		key := s.scope.absolute(s.rustName)
		if seen[key] {
			delete(r.paths, key)
			return
		}
		seen[key] = true
		r.paths[key] = s
	}
	for i := range r.private {
		add(&r.private[i])
	}
	for i := range scan.structs {
		s := &scan.structs[i]
		if len(s.parameters) == 0 && !s.scope.conditional {
			add(s)
		}
	}
	return r
}

func (r *stateRecords) include(scan *rawRustScan) {
	for _, s := range r.private {
		if s.used {
			scan.structs = append(scan.structs, s)
		}
	}
}

// Require a complete record or tuple constructor. Field types supply Rust's
// inference for integer literals and .into(). Never synthesize a zero value
// for an unsupported field, update expression or conditional declaration.
func (b *pluginBuilder) managedRecord(expr string) (string, string) {
	if b.stateRecords == nil {
		return "", ""
	}
	var name, body string
	shape := "unit"
	if i := strings.IndexAny(expr, "({"); i >= 0 {
		name = strings.TrimSpace(expr[:i])
		close := byte('}')
		shape = ""
		if expr[i] == '(' {
			shape = "tuple"
			close = ')'
		}
		if end, _ := matchBalanced(expr, i, expr[i], close); end != len(expr) || expr[end-1] != close {
			return "", ""
		}
		body = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[i+1:len(expr)-1]), ","))
	} else {
		name = expr
	}
	if name == "" {
		return "", ""
	}
	rec := b.stateRecords.lookup(b.scope, pathSeparator.ReplaceAllString(name, "::"))
	if rec == nil || rec.Shape != shape && !(shape == "tuple" && rec.Shape == "newtype") {
		return "", ""
	}
	var parts []string
	if body != "" {
		parts = splitTopLevel(body, ',')
	}
	if len(parts) != len(rec.Fields) {
		return "", ""
	}
	inputs := map[string]string{}
	for i, part := range parts {
		key := strconv.Itoa(i)
		if shape == "" {
			field, value, ok := strings.Cut(part, ":")
			if !ok {
				return "", ""
			}
			key, part = strings.TrimPrefix(strings.TrimSpace(field), "r#"), value
		}
		if _, dup := inputs[key]; dup {
			return "", ""
		}
		inputs[key] = strings.TrimSpace(part)
	}
	var values []string
	for i := range rec.Fields {
		f := &rec.Fields[i]
		if len(f.Cfg) != 0 || f.Skipped || f.Flatten || inputs[f.RustName] == "" {
			return "", ""
		}
		typ, value := b.stateField(rec.scope, f.RustType, inputs[f.RustName])
		if value == "" {
			return "", ""
		}
		if rec.managed {
			f.GoType = typ
		} else if strings.HasPrefix(typ, "*") {
			if typ != f.GoType {
				return "", ""
			}
		} else if strings.Contains(typ, "tauricmd.") || strings.HasPrefix(typ, "[]") || strings.HasPrefix(typ, "map[") {
			// Serde fields can have a different representation for the
			// same Rust element type. Keep state-only collections separate.
			return "", ""
		} else if typ != "string" && typ != "bool" {
			// A Serde binding can use Go int for several Rust widths.
			// The literal has already been checked against the Rust type.
			value = strings.TrimSuffix(strings.TrimPrefix(value, typ+"("), ")")
		}
		values = append(values, f.GoName+":"+value)
	}
	rec.used = true
	return rec.Name, rec.Name + "{" + strings.Join(values, ",") + "}"
}

func (b *pluginBuilder) stateField(m *rustModule, rust, expr string) (string, string) {
	rust = strings.TrimSpace(rust)
	raw, _, generic := strings.Cut(rust, "<")
	base := m.pluginPath(strings.TrimSpace(raw))
	if wrapper := stateWrapper(base); generic && wrapper != "" {
		inner, ok := unwrapGenericType(rust, strings.TrimSpace(raw))
		ctor, arg, valid := b.call(expr)
		if !ok || !valid || stateConstructor(ctor) != wrapper {
			return "", ""
		}
		nested, v := b.stateField(m, inner, arg)
		if v == "" {
			return "", ""
		}
		return wrapState(wrapper, nested, v)
	}
	if generic && standardOption(m, base) {
		inner, ok := unwrapGenericType(rust, strings.TrimSpace(raw))
		if !ok || inner == "" {
			return "", ""
		}
		return b.managedOption(expr, m, inner)
	}
	if generic && standardHashMap(base) {
		inner, ok := unwrapGenericType(rust, strings.TrimSpace(raw))
		if !ok {
			return "", ""
		}
		key, value, ok := stateMapTypes(m, inner)
		if !ok {
			return "", ""
		}
		return b.managedMap(expr, key, value)
	}
	if generic && standardVector(base) {
		inner, ok := unwrapGenericType(rust, strings.TrimSpace(raw))
		if !ok || inner == "" {
			return "", ""
		}
		return b.managedVector(expr, m.importedPath(inner))
	}
	if generic {
		return "", ""
	}
	return b.stateScalar(base, expr)
}

func (b *pluginBuilder) stateScalar(base, expr string) (string, string) {
	if strings.ReplaceAll(base, " ", "") == "&'staticstr" || base == "String" || base == "std::string::String" {
		if literal := b.label(expr); literal != "" {
			return "string", literal
		}
		if name, arg, ok := b.call(expr); ok && arg == "" && (name == "String::new" || name == "std::string::String::new") {
			return "string", `""`
		}
		return "", ""
	}
	typ := managedScalar(base)
	if typ == "" {
		return "", ""
	}
	if number := managedNumber.FindStringSubmatch(expr); number != nil {
		if number[3] == "" {
			expr += base
		}
	} else if expr != "true" && expr != "false" {
		return "", ""
	}
	got, value := b.managedValue(expr)
	if got != typ {
		return "", ""
	}
	return typ, value
}
