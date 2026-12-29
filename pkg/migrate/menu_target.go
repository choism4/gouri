package migrate

import "strings"

// eventTarget preserves the distinction between a label and a typed
// destination. In particular "*" is a label, and only Any broadcasts.
func (b *pluginBuilder) eventTarget(expr string) string {
	if label := b.label(expr); label != "" {
		return label
	}
	path, arg, call := b.call(expr)
	if !call {
		name, fields, hasFields := strings.Cut(expr, "{")
		path = b.scope.pluginPath(strings.TrimSpace(name))
		if hasFields {
			raw, tail, ok := eventBlock("{" + fields)
			if !ok || tail != "" {
				return ""
			}
			key, value, ok := strings.Cut(strings.TrimSuffix(raw, ","), ":")
			if !ok || strings.TrimSpace(key) != "label" {
				return ""
			}
			arg = strings.TrimSpace(value)
			if arg == "" {
				return ""
			}
		}
	}
	name, ok := strings.CutPrefix(path, "tauri::EventTarget::")
	if !ok {
		return ""
	}
	if call {
		name = map[string]string{"any": "Any", "app": "App", "labeled": "AnyLabel", "window": "Window", "webview": "Webview", "webview_window": "WebviewWindow"}[name]
	}
	switch name {
	case "App", "Any":
		if arg == "" {
			return "gourirt.EventTarget{Kind:gourirt.Target" + name + "}"
		}
	case "AnyLabel":
		return b.label(arg)
	case "Window", "Webview", "WebviewWindow":
		if label := b.label(arg); label != "" {
			return "gourirt.EventTarget{Kind:gourirt.Target" + name + ",Label:" + label + "}"
		}
	}
	return ""
}
