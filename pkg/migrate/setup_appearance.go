package migrate

import (
	"fmt"
	"strings"
)

// Match a borrowed byte slice or an owned vector. Do not move file I/O,
// image decoding or dynamic dimensions from the app into migration.
func (b *pluginBuilder) setupIcon(expr, app string) string {
	if app != "" && defaultWindowIcon(expr, app) {
		return "gourirt.DefaultWindowIcon(app)"
	}
	name, args, ok := b.call(expr)
	if !ok {
		return ""
	}
	parts := menuArgs(args)
	if len(parts) != 3 {
		return ""
	}
	var prefix string
	switch name {
	case "tauri::image::Image::new_owned":
		prefix = "vec!"
	case "tauri::image::Image::new":
		prefix = "&"
	default:
		return ""
	}
	bytes, ok := strings.CutPrefix(parts[0], prefix)
	bytes = strings.TrimSpace(bytes)
	if !ok || !matchesOuterDelim(bytes, '[', ']') {
		return ""
	}
	data := menuArgs(strings.TrimSuffix(strings.TrimSpace(bytes[1:len(bytes)-1]), ","))
	for i, v := range data {
		byteValue, ok := setupByte(v)
		if !ok {
			return ""
		}
		data[i] = byteValue
	}
	width, height := b.setupPixel(parts[1], false), b.setupPixel(parts[2], false)
	if width == "" || height == "" {
		return ""
	}
	return fmt.Sprintf("gourirt.NewImage([]byte{%s},%s,%s)", strings.Join(data, ","), width, height)
}

func (b *pluginBuilder) effectVariant(expr string, state bool) string {
	path := b.scope.pluginPath(strings.TrimSpace(expr))
	pos := strings.LastIndex(path, "::")
	if pos < 1 {
		return ""
	}
	kind, value := path[:pos], path[pos+2:]
	if state {
		switch kind {
		case "tauri::window::EffectState", "tauri::utils::WindowEffectState", "tauri_utils::WindowEffectState":
			switch value {
			case "FollowsWindowActiveState", "Active", "Inactive":
				return "gourirt.WindowEffectState" + value
			}
		}
		return ""
	}
	switch kind {
	case "tauri::window::Effect", "tauri::utils::WindowEffect", "tauri_utils::WindowEffect":
		switch value {
		case "AppearanceBased", "Light", "Dark", "MediumLight", "UltraDark", "Titlebar", "Selection", "Menu", "Popover", "Sidebar",
			"HeaderView", "Sheet", "WindowBackground", "HudWindow", "FullScreenUI", "Tooltip", "ContentBackground", "UnderWindowBackground",
			"UnderPageBackground", "LiquidGlassRegular", "LiquidGlassClear", "Mica", "MicaDark", "MicaLight", "Tabbed", "TabbedDark", "TabbedLight", "Blur", "Acrylic":
			return "gourirt.WindowEffect" + value
		}
	}
	return ""
}

// Preserve the order of fallback effects. A second state, color or
// radius replaces the first. clear_effects leaves those fields intact.
func (b *pluginBuilder) setupEffects(expr string) string {
	call := setupConstructor.FindStringSubmatch(expr)
	if call == nil || call[2] != "new" || b.scope.pluginPath(call[1]) != "tauri::window::EffectsBuilder" {
		return ""
	}
	args, pos := setupArguments(expr, len(call[0])-1)
	if pos == 0 || args != "" {
		return ""
	}
	var effects []string
	var state, radius, color, interactive string
	for {
		method, arg, next := setupNextMethod(expr, pos)
		pos = next
		switch method {
		case "build":
			if arg != "" || strings.TrimSpace(expr[pos:]) != "" {
				return ""
			}
			return fmt.Sprintf("gourirt.WindowEffectsConfig{Effects:[]gourirt.WindowEffect{%s},%s%s%s%s}", strings.Join(effects, ","), state, radius, color, interactive)
		case "effect", "effects":
			values := []string{arg}
			if method == "effects" {
				list := strings.TrimSpace(strings.TrimPrefix(arg, "vec!"))
				if !matchesOuterDelim(list, '[', ']') {
					return ""
				}
				values = menuArgs(strings.TrimSuffix(strings.TrimSpace(list[1:len(list)-1]), ","))
			}
			for _, v := range values {
				name := b.effectVariant(v, false)
				if name == "" {
					return ""
				}
				effects = append(effects, name)
			}
		case "clear_effects":
			if arg != "" {
				return ""
			}
			effects = nil
		case "state":
			value := b.effectVariant(arg, true)
			if value == "" {
				return ""
			}
			state = "State:gourirt.Some(" + value + "),"
		case "radius":
			value := b.setupFloat(arg)
			if value == "" {
				return ""
			}
			radius = "Radius:gourirt.Some(float64(" + value + ")),"
		case "color":
			rgba := b.setupColor(arg)
			if rgba == nil {
				return ""
			}
			color = fmt.Sprintf("Color:&gourirt.WindowColor{R:%s,G:%s,B:%s,A:%s},", rgba[0], rgba[1], rgba[2], rgba[3])
		case "interactive":
			if arg != "true" && arg != "false" {
				return ""
			}
			interactive = "Interactive:" + arg + ","
		default:
			return ""
		}
	}
}
