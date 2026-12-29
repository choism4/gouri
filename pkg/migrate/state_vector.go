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
func (b *pluginBuilder) managedElements(items []string) (string, []string) {
	var suffix string
	for _, item := range items {
		if m := managedNumber.FindStringSubmatch(item); m != nil && m[3] != "" {
			suffix = m[3]
			break
		}
	}
	var typ string
	values := make([]string, len(items))
	for i, item := range items {
		if m := managedNumber.FindStringSubmatch(item); m != nil && m[3] == "" {
			item += suffix
		}
		t, value := b.managedValue(item)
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

func (b *pluginBuilder) managedVector(expr string) (string, string) {
	var body string
	if prefix, tail, found := strings.Cut(expr, "!"); found && !strings.ContainsAny(prefix, "([{\"") {
		switch b.scope.pluginPath(strings.TrimSpace(prefix)) {
		case "vec", "std::vec", "alloc::vec":
		default:
			return "", ""
		}
		body = strings.TrimSpace(tail)
	} else if name, arg, ok := b.call(expr); ok {
		if path, found := strings.CutSuffix(name, "::from"); found && standardVector(path) {
			body = arg
		} else if path, found := strings.CutSuffix(name, "::new"); found && arg == "" {
			// Vec::new() alone has no element type. The explicit turbofish does.
			base, rest, typed := strings.Cut(path, "::<")
			if typed && standardVector(base) && strings.HasSuffix(rest, ">") {
				rust := b.scope.importedPath(strings.TrimSpace(strings.TrimSuffix(rest, ">")))
				if element := managedScalar(rust); element != "" {
					typ := managedSliceType(element)
					return typ, typ + "{}"
				}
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
		count := strings.TrimSpace(parts[1])
		m := managedNumber.FindStringSubmatch(count)
		if m == nil || m[1] != "" || (m[3] != "" && m[3] != "usize") {
			return "", ""
		}
		n, err := strconv.ParseUint(strings.ReplaceAll(m[2], "_", ""), 10, 31)
		if err != nil {
			return "", ""
		}
		elem, x := b.managedValue(strings.TrimSpace(parts[0]))
		if !repeatableState(elem) {
			return "", ""
		}
		typ := managedSliceType(elem)
		return typ, "slices.Repeat(" + typ + "{" + x + "}," + strconv.FormatUint(n, 10) + ")"
	}
	elem, items := b.managedElements(menuArgs(body))
	if elem == "" {
		return "", ""
	}
	typ := managedSliceType(elem)
	return typ, typ + "{" + strings.Join(items, ",") + "}"
}
