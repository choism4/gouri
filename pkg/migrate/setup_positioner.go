package migrate

import "strings"

const positionType = "tauri_plugin_positioner::Position"

// Resolve the enum through imports, including an alias of a single variant.
// A path that happens to end in Position::Center is not enough.
func (b *pluginBuilder) positionerVariant(expr string) string {
	scope := b.scope
	seen := map[*defaultItem]bool{}
	for {
		expr = strings.TrimSpace(expr)
		path := scope.pluginPath(strings.TrimPrefix(expr, "::"))
		if name, ok := strings.CutPrefix(path, positionType+"::"); ok {
			switch name {
			case "TopLeft", "TopRight", "BottomLeft", "BottomRight", "TopCenter", "BottomCenter", "LeftCenter", "RightCenter", "Center",
				"TrayLeft", "TrayBottomLeft", "TrayRight", "TrayBottomRight", "TrayCenter", "TrayBottomCenter":
				return "tauriplugin." + name
			}
			return ""
		}
		if expr == "" || rustTypePath.FindString(expr) != expr {
			return ""
		}
		item := b.symbols.lookup(scope, expr)
		if item == nil || seen[item] || !item.constant || item.scope.pluginPath(item.kind) != positionType {
			return ""
		}
		seen[item] = true
		expr, scope = item.expr, item.scope
	}
}

// Setup bindings and captured windows have numbered handles. A window
// resolved in a menu, tray or run callback is local to that invocation.
func (b *pluginBuilder) positionerCall(expr string, receiver *setupStep) (string, bool) {
	method, arg, end := setupNextMethod(expr, 0)
	if method != "move_window" && method != "move_window_constrained" {
		return "", false
	}
	tail, discard, ok := setupResult(expr, end)
	if !ok || tail != "" {
		return "", false
	}
	pos := b.positionerVariant(arg)
	if pos == "" {
		return "", false
	}
	window := "window"
	if receiver != nil {
		window = receiver.use()
	}
	return "tauriplugin." + rustIdentToGoPascal(method) + "(app," + window + ".Label()," + pos + ")", discard
}

func (b *pluginBuilder) positionerAction(expr string, receiver *setupStep) string {
	call, discard := b.positionerCall(expr, receiver)
	if call == "" {
		return ""
	}
	if discard {
		return "_ = " + call + "\n"
	}
	return "if err:=" + call + ";err!=nil{return err}\n"
}
