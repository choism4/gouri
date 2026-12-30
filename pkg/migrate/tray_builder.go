package migrate

import (
	"fmt"
	"strings"
)

// A tray created by setup enters the app's resources only when build
// succeeds. It must not become a configuration tray or an app menu.
type setupTray struct {
	options      string
	menuHandler  string
	eventHandler string
	discard      bool
}

// A single tray glob can supply the builder and its event enums. Avoid
// guessing when another glob or an explicit import can supply the name.
func (m *rustModule) trayPath(name string) string {
	path := m.pluginPath(name)
	if len(m.globs) == 1 && m.globs[0] == m.path+"::tauri::tray" {
		root, _, _ := strings.Cut(path, "::")
		switch root {
		case "TrayIconBuilder", "TrayIconEvent", "MouseButton", "MouseButtonState":
			return "tauri::tray::" + path
		}
	}
	return path
}

func mentionsSetupTray(m *rustModule, masked string) bool {
	if strings.Contains(masked, "TrayIconBuilder") {
		return true
	}
	for _, call := range rustPluginCall.FindAllStringSubmatch(masked, -1) {
		switch m.trayPath(call[1]) {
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
	if p.scope.trayPath(m[1]) != "tauri::tray::TrayIconBuilder" {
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
	var nativeIcon string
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
		if key == "on_tray_icon_event" {
			t.eventHandler = p.trayHandler(raw, true)
			if t.eventHandler == "" {
				return nil
			}
			continue
		}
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
			if nativeIcon != "" {
				fmt.Fprintf(&opts, "NativeIcon:trayString(%q),", nativeIcon)
			}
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
		case "native_icon":
			// Dropping an earlier default_window_icon().unwrap() would
			// also drop the failure when there is no default icon.
			if seen["icon"] || seen["icon_templated"] {
				return nil
			}
			nativeIcon = p.nativeIconName(arg)
			if nativeIcon == "" {
				return nil
			}
		case "tooltip", "title", "autosave_name", "temp_dir_path":
			v := p.label(arg)
			if v == "" {
				return nil
			}
			field := map[string]string{"tooltip": "Tooltip", "title": "Title", "autosave_name": "AutosaveName", "temp_dir_path": "TempDirPath"}[key]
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
			if seen["icon_templated"] && (seen["icon_as_template"] || seen["icon"]) || !defaultWindowIcon(arg, p.app) {
				return nil
			}
			nativeIcon = ""
			opts.WriteString("DefaultWindowIcon:true,")
			if key == "icon_templated" {
				opts.WriteString("IconAsTemplate:true,")
			}
		default:
			return nil
		}
	}
}

func defaultWindowIcon(expr, app string) bool {
	s := strings.Join(strings.Fields(expr), "")
	s, ok := strings.CutPrefix(s, app+".")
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
	if t.eventHandler != "" {
		options += "OnTrayIconEvent:" + t.eventHandler + ","
	}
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
