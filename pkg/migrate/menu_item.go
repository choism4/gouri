package migrate

import (
	"fmt"
	"strings"
)

// Menu item callbacks receive the actual activated item. Looking up the
// item again by ID could return a different one when IDs are shared.
func (b *pluginBuilder) menuItemHandler(kind, expr string) string {
	expr = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ","))
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[1] == "_" || m[2] == "" || m[1] == m[2] {
		return ""
	}
	h := desktopListener{pluginBuilder: b, app: m[1], event: m[2], itemKind: kind, icon: true, run: true}
	h.boundValue = h.itemValue
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	code := h.menuActions(strings.TrimSpace(strings.TrimSuffix(body, ";")))
	if code == "" {
		return ""
	}
	return "func(selected core.ActivatedMenuItem,id string){\nitem:=selected.(*gourirt." + kind + ")\napp,err:=gourirt.AppHandleFor(item.AppHandle());if err!=nil{panic(err)}\n_ = app\n" + code + "\n}"
}

// Preserve left-to-right evaluation, including reads after a setter.
func (h desktopListener) itemValue(expr string) string {
	if (desktopListener{event: h.app}).isID(expr) {
		return "item.ID()"
	}
	receiver, pos := readIdent(expr, 0)
	if receiver != h.app {
		return ""
	}
	method, arg, end := setupNextMethod(expr, pos)
	if end == 0 || arg != "" {
		return ""
	}
	tail, discard, ok := setupResult(expr, end)
	if !ok || tail != "" || discard {
		return ""
	}
	var typ, fn string
	switch method {
	case "text":
		typ, fn = "string", "Text"
	case "is_enabled":
		typ, fn = "bool", "IsEnabled"
	case "is_checked":
		if h.itemKind != "CheckMenuItem" {
			return ""
		}
		typ, fn = "bool", "IsChecked"
	default:
		return ""
	}
	return fmt.Sprintf("func()%s{value,err:=item.%s();if err!=nil{panic(err)};return value}()", typ, fn)
}

func (h desktopListener) itemAction(expr string) (string, bool) {
	method, arg, end := setupNextMethod(expr, 0)
	if end == 0 {
		return "", false
	}
	tail, discard, ok := setupResult(expr, end)
	if !ok || tail != "" {
		return "", false
	}
	switch method {
	case "set_text":
		if label := h.label(arg); label != "" {
			return "item.SetText(" + label + ")", discard
		}
	case "set_enabled":
		if menuBool(arg) {
			return "item.SetEnabled(" + arg + ")", discard
		}
	case "set_checked":
		if h.itemKind == "CheckMenuItem" && menuBool(arg) {
			return "item.SetChecked(" + arg + ")", discard
		}
	case "set_accelerator":
		p := menuParser{pluginBuilder: h.pluginBuilder}
		if key, ok := p.optionalText(arg); ok {
			if key == "" {
				return "item.SetAccelerator(nil)", discard
			}
			return "item.SetAccelerator(func()*string{key:=" + key + ";return &key}())", discard
		}
	}
	return "", false
}
