package migrate

import (
	"regexp"
	"strings"
)

// A setup argument is an App. Its handle has the same theme and device
// controls, but the macOS activation and dock setters return a Result on
// the handle only. Preserve that distinction at the call site.
var appControlCall = regexp.MustCompile(`\b([a-zA-Z_]\w*)\s*\.\s*(?:(handle)\s*\(\s*\)\s*\.\s*)?(add_capability|set_theme|set_device_event_filter|set_activation_policy|set_dock_visibility|request_restart|restart|show|hide)\s*\(`)

func (p *setupParser) appControl(stmt string) string {
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] == "_" {
		stmt = strings.TrimSpace(stmt[len(decl[0]):])
	}
	m := appControlCall.FindStringSubmatch(stmt)
	if m == nil || m[1] != p.app || !strings.HasPrefix(stmt, m[0]) {
		return ""
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return ""
	}
	args := menuArgs(stmt[open+1 : end-1])
	var call string
	mac, fallible := false, false
	switch m[3] {
	case "add_capability":
		if len(args) != 1 {
			return ""
		}
		capability := p.setupCapability(args[0])
		if capability == "" {
			return ""
		}
		call, fallible = "handle.AddCapability("+capability+")", true
	case "set_theme":
		if len(args) != 1 {
			return ""
		}
		theme := p.setupTheme(args[0])
		if theme == "" {
			return ""
		}
		if theme == "gourirt.ThemeSystem" {
			theme = "nil"
		} else {
			theme = "gourirt.Some(" + theme + ")"
		}
		call = "handle.SetTheme(" + theme + ")"
	case "set_device_event_filter":
		if len(args) != 1 {
			return ""
		}
		filter := p.deviceFilter(args[0])
		if filter == "" {
			return ""
		}
		call = "handle.SetDeviceEventFilter(" + filter + ")"
	case "set_activation_policy":
		if len(args) != 1 {
			return ""
		}
		path := strings.TrimPrefix(p.scope.pluginPath(args[0]), "::")
		switch path {
		case "tauri::ActivationPolicy::Regular", "tauri::ActivationPolicy::Accessory", "tauri::ActivationPolicy::Prohibited":
			call = "handle.SetActivationPolicy(gourirt.ActivationPolicy" + strings.TrimPrefix(path, "tauri::ActivationPolicy::") + ")"
		default:
			return ""
		}
		mac, fallible = true, p.pluginConfig != nil || m[2] != ""
	case "set_dock_visibility":
		if len(args) != 1 {
			return ""
		}
		visible := p.setupLiteral(args[0], "bool")
		if visible == "" {
			return ""
		}
		call = "handle.SetDockVisibility(" + visible + ")"
		mac, fallible = true, p.pluginConfig != nil || m[2] != ""
	case "request_restart", "restart":
		if len(args) != 0 || p.pluginConfig == nil && m[2] == "" {
			return ""
		}
		call = "if err:=handle." + rustIdentToGoPascal(m[3]) + "();err!=nil{return err}"
	case "show", "hide":
		if len(args) != 0 {
			return ""
		}
		call = "handle." + rustIdentToGoPascal(m[3]) + "()"
		mac, fallible = true, true
	default:
		return ""
	}
	if fallible {
		tail, discard, ok := setupResult(stmt, end)
		if !ok || tail != "" {
			return ""
		}
		if !discard {
			call = "if err:=" + call + ";err!=nil{return err}"
		} else {
			call = "_=" + call
		}
	} else {
		if strings.TrimSpace(stmt[end:]) != "" {
			return ""
		}
		if mac {
			call = "_=" + call
		}
	}
	guard := ""
	if mac {
		guard = `if runtime.GOOS=="darwin" `
	}
	return guard + "{\nhandle,err:=gourirt.AppHandleFor(app)\nif err!=nil{return err}\n" + call + "\n}\n"
}
