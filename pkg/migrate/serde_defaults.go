package migrate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func collectSerdeStructOptions(s *moduleStruct, attrs []rustAttr) {
	// Serde's error messages use the Rust struct name, even after the
	// generated Go type has been qualified to resolve a name collision.
	s.SerdeName = strings.TrimPrefix(s.rustName, "r#")
	for _, a := range attrs {
		attr, params, ok := strings.Cut(strings.TrimSpace(a.content), "(")
		if !ok || strings.TrimSpace(attr) != "serde" {
			continue
		}
		for _, part := range splitTopLevel(strings.TrimSuffix(params, ")"), ',') {
			var rename serdeRename
			if s.Shape == "" && rename.read(part, "rename") {
				s.SerdeName = spelling(rename.deserialize, s.SerdeName)
				continue
			}
			key, val, explicit := strings.Cut(part, "=")
			switch strings.TrimSpace(key) {
			case "tag", "into":
				s.customOutput = true
			case "transparent":
				s.Shape = "transparent"
			case "deny_unknown_fields":
				s.DenyUnknownFields = true
			case "default":
				s.Default = true
				if explicit {
					s.defaultFunc = strings.Trim(strings.TrimSpace(val), `"`)
				}
			}
		}
	}
}

// Resolve literal providers after combining the modules. Keep unsupported
// and conditional definitions in the index so another definition cannot
// silently supply a value for them.
type defaultItem struct {
	file, include string // source and include_str! expression for an embedded script
	flags         string // body of a zero-argument window state flags function
	kind, expr    string // type and original expression for typed setup constants
	scope         *rustModule
	name          string
	constant      bool
	literal       string
	reference     string
}

var (
	literalFunction    = regexp.MustCompile(`(?s)^\s*([a-zA-Z_]\w*)\s*\(\s*\)\s*->\s*([\w:]+)\s*\{(.*)\}\s*$`)
	literalConstant    = regexp.MustCompile(`(?s)^\s*([a-zA-Z_]\w*)\s*:\s*((?:&\s*(?:'static\s+)?)?[\w:]+|\[\s*u8\s*;\s*16(?:usize)?\s*\])\s*=\s*(.*);\s*$`)
	decimalDefault     = regexp.MustCompile(`^-?[0-9]+(?:_[0-9]+)*$`)
	integerDefaultType = regexp.MustCompile(`^[iu](?:8|16|32|64|size)$`)
)

func (m *rustModule) recordDefault(text string, attrs []rustAttr, constant bool, file string) {
	re := literalFunction
	if constant {
		re = literalConstant
	}
	match := re.FindStringSubmatch(text)
	if match == nil {
		return
	}
	m.defaults = append(m.defaults, defaultItem{scope: m, name: match[1], constant: constant})
	d := &m.defaults[len(m.defaults)-1]
	for _, attr := range attrs {
		if strings.HasPrefix(strings.TrimSpace(attr.content), "cfg") {
			return
		}
	}
	typ, expr := match[2], strings.TrimSpace(match[3])
	if rest, borrowed := strings.CutPrefix(typ, "&"); borrowed {
		typ = "&" + strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "'static"))
	}
	if strings.HasPrefix(expr, "return ") && strings.HasSuffix(expr, ";") {
		expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(expr, "return "), ";"))
	}
	if constant {
		d.kind, d.expr = typ, expr
		if strings.HasPrefix(typ, "[") {
			d.kind = "[u8;16]"
		}
	}
	switch {
	case !constant && (lastRustName(typ) == "StateFlags" || m.pluginPath(typ) == stateFlagType):
		d.flags = expr
	case typ == "bool" && (expr == "true" || expr == "false"):
		d.literal = expr
	case integerDefaultType.MatchString(typ) && decimalDefault.MatchString(expr):
		expr = strings.ReplaceAll(expr, "_", "")
		if strings.HasPrefix(expr, "-") {
			if n, err := strconv.ParseInt(expr, 10, 64); err == nil {
				d.literal = strconv.FormatInt(n, 10)
			}
		} else if n, err := strconv.ParseUint(expr, 10, 64); err == nil {
			d.literal = strconv.FormatUint(n, 10)
		}
	case typ == "f32" || typ == "f64":
		if n, err := strconv.ParseFloat(expr, 64); err == nil {
			if js, err := json.Marshal(n); err == nil {
				d.literal = string(js)
			}
		}
	case typ == "String" || strings.HasSuffix(typ, "::String") || typ == "&str":
		if expr == "String::new()" {
			d.literal = `""`
			return
		}
		if strings.HasPrefix(expr, "String::from(") && strings.HasSuffix(expr, ")") {
			expr = strings.TrimSpace(expr[len("String::from(") : len(expr)-1])
		} else {
			for _, suffix := range []string{".to_string()", ".to_owned()", ".into()"} {
				expr = strings.TrimSpace(strings.TrimSuffix(expr, suffix))
			}
		}
		if value, ok := decodeRustString(expr); ok {
			js, _ := json.Marshal(value)
			d.literal = string(js)
		} else if constant && typ == "&str" && strings.HasPrefix(expr, "include_str!") {
			d.file, d.include = file, expr
		}
	}
	if d.literal == "" && expr != "" && rustTypePath.FindString(expr) == expr {
		d.reference = expr
	}
}

func defaultSymbols(modules []*rustModule) rustSymbols[defaultItem] {
	items := newRustSymbols[defaultItem](modules)
	for _, m := range modules {
		for i := range m.defaults {
			item := &m.defaults[i]
			key := m.path + "::" + item.name
			if _, exists := items.paths[key]; exists {
				items.paths[key] = nil
			} else {
				items.paths[key] = item
			}
		}
	}
	return items
}

func resolveSerdeDefaults(raw *rawRustScan) {
	items := defaultSymbols(raw.modules)
	variants := newRustSymbols[string](raw.modules)
	for _, m := range raw.modules {
		for name, literal := range m.defaultVariants {
			key := m.path + "::" + name
			if _, ok := variants.paths[key]; ok {
				variants.paths[key] = nil
			} else {
				variants.paths[key] = &literal
			}
		}
	}
	for _, s := range raw.records() {
		derived := s.Default && s.defaultFunc == "" && slices.Contains(s.Derives, "Default")
		if s.Default && !derived {
			raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: %s uses a custom struct default; port its initial values manually", s.SourceFile, s.Line, s.rustName))
		}
		for j := range s.Fields {
			f := &s.Fields[j]
			if f.Skipped || f.SkipDeserializing {
				continue
			}
			f.Default = f.Default || derived
			if f.DefaultFunc == "" {
				if f.Default {
					if value := variants.lookup(s.scope, f.RustType); value != nil {
						f.DefaultJSON = *value
					}
				}
				continue
			}
			f.DefaultJSON = defaultValue(&items, s.scope, f.DefaultFunc)
			if f.DefaultJSON == "" {
				raw.warnings = append(raw.warnings, fmt.Sprintf("%s:%d: %s.%s needs manual translation of serde default %q; the generated fallback is the Go zero value", s.SourceFile, s.Line, s.rustName, f.RustName, f.DefaultFunc))
			}
		}
	}
}

func defaultValue(items *rustSymbols[defaultItem], scope *rustModule, name string) string {
	item := items.lookup(scope, name)
	if item == nil || item.constant {
		return ""
	}
	seen := map[*defaultItem]bool{}
	for item.reference != "" {
		if seen[item] {
			return ""
		}
		seen[item] = true
		item = items.lookup(item.scope, item.reference)
		if item == nil || !item.constant {
			return ""
		}
	}
	return item.literal
}
