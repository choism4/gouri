package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var dialogSetupCall = regexp.MustCompile(`\.\s*dialog\s*\(`)

// DialogExt uses the same application-managed plugin for every receiver.
// A window becomes the parent only with an explicit parent() call.
func (p *setupParser) dialogStatement(stmt string, lookup func(string) *setupStep) string {
	receiver, pos := readIdent(stmt, 0)
	if receiver == "" || receiver == "_" || receiver != p.app && lookup(receiver) == nil {
		return ""
	}
	method, arg, end := setupNextMethod(stmt, pos)
	if receiver == p.app && method == "handle" && arg == "" {
		method, arg, end = setupNextMethod(stmt, end)
	}
	if method != "dialog" || arg != "" {
		return ""
	}
	method, arg, end = setupNextMethod(stmt, end)
	if method == "file" && arg == "" {
		return p.fileDialog(stmt, end, lookup)
	}
	if method != "message" {
		return ""
	}
	text := p.label(arg)
	if text == "" {
		return ""
	}
	var chain strings.Builder
	fmt.Fprintf(&chain, "dialog.Message(%s)", text)
	for end < len(stmt) {
		method, arg, end = setupNextMethod(stmt, end)
		var value string
		switch method {
		case "title":
			value = p.label(arg)
		case "kind":
			switch p.scope.pluginPath(arg) {
			case "tauri_plugin_dialog::MessageDialogKind::Info":
				value = "tauriplugin.DialogInfo"
			case "tauri_plugin_dialog::MessageDialogKind::Warning":
				value = "tauriplugin.DialogWarning"
			case "tauri_plugin_dialog::MessageDialogKind::Error":
				value = "tauriplugin.DialogError"
			}
		case "buttons":
			value = p.dialogButtons(arg)
		case "parent":
			value = dialogParent(arg, lookup)
		case "show", "show_with_result":
			if end != len(stmt) {
				return ""
			}
			cb := dialogCallback{pluginBuilder: p.pluginBuilder, lookup: lookup, kind: "bool"}
			if method == "show_with_result" {
				cb.kind = "tauriplugin.MessageDialogResult"
			}
			value = cb.parse(arg)
		default:
			return ""
		}
		if value == "" {
			return ""
		}
		fmt.Fprintf(&chain, ".%s(%s)", rustIdentToGoPascal(method), value)
		if method == "show" || method == "show_with_result" {
			return dialogCall("", chain.String())
		}
	}
	return ""
}

func (b *pluginBuilder) dialogButtons(expr string) string {
	const prefix = "tauri_plugin_dialog::MessageDialogButtons::"
	variant := b.scope.pluginPath(expr)
	if name, arg, ok := b.call(expr); ok {
		var fn string
		var n int
		switch name {
		case prefix + "OkCustom":
			fn, n = "ButtonOKCustom", 1
		case prefix + "OkCancelCustom":
			fn, n = "ButtonOKCancelCustom", 2
		case prefix + "YesNoCancelCustom":
			fn, n = "ButtonYesNoCancelCustom", 3
		default:
			return ""
		}
		args := menuArgs(arg)
		if len(args) != n {
			return ""
		}
		for i, s := range args {
			if args[i] = b.label(s); args[i] == "" {
				return ""
			}
		}
		return "tauriplugin." + fn + "(" + strings.Join(args, ",") + ")"
	}
	var kind string
	switch variant {
	case prefix + "Ok":
		kind = "DialogOK"
	case prefix + "OkCancel":
		kind = "DialogOKCancel"
	case prefix + "YesNo":
		kind = "DialogYesNo"
	case prefix + "YesNoCancel":
		kind = "DialogYesNoCancel"
	default:
		return ""
	}
	return "tauriplugin.MessageDialogButtons{Kind:tauriplugin." + kind + "}"
}

type dialogCallback struct {
	kind, bound string
	*pluginBuilder
	lookup func(string) *setupStep
	param  string
}

func (c dialogCallback) parse(expr string) string {
	closure := eventClosure.FindStringSubmatch(expr)
	if closure == nil || closure[2] != "" {
		return ""
	}
	c.param = closure[1]
	body := strings.TrimSpace(expr[len(closure[0]):])
	if strings.HasPrefix(body, "{") {
		inside, rest, ok := eventBlock(body)
		if !ok || rest != "" {
			return ""
		}
		body = inside
	}
	code, ok := c.body(body)
	if !ok {
		return ""
	}
	return "func(answer " + c.kind + "){" + code + "}"
}

// Keep both branches of a decision or leave the whole setup for manual
// translation. A callback may run after setup returns, so retain the original
// window handle even if the application later reuses its label.
func (c dialogCallback) body(body string) (string, bool) {
	keyword, _ := readIdent(body, 0)
	if keyword == "match" {
		return c.match(body)
	}
	if keyword == "if" {
		open := strings.IndexByte(body, '{')
		if open < 0 || c.param == "_" {
			return "", false
		}
		condition, bound := c.condition(body[2:open])
		if condition == "" {
			return "", false
		}
		yes, rest, ok := eventBlock(body[open:])
		if !ok {
			return "", false
		}
		branch := c
		branch.bound = bound
		positive, ok := branch.actions(yes)
		if !ok {
			return "", false
		}
		code := "if " + condition + "{" + positive + "}"
		if m := setupElse.FindStringIndex(rest); m != nil {
			no, tail, ok := eventBlock(strings.TrimSpace(rest[m[1]:]))
			if !ok {
				return "", false
			}
			negative, ok := c.actions(no)
			if !ok {
				return "", false
			}
			code += "else{" + negative + "}"
			rest = tail
		}
		return code, rest == "" || rest == ";"
	}
	return c.actions(body)
}

func (c dialogCallback) actions(body string) (string, bool) {
	var out strings.Builder
	for _, stmt := range splitTopLevel(body, ';') {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" || stmt == "()" {
			continue
		}
		if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
			if decl[1] != "_" {
				return "", false
			}
			stmt = stmt[len(decl[0]):]
		}
		receiver, pos := readIdent(stmt, 0)
		win := c.lookup(receiver)
		if win == nil || win.nativeView || receiver == c.param || receiver == c.bound {
			return "", false
		}
		method, discard := c.action(strings.TrimSpace(stmt[pos:]))
		if method == "" {
			return "", false
		}
		call := win.use() + "." + method
		if discard {
			fmt.Fprintf(&out, "_ = %s\n", call)
		} else {
			fmt.Fprintf(&out, "if err:=%s;err!=nil{panic(err)}\n", call)
		}
	}
	return out.String(), true
}

func dialogParent(arg string, lookup func(string) *setupStep) string {
	if name, ref := strings.CutPrefix(arg, "&"); ref {
		if w := lookup(strings.TrimSpace(name)); w != nil && !w.nativeView {
			return w.use()
		}
	}
	return ""
}

func dialogCall(prepare, chain string) string {
	return fmt.Sprintf("{dialog,err:=tauriplugin.DialogFor(app);if err!=nil{return err}\n%s\nif err:=%s;err!=nil{return err}\n}\n", prepare, chain)
}
