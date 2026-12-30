package migrate

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
)

// A cfg_attr can introduce several attributes, including another cfg_attr.
// Keep the original Rust predicate so target overlap and emitted Go guards
// use the same feature and platform decisions.
func visitRustAttr(raw, when string, visit func(when, attr string)) {
	name, args, ok := strings.Cut(raw, "(")
	if !ok || strings.TrimSpace(name) != "cfg_attr" {
		visit(when, strings.TrimSpace(raw))
		return
	}
	args, ok = strings.CutSuffix(strings.TrimSpace(args), ")")
	if !ok {
		return
	}
	parts := splitTopLevel(args, ',')
	if len(parts) < 2 {
		return
	}
	pred := strings.TrimSpace(parts[0])
	if when != "" {
		pred = "all(" + when + "," + pred + ")"
	}
	for _, part := range parts[1:] {
		if part = strings.TrimSpace(part); part != "" {
			visitRustAttr(part, pred, visit)
		}
	}
}

// cfg_attr(P, cfg(Q)) removes its item only when P holds and Q does
// not. Keep the implication in Rust syntax for Cargo and Go evaluation.
func cfgPredicates(raw string) []string {
	var predicates []string
	visitRustAttr(raw, "", func(when, attr string) {
		name, args, found := strings.Cut(attr, "(")
		if strings.TrimSpace(name) != "cfg" {
			return
		}
		pred, ok := strings.CutSuffix(strings.TrimSpace(args), ")")
		if !found || !ok || strings.TrimSpace(pred) == "" {
			// Preserve the diagnostic for an unrecognized condition.
			pred = attr
		} else if when != "" {
			pred = "any(not(" + when + ")," + pred + ")"
		}
		predicates = append(predicates, strings.TrimSpace(pred))
	})
	return predicates
}

// Rust chooses cfg fields at compile time. The user may build the generated
// project on a different OS from the machine that ran migrate. Keep one Go
// struct and select its wire fields at the target, in both directions.
// Only the expressions constructed below are printed as Go code.
func (features rustFeatures) platformExpr(input string) (string, bool) {
	return features.cfgExpr(input, false)
}

// The generated main and command bindings can select the active profile
// at startup. Other uses such as field declarations only use target flags.
const developmentGuard = "gourirt.IsDevelopment()"

func (features rustFeatures) cfgExpr(input string, registration bool) (string, bool) {
	s := strings.TrimSpace(input)
	switch s {
	case "debug_assertions":
		if registration {
			return features.assertionGuard(), true
		}
		return "", false
	case "unix":
		return `runtime.GOOS != "windows"`, true
	case "windows":
		return `runtime.GOOS == "windows"`, true
	case "mobile":
		return `(runtime.GOOS == "android" || runtime.GOOS == "ios")`, true
	case "desktop":
		return `(runtime.GOOS != "android" && runtime.GOOS != "ios")`, true
	case "test", "false":
		return "false", true
	case "true":
		return "true", true
	}
	if key, body, found := strings.Cut(s, "("); found && strings.HasSuffix(body, ")") {
		op := strings.TrimSpace(key)
		if op != "not" && op != "any" && op != "all" {
			return "", false
		}
		parts := splitTopLevel(strings.TrimSuffix(body, ")"), ',')
		var preds []string
		for i, part := range parts {
			if strings.TrimSpace(part) == "" && i == len(parts)-1 {
				break
			}
			p, ok := features.cfgExpr(part, registration)
			if !ok {
				return "", false
			}
			preds = append(preds, p)
		}
		if op == "not" {
			if len(preds) != 1 {
				return "", false
			}
			switch preds[0] {
			case "true":
				return "false", true
			case "false":
				return "true", true
			}
			return "!(" + preds[0] + ")", true
		}
		return combineCfg(preds, op == "any"), true
	}
	k, v, found := strings.Cut(s, "=")
	if !found {
		return "", false
	}
	value, ok := extractRustStringLiteral(v)
	if !ok {
		return "", false
	}
	switch strings.TrimSpace(k) {
	case "feature":
		if features.flags == nil {
			return "", false
		}
		return features.condition(s), true
	case "target_arch", "target_pointer_width", "target_vendor", "target_endian":
		return features.condition(s), true
	case "target_family":
		if value == "unix" || value == "windows" {
			return features.cfgExpr(value, registration)
		}
	case "target_os":
		if value == "macos" {
			value = "darwin"
		}
		return fmt.Sprintf("runtime.GOOS == %q", value), true
	}
	return "", false
}

// Features that are always on (or off) can reduce multiple Rust predicates
// to the same Go expression. Fold constants and repeated terms before
// emitting a guard so go vet never sees e.g. true || true.
func combineCfg(preds []string, anyOf bool) string {
	identity, short, op := "true", "false", " && "
	if anyOf {
		identity, short, op = "false", "true", " || "
	}
	var terms []string
	for _, p := range preds {
		if p == short {
			return short
		}
		if p != identity && !slices.Contains(terms, p) {
			terms = append(terms, p)
		}
	}
	if len(terms) == 0 {
		return identity
	}
	if len(terms) == 1 {
		return terms[0]
	}
	return "(" + strings.Join(terms, op) + ")"
}

// Keep independent platform guards even if a custom cfg needs review.
func fieldConditions(s string, f RustField) (string, []string) {
	var predicates, warnings []string
	for _, raw := range f.Cfg {
		if condition, ok := f.features.platformExpr(raw); ok {
			predicates = append(predicates, condition)
		} else {
			warnings = append(warnings, fmt.Sprintf("struct %s.%s needs manual translation for cfg(%s)", s, f.GoName, raw))
		}
	}
	guard := combineCfg(predicates, false)
	if guard == "true" {
		guard = ""
	}
	return guard, warnings
}

func (plan *normalizedCodegenPlan) platformFields() {
	for _, s := range plan.structs {
		for i, f := range s.Fields {
			if len(f.Cfg) > 0 && !f.Skipped {
				guard, warnings := fieldConditions(s.Name, f)
				s.Fields[i].platform = guard
				plan.warnings = append(plan.warnings, warnings...)
			}
		}
	}
}

func (p serdePlan) childHasPlatform(f RustField) bool {
	for _, k := range p.types[strings.TrimPrefix(f.GoType, "*")].Fields {
		if k.platform != "" && !k.Skipped && !k.SkipDeserializing && !k.Flatten {
			return true
		}
	}
	return false
}

func (p serdePlan) flattenedKeys(b *bytes.Buffer, f RustField) {
	child := p.types[strings.TrimPrefix(f.GoType, "*")]
	var keys []string
	var platform bytes.Buffer
	for _, k := range child.Fields {
		if k.Skipped || k.SkipDeserializing || k.Flatten {
			continue
		}
		names := append([]string{k.inputName()}, k.Aliases...)
		if k.platform == "" {
			keys = append(keys, names...)
		} else {
			fmt.Fprintf(&platform, "if %s { keys=append(keys,%#v...) }\n", k.platform, names)
		}
	}
	if platform.Len() != 0 {
		fmt.Fprintf(b, "Keys:func()[]string{keys:=%#v\n%sreturn keys}(),", keys, platform.String())
	} else if len(keys) > 0 {
		fmt.Fprintf(b, "Keys:%#v,", keys)
	}
}

// An inactive field must be excluded before the JSON encoder sees its
// value. It may even have the same JSON name as another target's field.
func outputGuard(f RustField) string {
	guard := f.platform
	if omitSerdeField(f) {
		if guard != "" {
			guard += " && "
		}
		switch {
		case strings.HasPrefix(f.GoType, "*"):
			guard += "src." + f.GoName + "!=nil"
		case strings.HasPrefix(f.GoType, "tauricmd.IndexMap["):
			guard += "src." + f.GoName + ".Len()>0"
		case f.GoType == "bool":
			guard += "src." + f.GoName
		default:
			guard += "len(src." + f.GoName + ")>0"
		}
	}
	return guard
}
