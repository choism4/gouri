package migrate

import (
	"strings"

	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func configRecordType(name string) bool {
	switch name {
	case "Config", "AppConfig", "BuildConfig", "BundleConfig", "SecurityConfig", "PluginConfig", "WindowConfig":
		return true
	}
	return false
}

// Resolve only paths owned by Tauri and dpi. A local Size or Position
// should continue to use the application's own struct.
func tauriWindowName(path string) string {
	path = strings.TrimPrefix(path, "::")
	for _, prefix := range []string{"tauri::utils::config::", "tauri_utils::config::"} {
		if name, ok := strings.CutPrefix(path, prefix); ok && configRecordType(name) {
			return name
		}
	}
	switch path {
	case "tauri::Config":
		return "Config"
	case "tauri::Monitor", "tauri::window::Monitor":
		return "Monitor"
	case "tauri::Rect", "tauri_runtime::dpi::Rect":
		return "Rect"
	case "tauri::PhysicalRect", "tauri_runtime::dpi::PhysicalRect":
		return "PhysicalRect"
	case "tauri::LogicalRect", "tauri_runtime::dpi::LogicalRect":
		return "LogicalRect"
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
	case "tauri_plugin_biometric::BiometryType":
		return "BiometryType"
	case "tauri_plugin_biometric::Status":
		return "BiometricStatus"
	case "tauri_plugin_biometric::CipherResult":
		return "BiometricCipherResult"
	case "tauri_plugin_biometric::AuthOptions":
		return "BiometricAuthOptions"
	case "tauri_plugin_haptics::ImpactFeedbackStyle", "tauri_plugin_haptics::NotificationFeedbackType":
		return strings.TrimPrefix(path, "tauri_plugin_haptics::")
	case "tauri_plugin_geolocation::PositionOptions", "tauri_plugin_geolocation::WatchEvent", "tauri_plugin_geolocation::Coordinates":
		return strings.TrimPrefix(path, "tauri_plugin_geolocation::")
	case "tauri_plugin_geolocation::Position":
		return "LocationPosition"
	case "tauri_plugin_geolocation::PermissionType":
		return "LocationPermission"
	case "tauri_plugin_geolocation::PermissionStatus":
		return "LocationPermissionStatus"
	case "tauri::plugin::PermissionState":
		return "PermissionState"
	case "tauri_plugin_dialog::MessageDialogKind", "tauri_plugin_dialog::MessageDialogButtons", "tauri_plugin_dialog::MessageDialogResult", "tauri_plugin_dialog::PickerMode", "tauri_plugin_dialog::FileAccessMode":
		return strings.TrimPrefix(path, "tauri_plugin_dialog::")
	case "tauri_plugin_fs::FilePath", "tauri_plugin_dialog::FilePath":
		return "FilePath"
	case "tauri_plugin_fs::SafeFilePath":
		return "SafeFilePath"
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
	if configRecordType(name) {
		return "tauricmd." + name
	}
	switch name {
	case "u32":
		return "uint"
	case "ProgressBarStatus", "WebviewUrl", "WindowEffect", "WindowEffectState", "SafePathBuf", "CursorIcon", "UserAttentionType", "Theme", "TitleBarStyle":
		return "string"
	case "BiometryType", "BiometricStatus", "BiometricCipherResult", "BiometricAuthOptions",
		"ImpactFeedbackStyle", "NotificationFeedbackType",
		"LocationPosition", "Coordinates", "PositionOptions", "WatchEvent", "LocationPermission", "LocationPermissionStatus", "PermissionState",
		"MessageDialogKind", "MessageDialogButtons", "MessageDialogResult", "PickerMode", "FileAccessMode":
		return "tauriplugin." + name
	case "FilePath", "SafeFilePath", "Monitor", "Rect", "WindowEffectsConfig", "JSImage", "ProgressBarState", "BaseDirectory", "Size", "Position", "PixelUnit", "WindowSizeConstraints", "EventTarget", "Color":
		return "tauricmd." + name
	}
	if !generic || !strings.HasSuffix(arg, ">") {
		return ""
	}
	args := splitTopLevel(strings.TrimSuffix(arg, ">"), ',')
	count := 1
	if name == "PhysicalRect" || name == "LogicalRect" {
		count = 2
	}
	if len(args) != count {
		return "any"
	}
	for i, pixel := range args {
		pixel = strings.TrimSpace(pixel)
		if resolve != nil {
			pixel = resolve(pixel)
		}
		pixel = strings.TrimPrefix(strings.TrimPrefix(pixel, "std::primitive::"), "core::primitive::")
		switch pixel {
		case "u8", "u16", "u32":
			args[i] = "uint" + pixel[1:]
		case "i8", "i16", "i32":
			args[i] = "int" + pixel[1:]
		case "f32", "f64":
			args[i] = "float" + pixel[1:]
		default:
			return "any"
		}
	}
	if name == "PhysicalUnit" || name == "LogicalUnit" {
		return args[0]
	}
	return "tauricmd." + name + "[" + strings.Join(args, ", ") + "]"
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
