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
	hasDeserialize := slices.ContainsFunc(derives, func(s string) bool { return lastRustName(s) == "Deserialize" })
	hasSerialize := slices.ContainsFunc(derives, func(s string) bool { return lastRustName(s) == "Serialize" })
	if !hasDeserialize && !hasSerialize {
		return nil
	}
	serializeOnly := hasSerialize && !hasDeserialize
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
	var skippedVariants []string
	for _, item := range splitStructItems(body[1 : len(body)-1]) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		v := RustVariant{Untagged: untagged}
		var fieldsRule serdeRename
		var rename serdeRename
		var skipped bool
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
				k, val, hasVal := strings.Cut(p, "=")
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
				case "skip":
					if hasVal {
						return nil
					}
					skipped = true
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
			if serializeOnly {
				if layout.Tag != "" && layout.Content == "" && shape == "tuple" {
					return nil
				}
				for _, f := range fields {
					if f.Flatten || f.customOutput {
						return nil
					}
				}
			}
			hasPayload = true
		}
		v.JSONName, v.InputName = rename.names(v.RustName, rule, serdeVariantName)
		v.Aliases = append(v.Aliases, rename.aliases...)
		if !v.Untagged && len(variants) > 0 && variants[len(variants)-1].Untagged {
			// Serde allows untagged alternatives only as a final group.
			return nil
		}
		if skipped {
			skippedVariants = append(skippedVariants, v.RustName)
			continue
		}
		variants = append(variants, v)
	}
	if len(skippedVariants) > 0 && (!serializeOnly || len(variants) == 0 || layout.Tag != "" || hasPayload || untagged || variants[len(variants)-1].Untagged) {
		return nil
	}
	e.skippedVariants = skippedVariants
	if len(variants) > 0 && (layout.Tag != "" || hasPayload || variants[len(variants)-1].Untagged) {
		layout.Variants = variants
		e.Tagged = &layout
		e.serializeOnly = serializeOnly
		return nil
	}
	if len(variants) > 0 && serializeOnly {
		e.serializeOnly = true
		e.serializeVariants = variants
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
	if len(e.skippedVariants) > 0 {
		fmt.Fprintf(b, "// #[serde(skip)] variant(s) omitted (serde refuses to serialize them): %s\n", strings.Join(e.skippedVariants, ", "))
	}
	fmt.Fprintf(b, "type %s string\n\n", e.Name)
	variants := e.Variants
	if len(variants) == 0 {
		variants = e.serializeVariants
	}
	if len(variants) > 0 {
		b.WriteString("const (\n")
		for _, v := range variants {
			if v.goName == "" {
				continue
			}
			fmt.Fprintf(b, "\t%s %s = %q\n", v.goName, e.Name, v.JSONName)
		}
		b.WriteString(")\n\n")
	}
	if e.serializeOnly || len(e.Variants) == 0 {
		return
	}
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

func parseFallbackEnumMeta(decl string, attrs []rustAttr) *rustEnumMeta {
	body := strings.TrimSpace(decl)
	if !strings.HasPrefix(body, "{") || !strings.HasSuffix(body, "}") {
		return nil
	}
	meta := &rustEnumMeta{}
	var renameAll, renameAllFields serdeRename
	for _, a := range attrs {
		params, ok := enumSerdeArgs(strings.TrimSpace(a.content))
		if !ok {
			continue
		}
		for _, p := range params {
			if renameAll.read(p, "rename_all") || renameAllFields.read(p, "rename_all_fields") {
				continue
			}
			k, v, _ := strings.Cut(p, "=")
			switch strings.TrimSpace(k) {
			case "tag":
				if val, lit := extractRustStringLiteral(v); lit {
					meta.Tag = val
				}
			case "content":
				if val, lit := extractRustStringLiteral(v); lit {
					meta.Content = val
				}
			case "untagged":
				meta.Untagged = true
			}
		}
	}
	if renameAll.serialize != nil {
		meta.RenameAll = *renameAll.serialize
	}
	if renameAllFields.serialize != nil {
		meta.RenameAllFields = *renameAllFields.serialize
	}
	for _, item := range splitStructItems(body[1 : len(body)-1]) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		var vRename, vRenameAll serdeRename
		for strings.HasPrefix(item, "#[") {
			end, _ := matchBalanced(item, 1, '[', ']')
			if end < 3 || end > len(item) || item[end-1] != ']' {
				break
			}
			attr := strings.TrimSpace(item[2 : end-1])
			item = strings.TrimSpace(item[end:])
			params, ok := enumSerdeArgs(attr)
			if !ok {
				continue
			}
			for _, p := range params {
				_ = vRename.read(p, "rename") || vRenameAll.read(p, "rename_all")
			}
		}
		name, pos := readIdent(item, 0)
		if name == "" {
			continue
		}
		rv := rustRawVariant{
			Name:  strings.TrimPrefix(name, "r#"),
			Shape: "unit",
		}
		if vRename.serialize != nil {
			rv.Rename = *vRename.serialize
		}
		if vRenameAll.serialize != nil {
			rv.RenameAll = *vRenameAll.serialize
		}
		rest := strings.TrimSpace(item[pos:])
		if rest != "" && !strings.HasPrefix(rest, "=") {
			switch {
			case rest[0] == '(' && strings.HasSuffix(rest, ")"):
				parts := splitTopLevel(rest[1:len(rest)-1], ',')
				for _, part := range parts {
					part = strings.TrimSpace(part)
					for strings.HasPrefix(part, "#[") {
						end, _ := matchBalanced(part, 1, '[', ']')
						if end < 3 || end > len(part) || part[end-1] != ']' {
							break
						}
						part = strings.TrimSpace(part[end:])
					}
					part = strings.TrimPrefix(part, "pub ")
					part = strings.TrimSpace(part)
					if part == "" {
						continue
					}
					rv.Fields = append(rv.Fields, rustRawField{RustType: collapseSpaces(part)})
				}
				if len(rv.Fields) == 1 {
					rv.Shape = "newtype"
				} else if len(rv.Fields) > 1 {
					rv.Shape = "tuple"
				}
			case rest[0] == '{' && strings.HasSuffix(rest, "}"):
				rv.Shape = "struct"
				fieldRule := meta.RenameAllFields
				if rv.RenameAll != "" {
					fieldRule = rv.RenameAll
				}
				for _, part := range splitStructItems(rest[1 : len(rest)-1]) {
					part = strings.TrimSpace(part)
					var fRename serdeRename
					skip := false
					for strings.HasPrefix(part, "#[") {
						end, _ := matchBalanced(part, 1, '[', ']')
						if end < 3 || end > len(part) || part[end-1] != ']' {
							break
						}
						attr := strings.TrimSpace(part[2 : end-1])
						part = strings.TrimSpace(part[end:])
						params, ok := enumSerdeArgs(attr)
						if !ok {
							continue
						}
						for _, p := range params {
							if fRename.read(p, "rename") {
								continue
							}
							pt := strings.TrimSpace(p)
							if pt == "skip" || pt == "skip_serializing" {
								skip = true
							}
						}
					}
					if skip || part == "" {
						continue
					}
					part = strings.TrimSpace(strings.TrimPrefix(part, "pub "))
					if idx := strings.IndexByte(part, ')'); strings.HasPrefix(part, "pub(") && idx > 0 {
						part = strings.TrimSpace(part[idx+1:])
					}
					fname, fpos := readIdent(part, 0)
					if fname == "" {
						continue
					}
					frest := strings.TrimSpace(part[fpos:])
					ftype := ""
					if strings.HasPrefix(frest, ":") {
						ftype = collapseSpaces(frest[1:])
					}
					rawFieldName := strings.TrimPrefix(fname, "r#")
					jsonName := rawFieldName
					if fRename.serialize != nil {
						jsonName = *fRename.serialize
					} else if fieldRule != "" {
						jsonName = serdeFieldName(rawFieldName, fieldRule)
					}
					rv.Fields = append(rv.Fields, rustRawField{
						Name:     rawFieldName,
						JSONName: jsonName,
						RustType: ftype,
					})
				}
			}
		}
		meta.Variants = append(meta.Variants, rv)
	}
	return meta
}

func formatFallbackEnumComments(buf *bytes.Buffer, e RustEnum, knownStructs map[string]RustStruct) {
	if e.customSerialize {
		fmt.Fprintf(buf, "// Custom impl serde::Serialize for %s: verify the exact JSON wire format manually.\n", e.RustName)
	}
	meta := e.rawMeta
	if meta == nil {
		if e.customSerialize {
			buf.WriteString("// No serde derive metadata; inspect the Rust impl Serialize above.\n")
		}
		return
	}
	var attrs []string
	if meta.Tag != "" {
		attrs = append(attrs, fmt.Sprintf("tag = %q", meta.Tag))
	}
	if meta.Content != "" {
		attrs = append(attrs, fmt.Sprintf("content = %q", meta.Content))
	}
	if meta.Untagged {
		attrs = append(attrs, "untagged")
	}
	if meta.RenameAll != "" {
		attrs = append(attrs, fmt.Sprintf("rename_all = %q", meta.RenameAll))
	}
	if meta.RenameAllFields != "" {
		attrs = append(attrs, fmt.Sprintf("rename_all_fields = %q", meta.RenameAllFields))
	}
	if len(attrs) > 0 {
		fmt.Fprintf(buf, "// serde(%s)\n", strings.Join(attrs, ", "))
	}
	if len(meta.Variants) > 0 {
		buf.WriteString("// Variants:\n")
		for _, v := range meta.Variants {
			vName := v.Name
			switch v.Shape {
			case "newtype":
				if len(v.Fields) > 0 {
					vName += "(" + v.Fields[0].RustType + ")"
				}
			case "tuple":
				var ts []string
				for _, f := range v.Fields {
					ts = append(ts, f.RustType)
				}
				vName += "(" + strings.Join(ts, ", ") + ")"
			case "struct":
				var fs []string
				for _, f := range v.Fields {
					fs = append(fs, f.Name+": "+f.RustType)
				}
				vName += " { " + strings.Join(fs, ", ") + " }"
			}
			var vAttrs []string
			if v.Rename != "" {
				vAttrs = append(vAttrs, fmt.Sprintf("rename = %q", v.Rename))
			}
			if v.RenameAll != "" {
				vAttrs = append(vAttrs, fmt.Sprintf("rename_all = %q", v.RenameAll))
			}
			if len(vAttrs) > 0 {
				fmt.Fprintf(buf, "//   %s [serde(%s)]\n", vName, strings.Join(vAttrs, ", "))
			} else {
				fmt.Fprintf(buf, "//   %s\n", vName)
			}
		}
		if !e.customSerialize {
			if ex := exampleVariantJSON(meta, knownStructs); ex != "" {
				fmt.Fprintf(buf, "// Example JSON: %s\n", ex)
			}
		}
	}
	buf.WriteString("// Port this enum to a concrete Go type before sending or decoding it.\n")
}

func exampleVariantJSON(meta *rustEnumMeta, knownStructs map[string]RustStruct) string {
	if meta == nil || len(meta.Variants) == 0 {
		return ""
	}
	// Prefer a payload variant when present so the example illustrates tag/content/fields.
	v := meta.Variants[0]
	for _, cand := range meta.Variants {
		if cand.Shape != "unit" {
			v = cand
			break
		}
	}
	vJSON := v.Name
	if v.Rename != "" {
		vJSON = v.Rename
	} else if meta.RenameAll != "" {
		vJSON = serdeVariantName(v.Name, meta.RenameAll)
	}
	payloadJSON := func() (string, bool) {
		switch v.Shape {
		case "newtype":
			if len(v.Fields) > 0 {
				return exampleRustValueJSON(v.Fields[0].RustType)
			}
			return "null", true
		case "tuple":
			var parts []string
			for _, f := range v.Fields {
				val, ok := exampleRustValueJSON(f.RustType)
				if !ok {
					return "", false
				}
				parts = append(parts, val)
			}
			return "[" + strings.Join(parts, ", ") + "]", true
		case "struct":
			var parts []string
			for _, f := range v.Fields {
				val, ok := exampleRustValueJSON(f.RustType)
				if !ok {
					return "", false
				}
				key, _ := json.Marshal(f.JSONName)
				parts = append(parts, string(key)+": "+val)
			}
			return "{" + strings.Join(parts, ", ") + "}", true
		default:
			return "", true
		}
	}
	tagJSON, _ := json.Marshal(meta.Tag)
	contentJSON, _ := json.Marshal(meta.Content)
	nameJSON, _ := json.Marshal(vJSON)
	switch {
	case meta.Untagged:
		if v.Shape == "unit" {
			return "null"
		}
		p, ok := payloadJSON()
		if !ok {
			return ""
		}
		return p
	case meta.Tag != "" && meta.Content != "":
		if v.Shape == "unit" {
			return fmt.Sprintf("{%s: %s}", tagJSON, nameJSON)
		}
		p, ok := payloadJSON()
		if !ok {
			return ""
		}
		return fmt.Sprintf("{%s: %s, %s: %s}", tagJSON, nameJSON, contentJSON, p)
	case meta.Tag != "":
		switch v.Shape {
		case "unit":
			return fmt.Sprintf("{%s: %s}", tagJSON, nameJSON)
		case "struct":
			parts := []string{fmt.Sprintf("%s: %s", tagJSON, nameJSON)}
			for _, f := range v.Fields {
				val, ok := exampleRustValueJSON(f.RustType)
				if !ok {
					return ""
				}
				key, _ := json.Marshal(f.JSONName)
				parts = append(parts, string(key)+": "+val)
			}
			return "{" + strings.Join(parts, ", ") + "}"
		case "newtype":
			if len(v.Fields) != 1 {
				return ""
			}
			inner, ok := lookupKnownRustStruct(v.Fields[0].RustType, knownStructs)
			if !ok || inner.Shape != "" {
				return ""
			}
			parts := []string{fmt.Sprintf("%s: %s", tagJSON, nameJSON)}
			for _, f := range inner.Fields {
				if f.Skipped || f.SkipSerializing {
					continue
				}
				if f.Flatten {
					return ""
				}
				val, valOK := exampleRustValueJSON(f.RustType)
				if !valOK {
					return ""
				}
				key, _ := json.Marshal(f.JSONName)
				parts = append(parts, string(key)+": "+val)
			}
			return "{" + strings.Join(parts, ", ") + "}"
		default:
			return ""
		}
	default:
		if v.Shape == "unit" {
			return string(nameJSON)
		}
		p, ok := payloadJSON()
		if !ok {
			return ""
		}
		return fmt.Sprintf("{%s: %s}", nameJSON, p)
	}
}

func lookupKnownRustStruct(rustType string, known map[string]RustStruct) (RustStruct, bool) {
	if len(known) == 0 {
		return RustStruct{}, false
	}
	t := stripRustRefAndLifetime(strings.TrimSpace(rustType))
	if inner, ok := unwrapGenericType(t, "Box"); ok {
		t = strings.TrimSpace(inner)
	} else if inner, ok := unwrapGenericType(t, "std::boxed::Box"); ok {
		t = strings.TrimSpace(inner)
	}
	if idx := strings.IndexByte(t, '<'); idx >= 0 {
		t = strings.TrimSpace(t[:idx])
	}
	if s, ok := known[t]; ok {
		return s, true
	}
	if s, ok := known[lastRustName(t)]; ok {
		return s, true
	}
	return RustStruct{}, false
}

func exampleRustValueJSON(rustType string) (string, bool) {
	t := strings.TrimSpace(rustType)
	if idx := strings.LastIndex(t, "::"); idx >= 0 && !strings.Contains(t[:idx], "<") {
		t = t[idx+2:]
	}
	switch {
	case t == "String" || t == "&str" || t == "&'static str" || t == "str" || t == "char":
		return `"..."`, true
	case t == "bool":
		return "false", true
	case strings.HasPrefix(t, "Option<"):
		return "null", true
	case strings.HasPrefix(t, "Vec<") || strings.HasPrefix(t, "&["):
		return "[]", true
	case t == "u8" || t == "u16" || t == "u32" || t == "u64" || t == "u128" || t == "usize" ||
		t == "i8" || t == "i16" || t == "i32" || t == "i64" || t == "i128" || t == "isize" ||
		t == "f32" || t == "f64":
		return "0", true
	default:
		return "", false
	}
}
