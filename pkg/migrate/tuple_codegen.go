package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// Carry imported names through both stages of the migration. The first
// maps the Go type and the second chooses the Rust visitor. For example,
// use std::collections::BTreeMap as Lookup must retain both key and value.
func bindingPath(path string) bool {
	if tauriWindowName(path) != "" || stringScalarHint(path) != "" || byteStringType(path) != "" {
		return true
	}
	switch path {
	case "chrono::DateTime", "chrono::Utc", "chrono::Local", "chrono::FixedOffset",
		"chrono::offset::Utc", "chrono::offset::Local", "chrono::offset::FixedOffset",
		"serde_json::Number", "std::time::Duration", "core::time::Duration", "std::time::SystemTime",
		"std::collections::BTreeSet", "alloc::collections::BTreeSet", "std::collections::BTreeMap", "alloc::collections::BTreeMap",
		"std::collections::HashMap", "std::collections::HashSet", "std::collections::VecDeque", "alloc::collections::VecDeque",
		"std::vec::Vec", "alloc::vec::Vec", "std::option::Option", "core::option::Option", "std::boxed::Box", "alloc::boxed::Box",
		"std::sync::Arc", "alloc::sync::Arc", "std::rc::Rc", "alloc::rc::Rc", "std::borrow::Cow", "alloc::borrow::Cow",
		"std::string::String", "alloc::string::String", "indexmap::IndexMap", "indexmap::IndexSet":
		return true
	}
	return strings.HasPrefix(path, "std::num::NonZero") || strings.HasPrefix(path, "core::num::NonZero") ||
		strings.HasPrefix(path, "std::primitive::") || strings.HasPrefix(path, "core::primitive::")
}

func resolvedBindingExpr(expr string) string {
	if strings.Contains(expr, "(") && strings.Contains(expr, ",") {
		return expr
	}
	for _, name := range rustTypePath.FindAllString(expr, -1) {
		if bindingPath(name) || nonZeroHint(name) != "" {
			return expr
		}
	}
	return ""
}

// Bind tuples before collecting referenced identifiers. This gives their
// elements the same alias resolution, byte vectors and range checks as
// ordinary fields. A command can return the same Go type that it receives.
func bindAppTuples(structs []RustStruct, aliases []RustTypeAlias, cmds []RustCommand, declared map[string]bool) []RustStruct {
	names := make(map[string]string)
	next := 0
	var mapper rustTypeMapper
	mapper.tuple = func(parts []string) string {
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		key := strings.Join(parts, ",")
		if name := names[key]; name != "" {
			return name
		}
		var name string
		for {
			next++
			name = fmt.Sprintf("MigratedTuple%d", next)
			if !declared[name] {
				break
			}
		}
		names[key] = name
		declared[name] = true
		s := RustStruct{Name: name, tuple: true}
		for i, elem := range parts {
			typ, optional := mapper.mapType(elem)
			if !IsValidGoType(typ) {
				typ = "any"
			}
			s.Fields = append(s.Fields, RustField{GoName: fmt.Sprintf("Item%d", i), GoType: typ, RustType: elem, Optional: optional})
		}
		structs = append(structs, s)
		return name
	}
	bind := func(resolved string, raw, typ *string) {
		if resolved != "" {
			*raw = resolved
		}
		if strings.HasSuffix(*typ, "[]any") && strings.Contains(*raw, "(") && strings.Contains(*raw, ",") {
			if mapped, _ := mapper.mapType(*raw); IsValidGoType(mapped) {
				*typ = mapped
			}
		}
	}
	for _, s := range structs {
		for i := range s.Fields {
			f := &s.Fields[i]
			bind(f.bindingExpr, &f.RustType, &f.GoType)
		}
	}
	for i := range aliases {
		a := &aliases[i]
		bind(a.bindingExpr, &a.RustTarget, &a.GoTarget)
	}
	for i := range cmds {
		c := &cmds[i]
		for j := range c.Params {
			p := &c.Params[j]
			bind(p.bindingExpr, &p.RustType, &p.GoType)
		}
		ret, _ := commandSuccessType(c.RustReturn)
		bind(c.bindingExpr, &ret, &c.GoReturn)
	}
	return structs
}

func (p *normalizedCodegenPlan) emitTuple(b *bytes.Buffer, s RustStruct) {
	fmt.Fprintf(b, "// %s holds a Rust tuple in declaration order.\ntype %s struct {\n", s.Name, s.Name)
	for _, f := range s.Fields {
		fmt.Fprintf(b, "%s %s\n", f.GoName, f.GoType)
	}
	b.WriteString("}\n\n")
	emitValueVisitor(b, s.Name)
	fmt.Fprintf(b, "var next %s\nif err:=tauricmd.DecodeTupleValue(data,\n", s.Name)
	for _, f := range s.Fields {
		fmt.Fprintf(b, "tauricmd.Field{Dest:&next.%s,Integer:%q},\n", f.GoName, p.scalarHint(f.RustType, f.GoType))
	}
	b.WriteString(");err!=nil{return err}\n*dst=next\nreturn nil\n}\n\n")
	fmt.Fprintf(b, "func (src %s) MarshalJSON() ([]byte,error) {\nreturn ipc.MarshalTauriJSON([]any{", s.Name)
	for _, f := range s.Fields {
		fmt.Fprintf(b, "src.%s,", f.GoName)
	}
	b.WriteString("})\n}\n\n")
}
