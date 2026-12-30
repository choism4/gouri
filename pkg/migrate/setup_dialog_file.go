package migrate

import (
	"fmt"
	"strconv"
	"strings"
)

// A backend file picker returns a selection to its callback. Only a guest
// plugin command grants the frontend access to the selected paths.
func (p *setupParser) fileDialog(stmt string, pos int, lookup func(string) *setupStep) string {
	var chain, prepare strings.Builder
	chain.WriteString("dialog.File()")
	for pos < len(stmt) {
		method, arg, end := setupNextMethod(stmt, pos)
		value := ""
		var kind string
		switch method {
		case "set_title", "set_file_name":
			value = p.label(arg)
		case "set_parent":
			value = dialogParent(arg, lookup)
		case "set_can_create_directories":
			value = p.setupLiteral(arg, "bool")
		case "add_filter":
			value = p.dialogFilter(arg)
		case "set_directory":
			pre, path := p.dialogDirectory(arg, "Dialog"+strconv.Itoa(pos))
			prepare.WriteString(pre)
			value = path
		case "pick_folder", "pick_file", "save_file":
			kind = "*string"
		case "pick_folders", "pick_files":
			kind = "*[]string"
		default:
			return ""
		}
		if kind != "" {
			if end != len(stmt) {
				return ""
			}
			callback := dialogCallback{pluginBuilder: p.pluginBuilder, lookup: lookup, kind: kind}
			value = callback.parse(arg)
		}
		if value == "" {
			return ""
		}
		fmt.Fprintf(&chain, ".%s(%s)", rustIdentToGoPascal(method), value)
		if kind != "" {
			return dialogCall(prepare.String(), chain.String())
		}
		pos = end
	}
	return ""
}

func (b *pluginBuilder) dialogFilter(arg string) string {
	pair := menuArgs(arg)
	if len(pair) != 2 {
		return ""
	}
	name := b.label(pair[0])
	array, ref := strings.CutPrefix(pair[1], "&")
	array = strings.TrimSpace(array)
	if name == "" || !ref || !strings.HasPrefix(array, "[") || !strings.HasSuffix(array, "]") {
		return ""
	}
	entries := menuArgs(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(array[1:len(array)-1]), ",")))
	for i, ext := range entries {
		entries[i] = b.label(ext)
		if entries[i] == "" {
			return ""
		}
	}
	return name + ",[]string{" + strings.Join(entries, ",") + "}"
}

// Resolve path lookups when the application starts, never on the machine
// running migrate. Keep string concatenation distinct from PathBuf::join.
func (p *setupParser) dialogDirectory(expr, index string) (string, string) {
	if path := p.setupPath(expr); path != "" {
		return "", path
	}
	if pre, path := p.scopePath(expr, index); path != "" {
		return pre, path
	}
	parts := splitTopLevel(expr, '+')
	if len(parts) == 0 || len(parts) > 2 {
		return "", ""
	}
	first := strings.TrimSpace(parts[0])
	open := strings.IndexByte(first, '(')
	if open < 1 || p.scope.pluginPath(strings.TrimSpace(first[:open])) != "std::env::var" {
		return "", ""
	}
	arg, end := setupArguments(first, open)
	if end == 0 {
		return "", ""
	}
	key := p.label(arg)
	stop, ok := consumeBuilderResult(first, end)
	if key == "" || !ok || stop != len(first) {
		return "", ""
	}
	variable := "dir" + index
	value := variable
	if len(parts) == 2 {
		suffix := p.label(parts[1])
		if suffix == "" {
			return "", ""
		}
		value += "+" + suffix
	}
	pre := fmt.Sprintf("%s,ok:=os.LookupEnv(%s)\nif !ok||!utf8.ValidString(%s){return fmt.Errorf(\"missing or invalid dialog directory variable\")}\n", variable, key, variable)
	return pre, value
}

func (c dialogCallback) isFile() bool { return c.kind == "*string" || c.kind == "*[]string" }

func (c dialogCallback) filePattern(expr string) (string, string) {
	v, tail, ok := parseEventVariant(strings.TrimSpace(expr))
	if !ok || tail != "" {
		return "", ""
	}
	switch c.scope.pluginPath(v.variant) {
	case "None", "Option::None", "std::option::Option::None", "core::option::Option::None":
		if v.form == 0 {
			return "answer==nil", ""
		}
	case "Some", "Option::Some", "std::option::Option::Some", "core::option::Option::Some":
		name, end := readIdent(v.fields, 0)
		if v.form == '(' && name != "" && end == len(v.fields) {
			if name == "_" {
				name = ""
			}
			return "answer!=nil", name
		}
	}
	return "", ""
}
