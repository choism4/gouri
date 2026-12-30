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

func (b *pluginBuilder) positionerAction(expr string, receiver *setupStep) string {
	method, arg, end := setupNextMethod(expr, 0)
	if method != "move_window" && method != "move_window_constrained" {
		return ""
	}
	pos := b.positionerVariant(arg)
	if pos == "" {
		return ""
	}
	call := "tauriplugin." + rustIdentToGoPascal(method) + "(app," + receiver.use() + ".Label()," + pos + ")"
	return stateSetupResult(expr, end, call)
}
