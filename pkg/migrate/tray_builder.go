package migrate

import (
	"fmt"
	"strings"
)

// A tray created by setup enters the app's resources only when build
// succeeds. It must not become a configuration tray or an app menu.
type setupTray struct {
	options     string
	menuHandler string
	discard     bool
}

func mentionsSetupTray(m *rustModule, masked string) bool {
	if strings.Contains(masked, "TrayIconBuilder") {
		return true
	}
	for _, call := range rustPluginCall.FindAllStringSubmatch(masked, -1) {
		switch m.pluginPath(call[1]) {
		case "tauri::tray::TrayIconBuilder::new", "tauri::tray::TrayIconBuilder::with_id":
			return true
		}
	}
	return false
}

// Accept only a complete chain, including a build on the same application.
// An unconsumed declaration, a second owner of a menu item, or a later
// use of a bound tray handle leaves the setup for the Go implementer.
func (p *menuParser) tray(stmt string, bindings map[string]*setupStep) *setupTray {
	binding := ""
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil {
		binding = decl[1]
		if binding == p.app {
			return nil
		}
		stmt = strings.TrimSpace(stmt[len(decl[0]):])
	}
	m := menuConstructor.FindStringSubmatch(stmt)
	if m == nil {
		return nil
	}
	kind := p.scope.pluginPath(m[1])
	glob := len(p.scope.globs) == 1 && p.scope.globs[0] == p.scope.path+"::tauri::tray"
	if kind != "tauri::tray::TrayIconBuilder" && !(kind == "TrayIconBuilder" && glob) {
		return nil
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return nil
	}
	args := menuArgs(stmt[open+1 : end-1])
	var opts strings.Builder
	switch m[2] {
	case "new":
		if len(args) != 0 {
			return nil
		}
	case "with_id":
		if len(args) != 1 {
			return nil
		}
		id := p.label(args[0])
		if id == "" {
			return nil
		}
		fmt.Fprintf(&opts, "ID:trayString(%s),", id)
	default:
		return nil
	}
	var t setupTray
	var menu *menuNode
	seen := map[string]bool{}
	for {
		method := setupMethod.FindStringSubmatch(stmt[end:])
		if method == nil {
			return nil
		}
		open = end + len(method[0]) - 1
		end, _ = matchBalanced(stmt, open, '(', ')')
		if end <= open+1 || stmt[end-1] != ')' {
			return nil
		}
		raw := strings.TrimSpace(stmt[open+1 : end-1])
		key := method[1]
		if key == "menu_on_left_click" {
			key = "show_menu_on_left_click"
		}
		if seen[key] {
			return nil
		}
		seen[key] = true
		if key == "on_menu_event" {
			// The closure itself has a comma between parameters.
			t.menuHandler = p.menuHandler(raw, false)
			if t.menuHandler == "" {
				return nil
			}
			continue
		}
		a := menuArgs(raw)
		if len(a) != 1 {
			return nil
		}
		arg := a[0]
		switch key {
		case "build":
			if !p.appRef(arg) || menu == nil && len(p.locals) > 0 {
				return nil
			}
			tail, discard, ok := setupResult(stmt, end)
			if !ok || tail != "" {
				return nil
			}
			t.discard = discard
			t.options = opts.String()
			if binding != "" && binding != "_" {
				delete(bindings, binding)
			}
			return &t
		case "menu":
			menu = p.value(arg)
			if !p.complete(menu) {
				return nil
			}
			fmt.Fprintf(&opts, "Menu:&%s,", menu.expression())
		case "tooltip", "title", "autosave_name":
			v := p.label(arg)
			if v == "" {
				return nil
			}
			field := map[string]string{"tooltip": "Tooltip", "title": "Title", "autosave_name": "AutosaveName"}[key]
			fmt.Fprintf(&opts, "%s:trayString(%s),", field, v)
		case "icon_as_template", "show_menu_on_left_click", "show_menu_on_right_click":
			if !menuBool(arg) {
				return nil
			}
			if key == "icon_as_template" {
				if seen["icon_templated"] {
					return nil
				}
				fmt.Fprintf(&opts, "IconAsTemplate:%s,", arg)
			} else {
				field := "ShowMenuOnLeftClick"
				if key == "show_menu_on_right_click" {
					field = "ShowMenuOnRightClick"
				}
				fmt.Fprintf(&opts, "%s:menuBool(%s),", field, arg)
			}
		case "icon", "icon_templated":
			if seen["icon_as_template"] || seen["icon"] && seen["icon_templated"] || !p.defaultTrayIcon(arg) {
				return nil
			}
			opts.WriteString("DefaultWindowIcon:true,")
			if key == "icon_templated" {
				opts.WriteString("IconAsTemplate:true,")
			}
		default:
			return nil
		}
	}
}

func (p *menuParser) defaultTrayIcon(expr string) bool {
	s := strings.Join(strings.Fields(expr), "")
	s, ok := strings.CutPrefix(s, p.app+".")
	if !ok {
		return false
	}
	s = strings.TrimPrefix(s, "handle().")
	switch s {
	case "default_window_icon().unwrap().clone()", "default_window_icon().cloned().unwrap()":
		return true
	}
	return false
}

func (t *setupTray) write(code *strings.Builder) {
	options := t.options
	if t.menuHandler != "" {
		options += "OnMenuEvent:" + t.menuHandler + ","
	}
	call := "gourirt.AddTrayIcon(app,gourirt.TrayIconOptions{" + options + "})"
	if t.discard {
		fmt.Fprintf(code, "_=%s\n", call)
	} else {
		fmt.Fprintf(code, "if err:=%s;err!=nil{return fmt.Errorf(\"create tray icon in setup: %%w\",err)}\n", call)
	}
}
