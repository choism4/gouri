package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	appMenuCall     = regexp.MustCompile(`\.\s*menu\s*\(`)
	appSetMenu      = regexp.MustCompile(`\.\s*set_menu\s*\(`)
	appMenuListener = regexp.MustCompile(`\.\s*on_menu_event\s*\(`)
	menuConstructor = regexp.MustCompile(`^([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*::\s*(\w+)\s*\(`)
	menuClosure     = regexp.MustCompile(`^\s*(?:move\s+)?\|\s*([a-zA-Z_]\w*)\s*\|\s*`)
)

// Menu discovery also sees unconnected menus, tray items and local helpers.
// Only install the tree returned from the actual Builder::menu closure.
// A second reference to the same item would require a shared native handle.
type menuParser struct {
	*pluginBuilder
	app    string
	locals map[string]*menuNode
}
type menuNode struct {
	kind, id, label, key, role string
	disabled, checked, used    bool
	items                      []*menuNode
}

func (b *pluginBuilder) applicationMenu(expr string) string {
	match := menuClosure.FindStringSubmatch(expr)
	if match == nil {
		return ""
	}
	p := menuParser{pluginBuilder: b, app: match[1], locals: map[string]*menuNode{}}
	body := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[len(match[0]):]), ","))
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	stmts := splitTopLevel(body, ';')
	if len(stmts) == 0 {
		return ""
	}
	for _, stmt := range stmts[:len(stmts)-1] {
		if !p.declare(strings.TrimSpace(stmt)) {
			return ""
		}
	}
	last := strings.TrimSpace(stmts[len(stmts)-1])
	var root *menuNode
	if name, arg, ok := b.call(last); ok && name == "Ok" {
		root = p.value(arg)
	} else {
		root = p.parse(last, false)
	}
	if !p.complete(root) {
		return ""
	}
	prefix, menu := root.expression()
	return prefix + "opts=append(opts,gourirt.WithAppMenu(" + menu + "))\n"
}

func (p *menuParser) complete(root *menuNode) bool {
	if root == nil || (root.kind != "Menu" && root.kind != "Default") {
		return false
	}
	for _, n := range p.locals {
		if !n.used {
			return false
		}
	}
	return true
}

// Keep each tree local to its construction. A borrowed item is consumed
// once, so sharing, cycles and edits after attachment need a manual port.
func (p *menuParser) declare(stmt string) bool {
	if m := setupLet.FindStringSubmatch(stmt); m != nil {
		if m[1] == p.app || m[1] == "_" || p.locals[m[1]] != nil {
			return false
		}
		n := p.parse(strings.TrimSpace(stmt[len(m[0]):]), true)
		if n == nil {
			return false
		}
		p.locals[m[1]] = n
		return true
	}
	name, pos := readIdent(stmt, 0)
	n := p.locals[name]
	if n == nil || n.used || (n.kind != "Menu" && n.kind != "Submenu") {
		return false
	}
	method := setupMethod.FindStringSubmatch(stmt[pos:])
	if method == nil || (method[1] != "append" && method[1] != "append_items") {
		return false
	}
	open := pos + len(method[0]) - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return false
	}
	stop, ok := consumeBuilderResult(stmt, end)
	if !ok || strings.TrimSpace(stmt[stop:]) != "" {
		return false
	}
	args := menuArgs(stmt[open+1 : end-1])
	return len(args) == 1 && p.items(n, args[0], method[1] == "append_items") && !n.used
}

func (p *menuParser) appRef(expr string) bool {
	return expr == p.app || strings.Join(strings.Fields(expr), "") == p.app+".handle()"
}

// A setup call consumes the complete tree here. Do not move it earlier:
// the builder menu may already be installed and windows can exist.
func (p *menuParser) setMenu(stmt string) *menuNode {
	if m := setupLet.FindStringSubmatch(stmt); m != nil && m[1] == "_" {
		stmt = strings.TrimSpace(stmt[len(m[0]):])
	}
	match := appSetMenu.FindStringIndex(stmt)
	if match == nil || !p.appRef(strings.TrimSpace(stmt[:match[0]])) {
		return nil
	}
	open := match[1] - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return nil
	}
	stop, ok := consumeBuilderResult(stmt, end)
	if !ok || strings.TrimSpace(stmt[stop:]) != "" {
		return nil
	}
	args := menuArgs(stmt[open+1 : end-1])
	if len(args) != 1 {
		return nil
	}
	root := p.value(args[0])
	if !p.complete(root) {
		return nil
	}
	return root
}

func menuArgs(expr string) []string {
	args := splitTopLevel(strings.TrimSpace(expr), ',')
	for i := range args {
		args[i] = strings.TrimSpace(args[i])
	}
	return args
}

func (p *menuParser) value(raw string) *menuNode {
	name := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "&"))
	if n := p.locals[name]; n != nil {
		if n.used {
			return nil
		}
		n.used = true
		return n
	}
	return p.parse(name, true)
}

func (p *menuParser) items(n *menuNode, s string, multiple bool) bool {
	args := []string{s}
	if multiple {
		s = strings.TrimSpace(strings.TrimPrefix(s, "&"))
		if !matchesOuterDelim(s, '[', ']') {
			return false
		}
		args = menuArgs(s[1 : len(s)-1])
	}
	for _, arg := range args {
		item := p.value(arg)
		if item == nil || item.kind == "Menu" || item.kind == "Default" {
			return false
		}
		n.items = append(n.items, item)
	}
	return true
}

func (p *menuParser) parse(s string, unwrap bool) *menuNode {
	m := menuConstructor.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	kind := p.scope.pluginPath(m[1])
	if strings.HasPrefix(kind, "tauri::menu::") {
		kind = strings.TrimPrefix(kind, "tauri::menu::")
	} else if len(p.scope.globs) != 1 || p.scope.globs[0] != p.scope.path+"::tauri::menu" {
		return nil
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(s, open, '(', ')')
	if end <= open+1 || s[end-1] != ')' {
		return nil
	}
	base, builder := strings.CutSuffix(kind, "Builder")
	n := &menuNode{kind: base, checked: base == "CheckMenuItem"}
	if !p.init(n, builder, m[2], menuArgs(s[open+1:end-1])) {
		return nil
	}
	for builder {
		call := setupMethod.FindStringSubmatch(s[end:])
		if call == nil {
			return nil
		}
		open = end + len(call[0]) - 1
		end, _ = matchBalanced(s, open, '(', ')')
		if end <= open+1 || s[end-1] != ')' {
			return nil
		}
		a := menuArgs(s[open+1 : end-1])
		if call[1] == "build" {
			if n.kind == "Menu" || n.kind == "Submenu" {
				if len(a) != 0 {
					return nil
				}
			} else if len(a) != 1 || !p.appRef(a[0]) {
				return nil
			}
			break
		}
		if !p.edit(n, call[1], a) {
			return nil
		}
	}
	if unwrap {
		var ok bool
		if end, ok = consumeBuilderResult(s, end); !ok {
			return nil
		}
	}
	if strings.TrimSpace(s[end:]) != "" {
		return nil
	}
	return n
}

func menuBool(s string) bool { return s == "true" || s == "false" }
func menuNone(s string) bool {
	switch strings.Join(strings.Fields(s), "") {
	case "None", "None::<&str>", "None::<String>":
		return true
	}
	return false
}
func (p *menuParser) optionalText(expr string) (string, bool) {
	if menuNone(expr) {
		return "", true
	}
	name, arg, ok := p.call(expr)
	if !ok || name != "Some" {
		return "", false
	}
	v := p.label(arg)
	return v, v != "" && v != `""`
}

func (p *menuParser) init(n *menuNode, builder bool, method string, a []string) bool {
	container := n.kind == "Menu" || n.kind == "Submenu"
	if !builder || container {
		if len(a) == 0 || !p.appRef(a[0]) {
			return false
		}
		a = a[1:]
	}
	if n.kind == "PredefinedMenuItem" {
		return !builder && p.predefined(n, method, a, false)
	}
	if n.kind == "Menu" && !builder && method == "default" {
		n.kind = "Default"
		return len(a) == 0
	}
	withItems := method == "with_items" || method == "with_id_and_items"
	if withItems && (!container || builder) {
		return false
	}
	switch method {
	case "with_id", "with_id_and_items":
		if len(a) == 0 {
			return false
		}
		n.id = p.label(a[0])
		if n.id == "" || n.id == `""` {
			return false
		}
		a = a[1:]
	case "new", "with_items":
	default:
		return false
	}
	if n.kind != "Menu" {
		if len(a) == 0 {
			return false
		}
		n.label = p.label(a[0])
		if n.label == "" {
			return false
		}
		a = a[1:]
		if !builder {
			if len(a) == 0 || !menuBool(a[0]) {
				return false
			}
			n.disabled = a[0] == "false"
			a = a[1:]
		}
	}
	if container {
		if withItems {
			return len(a) == 1 && p.items(n, a[0], true)
		}
		return len(a) == 0
	}
	if n.kind != "MenuItem" && n.kind != "CheckMenuItem" {
		return false
	}
	if builder {
		return len(a) == 0
	}
	if n.kind == "CheckMenuItem" {
		if len(a) == 0 || !menuBool(a[0]) {
			return false
		}
		n.checked = a[0] == "true"
		a = a[1:]
	}
	if len(a) != 1 {
		return false
	}
	var ok bool
	n.key, ok = p.optionalText(a[0])
	return ok
}

func (p *menuParser) edit(n *menuNode, method string, a []string) bool {
	if len(a) == 1 {
		switch method {
		case "id":
			n.id = p.label(a[0])
			return n.id != "" && n.id != `""`
		case "enabled":
			n.disabled = a[0] == "false"
			return n.kind != "Menu" && menuBool(a[0])
		case "checked":
			n.checked = a[0] == "true"
			return n.kind == "CheckMenuItem" && menuBool(a[0])
		case "accelerator":
			n.key = p.label(a[0])
			return (n.kind == "MenuItem" || n.kind == "CheckMenuItem") && n.key != "" && n.key != `""`
		}
	}
	if n.kind != "Menu" && n.kind != "Submenu" {
		return false
	}
	var item menuNode
	switch method {
	case "item", "items":
		return len(a) == 1 && p.items(n, a[0], method == "items")
	case "text", "check":
		if len(a) != 2 {
			return false
		}
		item.kind = "MenuItem"
		if method == "check" {
			item.kind = "CheckMenuItem"
			item.checked = true
		}
		item.id, item.label = p.label(a[0]), p.label(a[1])
		if item.id == "" || item.id == `""` || item.label == "" {
			return false
		}
	default:
		if !p.predefined(&item, method, a, true) {
			return false
		}
	}
	n.items = append(n.items, &item)
	return true
}

func (p *menuParser) predefined(n *menuNode, method string, a []string, builder bool) bool {
	name, withText := strings.CutSuffix(method, "_with_text")
	if !builder && withText {
		return false
	}
	n.kind = "PredefinedMenuItem"
	n.role = rustIdentToGoPascal(name)
	switch name {
	case "separator":
		return !withText && len(a) == 0
	case "section_header":
		if withText || len(a) != 1 {
			return false
		}
		n.label = p.label(a[0])
		return n.label != ""
	case "about":
		if len(a) == 0 || !menuNone(a[len(a)-1]) {
			return false
		}
		a = a[:len(a)-1]
	case "bring_all_to_front", "paste_and_match_style", "delete", "zoom", "actual_size", "zoom_in", "zoom_out", "start_speaking", "stop_speaking", "start_dictation", "emoji_and_symbols":
	default:
		if !isKnownPredefinedMethod(name) {
			return false
		}
	}
	if builder && !withText {
		return len(a) == 0
	}
	if len(a) != 1 {
		return false
	}
	if builder {
		n.label = p.label(a[0])
		return n.label != "" && n.label != `""`
	}
	var ok bool
	n.label, ok = p.optionalText(a[0])
	return ok
}

func (n *menuNode) expression() (string, string) {
	var code strings.Builder
	boolPtr := false
	var write func(*menuNode)
	write = func(n *menuNode) {
		code.WriteString("{")
		if n.kind == "Default" {
			code.WriteString("Default:true,")
		}
		if n.id != "" {
			fmt.Fprintf(&code, "ID:%s,", n.id)
		}
		if n.role != "" {
			fmt.Fprintf(&code, "Role:%q,", n.role)
		}
		if n.label != "" {
			fmt.Fprintf(&code, "Label:%s,", n.label)
		}
		if n.disabled {
			boolPtr = true
			code.WriteString("Enabled:menuBool(false),")
		}
		if n.key != "" {
			fmt.Fprintf(&code, "Accelerator:%s,", n.key)
		}
		if n.kind == "CheckMenuItem" {
			boolPtr = true
			fmt.Fprintf(&code, "Checked:menuBool(%t),", n.checked)
		}
		if n.kind == "Menu" || n.kind == "Submenu" {
			if n.kind == "Menu" {
				code.WriteString("Items:")
			} else {
				code.WriteString("Submenu:")
			}
			code.WriteString("[]core.MenuItem{\n")
			for _, item := range n.items {
				write(item)
				code.WriteString(",\n")
			}
			code.WriteString("},")
		}
		code.WriteString("}")
	}
	write(n)
	prefix := "\n"
	if boolPtr {
		prefix += "menuBool:=func(v bool)*bool{return &v}\n"
	}
	return prefix, "gourirt.AppMenu" + code.String()
}
