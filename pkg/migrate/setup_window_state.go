package migrate

import "strings"

// A generated action needs the window-state plugin on every desktop target.
// Match the app explicitly so a similarly named method on another object
// cannot trigger a write to the user's layout.
func (p *setupParser) stateAppMethod(expr string) (string, string, int) {
	root := setupPluginReceiver.FindStringSubmatch(expr)
	if root == nil || root[1] != p.app || root[2] == "" {
		return "", "", 0
	}
	return setupNextMethod(expr, len(root[0]))
}

func stateSetupResult(stmt string, end int, call string) string {
	rest, discard, ok := setupResult(stmt, end)
	if !ok || rest != "" {
		return ""
	}
	if discard {
		return "_ = " + call + "\n"
	}
	return "if err:=" + call + ";err!=nil{return err}\n"
}

func (p *setupParser) saveStateStatement(stmt string) string {
	method, arg, end := p.stateAppMethod(stmt)
	if method != "save_window_state" {
		return ""
	}
	flags := p.nativeStateFlags(arg)
	if flags == "" {
		return ""
	}
	return stateSetupResult(stmt, end, "tauriplugin.SaveWindowState(app,"+flags+")")
}

// Restore by the original window label. The plugin maps it to a profile
// internally, including when a window was just created during setup.
func (p *setupParser) windowStateAction(expr string, receiver *setupStep) string {
	method, arg, end := setupNextMethod(expr, 0)
	switch method {
	case "restore_state":
		flags := p.nativeStateFlags(arg)
		if flags != "" {
			return stateSetupResult(expr, end, "tauriplugin.RestoreWindowState(app,"+receiver.use()+".Label(),"+flags+")")
		}
	case "set_title":
		value := strings.TrimSpace(strings.TrimPrefix(arg, "&"))
		name, params, stop := p.stateAppMethod(value)
		if name == "filename" && params == "" && stop == len(value) {
			change := stateSetupResult(expr, end, receiver.use()+".SetTitle(filename)")
			if change != "" {
				return "{filename,err:=tauriplugin.WindowStateFilename(app);if err!=nil{return err}\n" + change + "}\n"
			}
		}
	}
	return ""
}

// Native calls use bitflags values and only observe known bits. The public
// Go functions validate their numeric argument just like the JS commands.
func (p *setupParser) nativeStateFlags(arg string) string {
	value := p.flags(arg)
	if strings.Contains(value, "tauriplugin.StateFlags(") {
		return "(" + value + " & tauriplugin.StateAll)"
	}
	return value
}
