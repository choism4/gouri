package migrate

import (
	"strconv"
	"strings"
)

func standardVector(path string) bool {
	return path == "Vec" || path == "std::vec::Vec" || path == "alloc::vec::Vec"
}

func managedSliceType(element string) string {
	if element == "uint8" {
		return "tauricmd.Bytes"
	}
	return "[]" + element
}

// Rust infers the type from the initializer, independently of any State
// argument. For example vec![0, 255u8] registers Vec<u8>, whereas vec![0,255]
// registers Vec<i32>. Never infer a type from the first command to run.
func (b *pluginBuilder) managedElements(items []string, rust string) (string, []string) {
	if rust == "" {
		for _, item := range items {
			if m := managedNumber.FindStringSubmatch(item); m != nil && m[3] != "" {
				rust = m[3]
				break
			}
		}
	}
	typ := managedScalar(rust)
	values := make([]string, len(items))
	for i, item := range items {
		var t, value string
		if rust == "" || typ == "tauricmd.StaticStr" {
			t, value = b.managedValue(item)
		} else {
			t, value = b.stateScalar(rust, item)
		}
		if t == "" || (typ != "" && t != typ) {
			return "", nil
		}
		typ, values[i] = t, value
	}
	return typ, values
}

// Only repeat immutable scalar values. Repeating a Go slice or a value
// containing one would share its backing storage across Rust clones.
func repeatableState(t string) bool {
	switch t {
	case "string", "tauricmd.StaticStr", "bool", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
		return true
	}
	return false
}

func stateCount(arg string) string {
	m := managedNumber.FindStringSubmatch(strings.TrimSpace(arg))
	if m == nil || m[1] != "" || (m[3] != "" && m[3] != "usize") {
		return ""
	}
	n, err := strconv.ParseUint(strings.ReplaceAll(m[2], "_", ""), 10, 31)
	if err != nil {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

// The defining module supplies a field's element type. An explicit
// Vec::<T> at the construction site uses that site's imports instead.
func (b *pluginBuilder) managedVector(expr, rust string) (string, string) {
	if rust != "" && managedScalar(rust) == "" {
		return "", ""
	}
	var body string
	if prefix, tail, found := strings.Cut(expr, "!"); found && !strings.ContainsAny(prefix, "([{\"") {
		switch b.scope.pluginPath(strings.TrimSpace(prefix)) {
		case "vec", "std::vec", "alloc::vec":
			body = strings.TrimSpace(tail)
		default:
			return "", ""
		}
	} else if name, arg, ok := b.call(expr); ok {
		at := strings.LastIndex(name, "::")
		if at < 0 {
			return "", ""
		}
		path, method := name[:at], name[at+2:]
		if base, rest, typed := strings.Cut(path, "::<"); typed {
			if !strings.HasSuffix(rest, ">") {
				return "", ""
			}
			item := b.scope.importedPath(strings.TrimSpace(strings.TrimSuffix(rest, ">")))
			if managedScalar(item) == "" || (rust != "" && managedScalar(rust) != managedScalar(item)) {
				return "", ""
			}
			path, rust = base, item
		}
		if !standardVector(path) && !(method == "default" && (path == "Default" || path == "std::default::Default" || path == "core::default::Default")) {
			return "", ""
		}
		switch method {
		case "from":
			body = arg
		case "new", "default":
			if arg == "" && rust != "" {
				typ := managedSliceType(managedScalar(rust))
				return typ, typ + "{}"
			}
		case "with_capacity":
			if n := stateCount(arg); n != "" && rust != "" {
				typ := managedSliceType(managedScalar(rust))
				return typ, "make(" + typ + ",0," + n + ")"
			}
		}
	}
	if len(body) < 2 || body[0] != '[' || body[len(body)-1] != ']' {
		return "", ""
	}
	if end, _ := matchBalanced(body, 0, '[', ']'); end != len(body) {
		return "", ""
	}
	body = strings.TrimSpace(body[1 : len(body)-1])
	if parts := splitTopLevel(body, ';'); len(parts) == 2 {
		n := stateCount(parts[1])
		elem, x := b.managedElements([]string{strings.TrimSpace(parts[0])}, rust)
		if n == "" || !repeatableState(elem) {
			return "", ""
		}
		typ := managedSliceType(elem)
		return typ, "slices.Repeat(" + typ + "{" + x[0] + "}," + n + ")"
	}
	elem, items := b.managedElements(menuArgs(body), rust)
	if elem == "" {
		return "", ""
	}
	typ := managedSliceType(elem)
	return typ, typ + "{" + strings.Join(items, ",") + "}"
}
