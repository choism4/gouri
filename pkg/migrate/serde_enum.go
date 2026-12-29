package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// parseSerdeVariants keeps the string representation for ordinary unit
// enums. Other supported layouts get distinct Go payload types.
func parseSerdeVariants(e *RustEnum, decl string, attrs []rustAttr) []RustVariant {
	var layout RustTaggedEnum
	var fieldRule serdeRename
	var hasPayload, untagged bool
	body := strings.TrimSpace(decl)
	if !strings.HasPrefix(body, "{") || !strings.HasSuffix(body, "}") {
		return nil
	}
	derives := extractDerives(attrs)
	if !slices.ContainsFunc(derives, func(s string) bool { return lastRustName(s) == "Deserialize" }) {
		return nil
	}
	var rule serdeRename
	for _, a := range attrs {
		attr := strings.TrimSpace(a.content)
		if strings.HasPrefix(attr, "cfg") {
			return nil
		}
		params, ok := enumSerdeArgs(attr)
		if !ok {
			continue
		}
		for _, p := range params {
			if rule.read(p, "rename_all") || fieldRule.read(p, "rename_all_fields") {
				continue
			}
			k, v, _ := strings.Cut(p, "=")
			switch strings.TrimSpace(k) {
			case "tag", "content":
				value, literal := extractRustStringLiteral(v)
				if !literal {
					return nil
				}
				if strings.TrimSpace(k) == "tag" {
					layout.Tag = value
				} else {
					layout.Content = value
				}
			case "untagged":
				untagged = true
			case "deny_unknown_fields":
				layout.DenyUnknownFields = true
			case "rename", "bound", "crate", "":
			default:
				return nil
			}
		}
	}
	var variants []RustVariant
	for _, item := range splitStructItems(body[1 : len(body)-1]) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		v := RustVariant{Untagged: untagged}
		var fieldsRule serdeRename
		var rename serdeRename
		for strings.HasPrefix(item, "#[") {
			end, _ := matchBalanced(item, 1, '[', ']')
			if end < 3 || end > len(item) || item[end-1] != ']' {
				return nil
			}
			attr := strings.TrimSpace(item[2 : end-1])
			item = strings.TrimSpace(item[end:])
			if attr == "default" {
				v.Default = true
				continue
			}
			if strings.HasPrefix(attr, "cfg") {
				return nil
			}
			params, ok := enumSerdeArgs(attr)
			if !ok {
				continue
			}
			for _, p := range params {
				if rename.read(p, "rename") || fieldsRule.read(p, "rename_all") {
					continue
				}
				k, val, _ := strings.Cut(p, "=")
				name, literal := extractRustStringLiteral(val)
				switch strings.TrimSpace(k) {
				case "alias":
					if !literal {
						return nil
					}
					v.Aliases = append(v.Aliases, name)
				case "untagged":
					v.Untagged = true
				case "other":
					v.Other = true
				case "":
				default:
					return nil
				}
			}
		}
		name, pos := readIdent(item, 0)
		rest := strings.TrimSpace(item[pos:])
		// Explicit discriminants do not affect normal serde derives.
		if name == "" {
			return nil
		}
		v.RustName = strings.TrimPrefix(name, "r#")
		if rest != "" && !strings.HasPrefix(rest, "=") {
			var shape string
			switch {
			case rest[0] == '(' && strings.HasSuffix(rest, ")"):
				shape = "tuple"
			case rest[0] == '{' && strings.HasSuffix(rest, "}"):
			default:
				return nil
			}
			// A variant may override just one direction of rename_all_fields.
			if fieldsRule.deserialize == nil {
				fieldsRule.deserialize = fieldRule.deserialize
			}
			if fieldsRule.serialize == nil {
				fieldsRule.serialize = fieldRule.serialize
			}
			fields := parseStructFields(rest[1:len(rest)-1], fieldsRule, false, shape == "tuple")
			if shape == "tuple" && len(fields) == 1 {
				shape = "newtype"
				fields[0].GoName = "Value"
			}
			v.Payload = &RustStruct{Shape: shape, Fields: fields, SourceFile: e.SourceFile, Line: e.Line, SerdeName: e.RustName + "::" + v.RustName, DenyUnknownFields: layout.DenyUnknownFields}
			hasPayload = true
		}
		v.JSONName, v.InputName = rename.names(v.RustName, rule, serdeVariantName)
		v.Aliases = append(v.Aliases, rename.aliases...)
		if !v.Untagged && len(variants) > 0 && variants[len(variants)-1].Untagged {
			// Serde allows untagged alternatives only as a final group.
			return nil
		}
		variants = append(variants, v)
	}
	if len(variants) > 0 && (layout.Tag != "" || hasPayload || variants[len(variants)-1].Untagged) {
		layout.Variants = variants
		e.Tagged = &layout
		return nil
	}
	return variants
}

func enumSerdeArgs(attr string) ([]string, bool) {
	name, params, ok := strings.Cut(attr, "(")
	if !ok || strings.TrimSpace(name) != "serde" {
		return nil, false
	}
	return splitTopLevel(strings.TrimSuffix(params, ")"), ','), true
}

// Serde applies different case rules to fields and enum variants. In
// particular, successive capitals introduce separate words in snake_case.
func serdeVariantName(name, rule string) string {
	switch rule {
	case "lowercase":
		return strings.ToLower(name)
	case "UPPERCASE":
		return asciiUpper(name)
	case "camelCase":
		return strings.ToLower(name[:1]) + name[1:]
	case "snake_case", "kebab-case", "SCREAMING_SNAKE_CASE", "SCREAMING-KEBAB-CASE":
		sep := byte('_')
		if strings.ContainsRune(rule, '-') {
			sep = '-'
		}
		var s strings.Builder
		for i := 0; i < len(name); i++ {
			c := name[i]
			if i > 0 && c >= 'A' && c <= 'Z' {
				s.WriteByte(sep)
			}
			s.WriteByte(c)
		}
		if strings.HasPrefix(rule, "SCREAMING") {
			return strings.ToUpper(s.String())
		}
		return strings.ToLower(s.String())
	default:
		return name
	}
}

func (m *rustModule) recordVariants(e RustEnum) {
	variants := e.Variants
	if e.Tagged != nil {
		variants = e.Tagged.Variants
	}
	for _, v := range variants {
		if v.Payload != nil {
			continue
		}
		var value any = v.inputName()
		if v.Untagged {
			value = nil
		} else if e.Tagged != nil && e.Tagged.Tag != "" {
			value = map[string]string{e.Tagged.Tag: v.inputName()}
		}
		js, _ := json.Marshal(value)
		m.defaults = append(m.defaults, defaultItem{scope: m, name: e.RustName + "::" + v.RustName, constant: true, literal: string(js)})
		if v.Default {
			if m.defaultVariants == nil {
				m.defaultVariants = map[string]string{}
			}
			m.defaultVariants[e.RustName] = string(js)
		}
	}
}

func emitVariantNames(b *bytes.Buffer, variants []RustVariant) {
	for _, v := range variants {
		fmt.Fprintf(b, "tauricmd.Variant{Name:%q,", v.inputName())
		if len(v.Aliases) > 0 {
			fmt.Fprintf(b, "Aliases:%#v,", v.Aliases)
		}
		if v.Other {
			b.WriteString("Other:true,")
		}
		b.WriteString("},\n")
	}
}

func emitUnitEnum(b *bytes.Buffer, e RustEnum) {
	fmt.Fprintf(b, "type %s string\n\n", e.Name)
	emitValueVisitor(b, e.Name)
	b.WriteString("name,err:=tauricmd.UnitVariantValue(data,\n")
	emitVariantNames(b, e.Variants)
	b.WriteString(")\nif err!=nil{return err}\n")
	if slices.ContainsFunc(e.Variants, func(v RustVariant) bool { return v.InputName != nil }) {
		b.WriteString("switch name {\n")
		for _, v := range e.Variants {
			if v.InputName != nil {
				fmt.Fprintf(b, "case %q: name=%q\n", v.inputName(), v.JSONName)
			}
		}
		b.WriteString("}\n")
	}
	fmt.Fprintf(b, "*dst=%s(name)\nreturn nil\n}\n\n", e.Name)
}

// Use the same unambiguous sample for test setup and test input.
func (e RustEnum) sampleVariant() *RustVariant {
	var sample *RustVariant
	if e.Tagged != nil {
		for i := range e.Tagged.Variants {
			v := &e.Tagged.Variants[i]
			if v.goName != "" && (sample == nil || v.Payload == nil) {
				sample = v
				if v.Payload == nil {
					break
				}
			}
		}
	}
	return sample
}

// A zero Go string is not a Rust char or a typical variant name. Use legal values
// in the generated round-trip tests, including in required nested fields.
// No test value is installed as an application default.
func testSamples(plan *normalizedCodegenPlan) func(*bytes.Buffer, string, string, string) {
	names := map[string]string{}
	cases := map[string]string{}
	for _, e := range plan.enums {
		if v := e.sampleVariant(); v != nil {
			cases[e.Name] = v.goName
		}
		if len(e.Variants) > 0 {
			names[e.Name] = e.Variants[0].JSONName
		}
	}
	aliases := map[string]RustTypeAlias{}
	for _, a := range plan.typeAliases {
		aliases[a.Name] = a
	}
	fields := map[string][]RustField{}
	for _, s := range plan.structs {
		fields[s.Name] = s.Fields
	}
	active := map[string]bool{}
	var emit func(*bytes.Buffer, string, string, string)
	emit = func(b *bytes.Buffer, dst, typ, rust string) {
		if active[typ] {
			return
		}
		if strings.HasPrefix(typ, "[") && !strings.HasPrefix(typ, "[]") {
			if _, elem, ok := strings.Cut(typ, "]"); ok {
				var body bytes.Buffer
				idx := fmt.Sprintf("i%d", len(active))
				active[typ] = true
				emit(&body, dst+"["+idx+"]", elem, rust)
				delete(active, typ)
				if body.Len() != 0 {
					fmt.Fprintf(b, "for %s:=range %s {\n%s}\n", idx, dst, body.String())
				}
				return
			}
		}
		commandTestSample(b, dst, typ, plan.scalarHint(rust, typ))
		if name, ok := names[typ]; ok {
			fmt.Fprintf(b, "%s=%q\n", dst, name)
			return
		}
		active[typ] = true
		if c, ok := cases[typ]; ok {
			ident := fmt.Sprintf("sample%d", len(active))
			fmt.Fprintf(b, "{\nvar %s %s\n", ident, c)
			emit(b, ident, c, "")
			fmt.Fprintf(b, "%s.Variant=%s\n}\n", dst, ident)
		}
		if target, ok := aliases[typ]; ok {
			emit(b, dst, target.GoTarget, target.RustTarget)
		}
		for _, f := range fields[typ] {
			if !f.Skipped && !(f.SkipSerializing && f.SkipDeserializing) {
				emit(b, dst+"."+f.GoName, f.GoType, f.RustType)
			}
		}
		delete(active, typ)
	}
	return emit
}
