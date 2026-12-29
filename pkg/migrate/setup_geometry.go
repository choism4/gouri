package migrate

import (
	"strconv"
	"strings"
)

func (b *pluginBuilder) setupFloat(token string) string {
	token = b.setupLiteral(token, "f64")
	if !setupNumber.MatchString(token) {
		return ""
	}
	number := strings.ReplaceAll(strings.TrimSuffix(token, "f64"), "_", "")
	value, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(value, 'g', -1, 64)
}

func (b *pluginBuilder) setupTheme(arg string) string {
	switch b.scope.pluginPath(arg) {
	case "None", "Option::None", "std::option::Option::None":
		return "gourirt.ThemeSystem"
	}
	value, ok := b.someValue(arg)
	if !ok {
		return ""
	}
	switch b.scope.pluginPath(value) {
	case "tauri::Theme::Light", "tauri::utils::Theme::Light", "tauri_utils::Theme::Light":
		return "gourirt.ThemeLight"
	case "tauri::Theme::Dark", "tauri::utils::Theme::Dark", "tauri_utils::Theme::Dark":
		return "gourirt.ThemeDark"
	}
	return ""
}

func (b *pluginBuilder) someValue(arg string) (string, bool) {
	name, value, ok := b.call(arg)
	return value, ok && (name == "Some" || name == "Option::Some" || name == "std::option::Option::Some")
}

// set_min_size and set_max_size take Option<Size>. Keep the distinction
// between a cleared limit and a zero-sized limit.
func (b *pluginBuilder) sizeLimit(arg string) string {
	if value, ok := b.someValue(arg); ok {
		return b.setupGeometry(value, "Size")
	}
	prefix, typ, typed := strings.Cut(strings.Join(strings.Fields(arg), ""), "::<")
	if typed && strings.HasSuffix(typ, ">") {
		switch prefix {
		case "None", "Option::None", "std::option::Option::None":
			switch b.scope.pluginPath(strings.TrimSuffix(typ, ">")) {
			case "tauri::Size", "tauri_runtime::dpi::Size", "dpi::Size":
				return "nil"
			}
		}
	}
	return ""
}

// Preserve the unit of a size or position. On GTK, for example, rounding
// before setting the scale factor gives different results on a 2x display.
func (b *pluginBuilder) setupGeometry(arg, kind string) string {
	return b.geometryLiteral(arg, kind, false)
}

// A Rect keeps the explicit unit of each field. The Webview API uses
// tauricmd's tagged position and size, just like an IPC argument.
func (b *pluginBuilder) geometryLiteral(arg, kind string, tagged bool) string {
	arg = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ".into()"))
	name, pair, ok := b.call(arg)
	if !ok {
		return ""
	}
	expected := ""
	if typ, variant, ok := strings.Cut(name, "::"+kind+"::"); ok {
		if (typ != "tauri" && typ != "tauri_runtime::dpi" && typ != "dpi") || (variant != "Physical" && variant != "Logical") {
			return ""
		}
		expected = variant
		name, pair, ok = b.call(pair)
		if !ok {
			return ""
		}
	}
	typ, ok := strings.CutSuffix(name, kind+"::new")
	if !ok {
		return ""
	}
	unit := ""
	for _, ns := range []string{"tauri::", "tauri_runtime::dpi::", "dpi::"} {
		if v, found := strings.CutPrefix(typ, ns); found {
			unit = v
			break
		}
	}
	if (unit != "Logical" && unit != "Physical") || (expected != "" && expected != unit) {
		return ""
	}
	parts := splitTopLevel(pair, ',')
	if len(parts) != 2 {
		return ""
	}
	for i, v := range parts {
		if unit == "Logical" {
			parts[i] = b.setupFloat(v)
		} else {
			parts[i] = b.setupPixel(v, kind == "Position")
		}
		if parts[i] == "" {
			return ""
		}
	}
	x, y := "Width", "Height"
	if kind == "Position" {
		x, y = "X", "Y"
	}
	fields := "{" + x + ":" + parts[0] + "," + y + ":" + parts[1] + "}"
	if !tagged {
		return "gourirt." + unit + kind + fields
	}
	pixel := "float64"
	if unit == "Physical" {
		pixel = "int32"
		if kind == "Size" {
			pixel = "uint32"
		}
	}
	return "tauricmd." + kind + "{" + unit + ":&tauricmd." + unit + kind + "[" + pixel + "]" + fields + "}"
}

func (b *pluginBuilder) setupPixel(token string, signed bool) string {
	typ := "u32"
	if signed {
		typ = "i32"
	}
	token = strings.TrimSuffix(b.setupLiteral(token, typ), typ)
	token = strings.ReplaceAll(token, "_", "")
	if !decimalDefault.MatchString(token) {
		return ""
	}
	if signed {
		n, err := strconv.ParseInt(token, 10, 32)
		if err == nil {
			return strconv.FormatInt(n, 10)
		}
	} else {
		n, err := strconv.ParseUint(token, 10, 32)
		if err == nil {
			return strconv.FormatUint(n, 10)
		}
	}
	return ""
}

func (b *pluginBuilder) setupWebviewBounds(arg string) string {
	if name, params, ok := b.call(arg); ok && params == "" {
		switch name {
		case "tauri::Rect::default", "tauri_runtime::dpi::Rect::default", "Default::default", "std::default::Default::default":
			return "tauricmd.DefaultRect()"
		}
	}
	open := strings.IndexByte(arg, '{')
	if open < 1 || tauriWindowName(b.scope.pluginPath(strings.TrimSpace(arg[:open]))) != "Rect" {
		return ""
	}
	if end, _ := matchBalanced(arg, open, '{', '}'); end != len(arg) || arg[end-1] != '}' {
		return ""
	}
	fields := menuArgs(arg[open+1 : len(arg)-1])
	if len(fields) != 2 {
		return ""
	}
	var pos, size string
	for _, field := range fields {
		key, raw, ok := strings.Cut(field, ":")
		if !ok {
			return ""
		}
		switch strings.TrimSpace(key) {
		case "position":
			pos = b.geometryLiteral(raw, "Position", true)
		case "size":
			size = b.geometryLiteral(raw, "Size", true)
		default:
			return ""
		}
	}
	if pos == "" || size == "" {
		return ""
	}
	return "tauricmd.Rect{Position:" + pos + ",Size:" + size + "}"
}
