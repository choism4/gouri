package migrate

import (
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// Resolve only paths owned by Tauri and dpi. A local Size or Position
// should continue to use the application's own struct.
func tauriWindowName(path string) string {
	path = strings.TrimPrefix(path, "::")
	switch path {
	case "tauri::utils::config::WindowConfig", "tauri_utils::config::WindowConfig":
		return "WindowConfig"
	case "tauri::utils::config::WindowEffectsConfig", "tauri_utils::config::WindowEffectsConfig":
		return "WindowEffectsConfig"
	case "tauri::image::JsImage":
		return "JSImage"
	case "tauri::window::ProgressBarStatus", "tauri_runtime::ProgressBarStatus":
		return "ProgressBarStatus"
	case "tauri::window::ProgressBarState":
		return "ProgressBarState"
	case "tauri::WebviewUrl", "tauri::utils::config::WebviewUrl", "tauri_utils::config::WebviewUrl":
		return "WebviewUrl"
	case "tauri::path::SafePathBuf":
		return "SafePathBuf"
	case "tauri::path::BaseDirectory":
		return "BaseDirectory"
	case "tauri::CursorIcon", "tauri_runtime::window::CursorIcon":
		return "CursorIcon"
	case "tauri::UserAttentionType", "tauri_runtime::UserAttentionType":
		return "UserAttentionType"
	case "tauri::window::Effect", "tauri::utils::WindowEffect", "tauri_utils::WindowEffect":
		return "WindowEffect"
	case "tauri::window::EffectState", "tauri::utils::WindowEffectState", "tauri_utils::WindowEffectState":
		return "WindowEffectState"
	case "tauri::ResourceId", "tauri::EventId", "tauri::ipc::CallbackFn":
		return "u32"
	case "tauri::Theme", "tauri::utils::Theme", "tauri_utils::Theme":
		return "Theme"
	case "tauri::TitleBarStyle", "tauri::utils::TitleBarStyle", "tauri_utils::TitleBarStyle":
		return "TitleBarStyle"
	case "tauri::EventTarget", "tauri::event::EventTarget":
		return "EventTarget"
	case "tauri::window::Color", "tauri::utils::config::Color", "tauri_utils::config::Color":
		return "Color"
	case "tauri::WindowSizeConstraints", "tauri_runtime::window::WindowSizeConstraints":
		return "WindowSizeConstraints"
	}
	for _, prefix := range []string{"tauri::", "tauri_runtime::dpi::", "dpi::"} {
		name, ok := strings.CutPrefix(path, prefix)
		if !ok {
			continue
		}
		switch name {
		case "Size", "Position", "PixelUnit", "LogicalPosition", "PhysicalPosition", "LogicalSize", "PhysicalSize", "LogicalUnit", "PhysicalUnit":
			return name
		}
	}
	return ""
}

func windowBinding(rust string, resolve func(string) string) string {
	base, arg, generic := strings.Cut(rust, "<")
	name := tauriWindowName(strings.TrimSpace(base))
	if name == "" {
		return ""
	}
	switch name {
	case "u32":
		return "uint"
	case "ProgressBarStatus", "WebviewUrl", "WindowEffect", "WindowEffectState", "SafePathBuf", "CursorIcon", "UserAttentionType", "Theme", "TitleBarStyle":
		return "string"
	case "WindowConfig", "WindowEffectsConfig", "JSImage", "ProgressBarState", "BaseDirectory", "Size", "Position", "PixelUnit", "WindowSizeConstraints", "EventTarget", "Color":
		return "tauricmd." + name
	}
	if !generic || !strings.HasSuffix(arg, ">") {
		return ""
	}
	pixel := strings.TrimSpace(strings.TrimSuffix(arg, ">"))
	if resolve != nil {
		pixel = resolve(pixel)
	}
	pixel = strings.TrimPrefix(strings.TrimPrefix(pixel, "std::primitive::"), "core::primitive::")
	var goType string
	switch pixel {
	case "u8", "u16", "u32":
		goType = "uint" + pixel[1:]
	case "i8", "i16", "i32":
		goType = "int" + pixel[1:]
	case "f32", "f64":
		goType = "float" + pixel[1:]
	default:
		return "any"
	}
	if name == "PhysicalUnit" || name == "LogicalUnit" {
		return goType
	}
	return "tauricmd." + name + "[" + goType + "]"
}

func windowVisitors(version string) (string, bool) {
	schema, ok := tauriutils.WindowSchemaForVersion(version)
	if ok {
		switch schema.Color {
		case tauriutils.TupleColor:
			return "ColorTuple", true
		case tauriutils.RadixColor:
			return "ColorRadix", schema.Minor < 10
		}
	}
	return "", false
}

func windowVisitorVersion(utils, core string) string {
	if _, ok := tauriutils.WindowSchemaForVersion(utils); ok {
		return utils
	}
	if v, err := semver.ParseVersion(core); err == nil && v.Major == 2 && v.Minor >= 13 {
		return "2.11.0"
	}
	return ""
}
