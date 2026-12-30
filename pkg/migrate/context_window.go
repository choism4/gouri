package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	contextAlias  = regexp.MustCompile(`^let\s+(?:mut\s+)?([a-zA-Z_]\w*)\s*=\s*(?:&\s*mut\s+)?(.+)$`)
	contextWindow = regexp.MustCompile(`^\.config_mut\(\)\.app\.windows\[([0-9][0-9_]*(?:usize)?)\](?:\.([a-z_]+))?$`)
)

// Only consume a contiguous sequence of assignments and simple borrows.
// Later use of the context or a borrowed variable can change the result.
// Return the original source untouched unless we can port the whole block.
func (b *pluginBuilder) contextChanges(name, body, masked string) (contextEdits, int, bool) {
	paths := map[string]string{name: ""}
	var code, metadata strings.Builder
	var icon, tray string
	icons := map[string]string{}
	pos := 0
	for pos < len(masked) {
		start := skipSpacesAndNewlines(masked, pos)
		if strings.HasPrefix(masked[start:], "if") {
			if edit, n := b.contextSelectedWindow(body[start:], paths); n != 0 {
				code.WriteString(edit)
				pos = start + n
				continue
			}
			if edit, n := b.contextEnvRoot(body[start:], paths); n != 0 {
				code.WriteString(edit)
				pos = start + n
				continue
			}
		}
		end := setupTerminator(masked[pos:])
		if end < 0 {
			break
		}
		end += pos
		stmt := strings.TrimSpace(body[pos:end])
		if setter := contextIconSetter.FindStringSubmatch(stmt); setter != nil && setter[1] == name {
			v := b.contextIcon(stmt, len(setter[0])-1, icons)
			if setter[2] == "set_tray_icon" {
				tray = v
			} else {
				icon = v
			}
			if v == "" {
				return contextEdits{}, 0, false
			}
			pos = end + 1
			continue
		}
		left, right, assign := strings.Cut(body[pos:end], "=")
		if !assign {
			break
		}
		var alias string
		if m := contextAlias.FindStringSubmatch(strings.Join(strings.Fields(body[pos:end]), " ")); m != nil {
			alias, left = m[1], m[2]
		}
		left = strings.Join(strings.Fields(left), "")
		id, off := readIdent(left, 0)
		base, ok := paths[id]
		if !ok {
			if alias != "" && alias != "_" && icons[alias] == "" && (strings.Contains(masked[end:], "set_default_window_icon") || strings.Contains(masked[end:], "set_tray_icon")) {
				if value := b.contextImage(strings.TrimSpace(right)); value != "" {
					if _, defined := paths[alias]; defined {
						return contextEdits{}, 0, false
					}
					icons[alias] = value
					pos = end + 1
					continue
				}
			}
			break
		}
		path := base + left[off:]
		field := contextWindow.FindStringSubmatch(path)
		if alias != "" {
			if _, exists := paths[alias]; exists || alias == "_" ||
				path != ".package_info_mut()" && path != ".config_mut()" && path != ".config_mut().app" && path != contextWindowsPath && (field == nil || field[2] != "") {
				return contextEdits{}, 0, false
			}
			paths[alias] = path
		} else if path == contextDirectoriesPath {
			edit := b.contextDirectories(strings.TrimSpace(right))
			if edit == "" {
				return contextEdits{}, 0, false
			}
			code.WriteString(edit)
		} else if field == nil {
			change := b.contextMetadataField(path, strings.TrimSpace(right))
			if change == "" {
				return contextEdits{}, 0, false
			}
			fmt.Fprintf(&metadata, "{%s}\n", change)
		} else {
			if field[2] == "" {
				return contextEdits{}, 0, false
			}
			index, ok := contextWindowIndex(field[1])
			if !ok {
				return contextEdits{}, 0, false
			}
			change := b.contextWindowField(field[2], strings.TrimSpace(right))
			if change == "" {
				return contextEdits{}, 0, false
			}
			fmt.Fprintf(&code, "{\nif len(cfg.App.Windows)<=%d{logger.Error(\"missing_context_window\",\"index\",%d);os.Exit(1)}\nwindow:=&cfg.App.Windows[%d]\n%s\n}\n", index, index, index, change)
		}
		pos = end + 1
	}
	if len(icons) != 0 {
		return contextEdits{}, 0, false
	}
	for key := range paths {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(key) + `\b`).MatchString(masked[pos:]) {
			return contextEdits{}, 0, false
		}
	}
	return contextEdits{config: code.String(), metadata: metadata.String(), icon: icon, tray: tray}, pos, true
}

func (b *pluginBuilder) contextWindowField(field, expr string) string {
	target := "window." + rustIdentToGoPascal(field)
	switch field {
	case "title", "label":
		if value := b.label(expr); value != "" {
			return target + "=" + value
		}
	case "width", "height", "min_width", "min_height", "max_width", "max_height", "x", "y":
		optional := field != "width" && field != "height"
		size := field == "width" || field == "height" || field == "min_width" || field == "min_height"
		if size {
			target = "dimensions." + rustIdentToGoPascal(field)
		}
		assign := target + "=nil"
		if !optional || expr != "None" {
			if optional {
				value, ok := b.someValue(expr)
				if !ok {
					return ""
				}
				expr = value
			}
			number := b.setupFloat(expr)
			if number == "" {
				return ""
			}
			assign = "v:=float64(" + number + ");" + target + "=&v"
		}
		if size {
			return "dimensions:=window.LogicalSize();" + assign + ";window.SetLogicalSize(dimensions)"
		}
		return assign
	case "center", "resizable", "fullscreen", "transparent", "maximized", "always_on_top", "always_on_bottom",
		"skip_taskbar", "hidden_title", "accept_first_mouse", "visible_on_all_workspaces", "content_protected",
		"incognito", "no_redirection_bitmap", "zoom_hotkeys_enabled", "browser_extensions_enabled",
		"disable_input_accessory_view", "limit_navigations_to_app_bound_domains", "javascript_disabled", "use_https_scheme":
		if field == "javascript_disabled" {
			target = "window.JavaScriptDisabled"
		}
		if field == "use_https_scheme" {
			target = "window.UseHTTPSScheme"
		}
		if value := b.setupLiteral(expr, "bool"); value != "" {
			return target + "=" + value
		}
	case "visible", "create", "decorations", "shadow", "maximizable", "minimizable", "closable", "focus", "focusable",
		"drag_drop_enabled", "allow_link_preview", "browser_accelerator_keys", "general_autofill_enabled":
		if value := b.setupLiteral(expr, "bool"); value != "" {
			return "v:=" + value + ";" + target + "=&v"
		}
	default:
		return b.contextWebviewField(field, expr)
	}
	return ""
}
