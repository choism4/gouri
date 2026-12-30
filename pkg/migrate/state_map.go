package migrate

import "strings"

const rustHashMap = "std::collections::HashMap"

func standardHashMap(path string) bool {
	return path == rustHashMap || path == "std::collections::hash_map::HashMap"
}

func stateMapTypes(module *rustModule, params string) (string, string, bool) {
	types := menuArgs(params)
	if len(types) != 2 {
		return "", "", false
	}
	key := module.importedPath(types[0])
	value := module.importedPath(types[1])
	if !stateLiteralType(managedScalar(key)) || managedScalar(value) == "" {
		return "", "", false
	}
	return key, value, true
}

// Use the declaring field or an explicit HashMap::<K,V> to type an
// empty map. For HashMap::from, infer each column independently.
func (b *pluginBuilder) managedMap(expr, key, value string) (string, string) {
	name, arg, ok := b.call(expr)
	if !ok {
		return "", ""
	}
	at := strings.LastIndex(name, "::")
	if at < 0 {
		return "", ""
	}
	path, method := name[:at], name[at+2:]
	if base, params, typed := strings.Cut(path, "::<"); typed {
		if !strings.HasSuffix(params, ">") {
			return "", ""
		}
		k, v, ok := stateMapTypes(b.scope, strings.TrimSuffix(params, ">"))
		if !ok || key != "" && (managedScalar(k) != managedScalar(key) || managedScalar(v) != managedScalar(value)) {
			return "", ""
		}
		path, key, value = base, k, v
	}
	if !standardHashMap(path) && !(method == "default" && key != "" && (path == "Default" || path == "std::default::Default" || path == "core::default::Default")) {
		return "", ""
	}
	if method == "from" {
		return b.mapFromEntries(arg, key, value)
	}
	if key == "" || value == "" {
		return "", ""
	}
	typ := "map[" + managedScalar(key) + "]" + managedScalar(value)
	switch method {
	case "new", "default":
		if arg == "" {
			return typ, typ + "{}"
		}
	case "with_capacity":
		if n := stateCount(arg); n != "" {
			return typ, "make(" + typ + "," + n + ")"
		}
	}
	return "", ""
}

func (b *pluginBuilder) mapFromEntries(arg, key, value string) (string, string) {
	if len(arg) < 2 || arg[0] != '[' || arg[len(arg)-1] != ']' {
		return "", ""
	}
	if end, _ := matchBalanced(arg, 0, '[', ']'); end != len(arg) {
		return "", ""
	}
	var keys, values []string
	for _, entry := range menuArgs(arg[1 : len(arg)-1]) {
		if len(entry) < 2 || entry[0] != '(' || entry[len(entry)-1] != ')' {
			return "", ""
		}
		pair := menuArgs(entry[1 : len(entry)-1])
		if len(pair) != 2 {
			return "", ""
		}
		keys, values = append(keys, pair[0]), append(values, pair[1])
	}
	k, ks := b.managedElements(keys, key)
	v, vs := b.managedElements(values, value)
	if !stateLiteralType(k) || v == "" {
		return "", ""
	}
	// The Rust constructors keep the last value for a duplicate key.
	// All keys here are normalized scalar literals, so duplicates can
	// be folded before emitting a Go map literal.
	last := make(map[string]int, len(ks))
	for i, key := range ks {
		last[key] = i
	}
	var entries []string
	for i, key := range ks {
		if last[key] == i {
			entries = append(entries, key+":"+vs[i])
		}
	}
	typ := "map[" + k + "]" + v
	return typ, typ + "{" + strings.Join(entries, ",") + "}"
}
