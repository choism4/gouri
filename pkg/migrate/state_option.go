package migrate

import (
	"slices"
	"strings"
)

const rustOption = "std::option::Option"

func standardOption(m *rustModule, path string) bool {
	switch strings.TrimPrefix(path, "::") {
	case rustOption, "core::option::Option":
		return true
	case "Option":
		return !slices.Contains(m.enumNames, "Option")
	}
	return false
}

// Variant type arguments may follow either the enum or the variant.
// Keep nested parameters intact, including the comma in a HashMap.
func stateTypeArgument(path string) (name, rule string) {
	at := strings.Index(path, "::<")
	if at < 0 {
		return path, ""
	}
	end, _ := matchBalanced(path, at+2, '<', '>')
	if end < at+4 || path[end-1] != '>' {
		return "", ""
	}
	rule = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(path[at+3:end-1]), ","))
	if rule == "" || len(menuArgs(rule)) != 1 {
		return "", ""
	}
	return path[:at] + path[end:], rule
}

// None must use the type of its declaration or its explicit Rust type.
// Looking at command arguments here could register the wrong State<T>.
func optionPayload(m *rustModule, rust string) string {
	rust = strings.TrimSpace(rust)
	raw, _, generic := strings.Cut(rust, "<")
	raw = strings.TrimSpace(raw)
	path := m.pluginPath(raw)
	if !generic {
		return managedScalar(path)
	}
	inner, valid := unwrapGenericType(rust, raw)
	if !valid {
		return ""
	}
	switch {
	case standardVector(path):
		if elem := managedScalar(m.importedPath(inner)); elem != "" {
			return managedSliceType(elem)
		}
	case standardHashMap(path):
		if k, v, ok := stateMapTypes(m, inner); ok {
			return "map[" + managedScalar(k) + "]" + managedScalar(v)
		}
	case standardOption(m, path):
		if elem := optionPayload(m, inner); elem != "" {
			return "*" + elem
		}
	}
	return ""
}

// A nil pointer is a registered None. It must retain its static type
// even when the value is passed directly to WithState or Manage.
func (b *pluginBuilder) managedOption(expr string, m *rustModule, rust string) (string, string) {
	name, arg, called := b.call(expr)
	if !called {
		if strings.ContainsAny(expr, "({[\"") {
			return "", ""
		}
		name = b.scope.pluginPath(expr)
	}
	path, explicit := stateTypeArgument(name)
	path = strings.TrimPrefix(path, "::")
	variant := path
	if i := strings.LastIndex(path, "::"); i >= 0 {
		if !standardOption(b.scope, path[:i]) {
			return "", ""
		}
		variant = path[i+2:]
	} else if b.stateRecords != nil && b.stateRecords.lookup(b.scope, path) != nil {
		return "", ""
	}
	if variant != "None" && variant != "Some" && !(variant == "default" && strings.Contains(path, "::")) {
		return "", ""
	}
	expected := optionPayload(m, rust)
	if rust != "" && expected == "" {
		return "", ""
	}
	if explicit != "" {
		t := optionPayload(b.scope, explicit)
		if t == "" || expected != "" && t != expected {
			return "", ""
		}
		m, rust, expected = b.scope, explicit, t
	}
	if variant != "Some" {
		if expected == "" || called != (variant == "default") || arg != "" {
			return "", ""
		}
		typ := "*" + expected
		return typ, "(" + typ + ")(nil)"
	}
	if !called || arg == "" {
		return "", ""
	}
	var inner, value string
	if rust == "" || expected == "tauricmd.StaticStr" {
		inner, value = b.managedValue(arg)
	} else {
		inner, value = b.stateField(m, rust, arg)
	}
	if inner == "" || value == "" || expected != "" && inner != expected {
		return "", ""
	}
	return "*" + inner, "gourirt.Some(" + value + ")"
}
