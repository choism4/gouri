package migrate

import (
	"bytes"
	"fmt"
	"strings"
)

// Rust chooses cfg fields at compile time. The user may build the generated
// project on a different OS from the machine that ran migrate. Keep one Go
// struct and select its wire fields at the target, in both directions.
// Only the expressions constructed below are printed as Go code.
func platformExpr(input string) (string, bool) {
	s := strings.TrimSpace(input)
	switch s {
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
			p, ok := platformExpr(part)
			if !ok {
				return "", false
			}
			preds = append(preds, p)
		}
		if op == "not" {
			if len(preds) != 1 {
				return "", false
			}
			return "!(" + preds[0] + ")", true
		}
		if len(preds) == 0 {
			return fmt.Sprint(op == "all"), true
		}
		join := " && "
		if op == "any" {
			join = " || "
		}
		return "(" + strings.Join(preds, join) + ")", true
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
	case "target_family":
		if value == "unix" || value == "windows" {
			return platformExpr(value)
		}
	case "target_os":
		if value == "macos" {
			value = "darwin"
		}
		return fmt.Sprintf("runtime.GOOS == %q", value), true
	}
	return "", false
}

// A build feature or another unsupported cfg expression needs a decision
// from the app author. Keep the field and any independent platform guards.
func fieldConditions(s string, f RustField) (string, []string) {
	var predicates, warnings []string
	for _, raw := range f.Cfg {
		if condition, ok := platformExpr(raw); ok {
			predicates = append(predicates, condition)
		} else {
			warnings = append(warnings, fmt.Sprintf("struct %s.%s needs manual translation for cfg(%s)", s, f.GoName, raw))
		}
	}
	return strings.Join(predicates, " && "), warnings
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
	if (guard != "" || f.explicitKey()) && omitSerdeField(f) {
		if guard != "" {
			guard += " && "
		}
		switch {
		case strings.HasPrefix(f.GoType, "*"):
			guard += "src." + f.GoName + "!=nil"
		case f.GoType == "bool":
			guard += "src." + f.GoName
		default:
			guard += "len(src." + f.GoName + ")>0"
		}
	}
	return guard
}
