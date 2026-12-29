package migrate

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/choism4/gouri/internal/port/url"
)

// Match the source type as well as the variant. A foreign CursorIcon or a
// computed option must leave this setup for the backend author to port.
func (b *pluginBuilder) controlVariant(raw, kind string) string {
	path := b.scope.pluginPath(strings.TrimSpace(raw))
	i := strings.LastIndex(path, "::")
	if i < 0 || tauriWindowName(path[:i]) != kind {
		return ""
	}
	variant := path[i+2:]
	switch kind {
	case "CursorIcon":
		switch variant {
		case "Default", "Crosshair", "Hand", "Arrow", "Move", "Text", "Wait", "Help", "Progress", "NotAllowed", "ContextMenu",
			"Cell", "VerticalText", "Alias", "Copy", "NoDrop", "Grab", "Grabbing", "AllScroll", "ZoomIn", "ZoomOut", "EResize",
			"NResize", "NeResize", "NwResize", "SResize", "SeResize", "SwResize", "WResize", "EwResize", "NsResize", "NeswResize",
			"NwseResize", "ColResize", "RowResize":
			return "gourirt.CursorIcon" + variant
		}
	case "UserAttentionType":
		if variant == "Critical" || variant == "Informational" {
			return "gourirt.UserAttentionType" + variant
		}
	case "ProgressBarStatus":
		switch variant {
		case "None", "Normal", "Indeterminate", "Paused", "Error":
			return "gourirt.ProgressBarStatus" + variant
		}
	}
	return ""
}

func (b *pluginBuilder) controlOption(raw, kind string) string {
	switch b.scope.pluginPath(raw) {
	case "None", "Option::None", "std::option::Option::None":
		return "nil"
	}
	expr, ok := b.someValue(raw)
	if !ok {
		return ""
	}
	var value string
	switch kind {
	case "i64", "u64":
		_, value = b.stateField(b.scope, kind, expr)
	case "String":
		value = b.label(expr)
	case "PixelUnit":
		return b.constraintUnit(expr)
	default:
		value = b.controlVariant(expr, kind)
	}
	if value == "" {
		return ""
	}
	return "gourirt.Some(" + value + ")"
}

// A PhysicalUnit is signed. LogicalUnit retains fractions until it
// reaches the native window. Never convert between them at migration time.
func (b *pluginBuilder) constraintUnit(expr string) string {
	value, into := strings.CutSuffix(strings.TrimSpace(expr), ".into()")
	name, arg, ok := b.call(strings.TrimSpace(value))
	if !ok {
		return ""
	}
	unit := ""
	if !into {
		prefix, variant, found := strings.Cut(name, "::PixelUnit::")
		if !found || (prefix != "tauri" && prefix != "tauri_runtime::dpi" && prefix != "dpi") {
			return ""
		}
		unit = variant
		name, arg, ok = b.call(arg)
		if !ok {
			return ""
		}
	}
	switch name {
	case "tauri::LogicalUnit::new", "tauri_runtime::dpi::LogicalUnit::new", "dpi::LogicalUnit::new":
		if v := b.setupFloat(arg); v != "" && (into || unit == "Logical") {
			return "gourirt.LogicalUnit(" + v + ")"
		}
	case "tauri::PhysicalUnit::new", "tauri_runtime::dpi::PhysicalUnit::new", "dpi::PhysicalUnit::new":
		if v := b.setupPixel(arg, true); v != "" && (into || unit == "Physical") {
			return "gourirt.PhysicalUnit(" + v + ")"
		}
	}
	return ""
}

func (b *pluginBuilder) defaultConstraints(expr string) bool {
	name, arg, ok := b.call(expr)
	if !ok || arg != "" {
		return false
	}
	if name == "Default::default" || name == "std::default::Default::default" {
		return true
	}
	typ, ok := strings.CutSuffix(name, "::default")
	return ok && tauriWindowName(typ) == "WindowSizeConstraints"
}

// Omitted fields require an explicit default update. Never substitute
// default limits when the original statement reads another record.
func (b *pluginBuilder) controlRecord(expr, kind string) string {
	limits := kind == "WindowSizeConstraints"
	if limits && b.defaultConstraints(expr) {
		return "gourirt.WindowSizeConstraints{}"
	}
	i := strings.IndexByte(expr, '{')
	if i < 1 || tauriWindowName(b.scope.pluginPath(strings.TrimSpace(expr[:i]))) != kind {
		return ""
	}
	if end, _ := matchBalanced(expr, i, '{', '}'); end != len(expr) || expr[end-1] != '}' {
		return ""
	}
	parts := splitTopLevel(strings.TrimSuffix(strings.TrimSpace(expr[i+1:len(expr)-1]), ","), ',')
	required := map[string]string{"status": "ProgressBarStatus", "progress": "u64"}
	if limits {
		required = map[string]string{"min_width": "PixelUnit", "min_height": "PixelUnit", "max_width": "PixelUnit", "max_height": "PixelUnit"}
	}
	fields := make([]string, 0, len(parts))
	for j, part := range parts {
		part = strings.TrimSpace(part)
		if rest, ok := strings.CutPrefix(part, ".."); ok && limits && j == len(parts)-1 && b.defaultConstraints(strings.TrimSpace(rest)) {
			clear(required)
			break
		}
		name, raw, ok := strings.Cut(part, ":")
		name = strings.TrimSpace(name)
		if !ok || required[name] == "" {
			return ""
		}
		value := b.controlOption(strings.TrimSpace(raw), required[name])
		if value == "" {
			return ""
		}
		fields = append(fields, rustIdentToGoPascal(name)+":"+value)
		delete(required, name)
	}
	if len(required) != 0 {
		return ""
	}
	return "gourirt." + kind + "{" + strings.Join(fields, ",") + "}"
}

// set_fullscreen_on_monitor takes PhysicalPosition<f64>, unlike
// set_position where physical coordinates are i32.
func (b *pluginBuilder) fullscreenPoint(expr string) string {
	name, args, ok := b.call(expr)
	if !ok {
		return ""
	}
	switch name {
	case "tauri::PhysicalPosition::new", "tauri_runtime::dpi::PhysicalPosition::new", "dpi::PhysicalPosition::new":
		parts := splitTopLevel(args, ',')
		if len(parts) == 2 {
			x, y := b.setupFloat(parts[0]), b.setupFloat(parts[1])
			if x != "" && y != "" {
				return "gourirt.PhysicalPositionF64{X:" + x + ",Y:" + y + "}"
			}
		}
	}
	return ""
}

var parseURLMethod = regexp.MustCompile(`\.\s*parse\s*(?:::\s*<\s*([a-zA-Z_]\w*(?:\s*::\s*\w+)*)\s*>)?\s*\(\s*\)`)

// Navigating to an invalid literal may panic or propagate an error before
// the navigation call. Only translate a successful parse of a known URL.
func (b *pluginBuilder) navigationLiteral(expr string) string {
	expr = strings.TrimSpace(expr)
	var arg string
	var end int
	if m := parseURLMethod.FindStringSubmatchIndex(maskRustLiterals(expr)); m != nil {
		if m[2] >= 0 {
			path := b.scope.pluginPath(expr[m[2]:m[3]])
			if path != "tauri::Url" && path != "url::Url" {
				return ""
			}
		}
		arg, end = expr[:m[0]], m[1]
	} else {
		open := strings.IndexByte(expr, '(')
		if open < 1 {
			return ""
		}
		end, _ = matchBalanced(expr, open, '(', ')')
		if end <= open+1 || expr[end-1] != ')' {
			return ""
		}
		name, value, ok := b.call(expr[:end])
		if !ok || (name != "tauri::Url::parse" && name != "url::Url::parse") {
			return ""
		}
		arg = value
	}
	if stop, ok := consumeBuilderResult(expr, end); !ok || stop != len(expr) {
		return ""
	}
	literal := b.label(arg)
	raw, err := strconv.Unquote(literal)
	if err != nil {
		return ""
	}
	if _, err := url.Parse(raw); err != nil {
		return ""
	}
	return literal
}
