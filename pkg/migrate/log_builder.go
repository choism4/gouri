package migrate

import (
	"math/big"
	"strings"
)

const logCrate = "tauri_plugin_log::"

func (b *pluginBuilder) logOption(method, arg string) (string, bool) {
	var option string
	switch method {
	case "clear_format":
		if arg == "" {
			option = "LogClearFormat()"
		}
	case "clear_targets", "skip_logger":
		if arg == "" {
			option = "LogTargets()"
			if method == "skip_logger" {
				option = "KeepDefaultLogger()"
			}
		}
	case "target":
		if target := b.logTarget(arg); target != "" {
			option = "AddLogTarget(" + target + ")"
		}
	case "targets":
		list := strings.TrimSpace(strings.TrimPrefix(arg, "vec!"))
		if !strings.HasPrefix(list, "[") || !strings.HasSuffix(list, "]") {
			return "", false
		}
		var targets []string
		for _, entry := range splitTopLevel(list[1:len(list)-1], ',') {
			if entry = strings.TrimSpace(entry); entry == "" {
				continue
			}
			target := b.logTarget(entry)
			if target == "" {
				return "", false
			}
			targets = append(targets, target)
		}
		option = "LogTargets(" + strings.Join(targets, ", ") + ")"
	case "level":
		if level := b.logLevel(arg); level != "" {
			option = "LogLevel(" + level + ")"
		}
	case "level_for":
		parts := splitTopLevel(arg, ',')
		if len(parts) == 2 {
			name, level := b.label(parts[0]), b.logLevel(parts[1])
			if name != "" && level != "" {
				option = "LogLevelFor(" + name + ", " + level + ")"
			}
		}
	case "timezone_strategy":
		switch b.scope.pluginPath(arg) {
		case logCrate + "TimezoneStrategy::UseLocal":
			option = "LogLocalTime()"
		case logCrate + "TimezoneStrategy::UseUtc":
			option = "LogUTC()"
		}
	case "rotation_strategy":
		switch b.scope.pluginPath(arg) {
		case logCrate + "RotationStrategy::KeepAll":
			option = "KeepLogs(-1)"
		case logCrate + "RotationStrategy::KeepOne":
			option = "KeepLogs(0)"
		default:
			if fn, count, ok := b.call(arg); ok && fn == logCrate+"RotationStrategy::KeepSome" {
				if n := logNumber(count, "usize"); n != "" && n != "0" {
					option = "KeepLogs(" + n + ")"
				}
			}
		}
	case "file_open_strategy":
		switch b.scope.pluginPath(arg) {
		case logCrate + "FileOpenStrategy::Rotate":
			option = "NewLogOnStart()"
		case logCrate + "FileOpenStrategy::Append":
			return "", true
		}
	case "max_file_size":
		if n := logNumber(arg, "u128"); n != "" {
			option = "LogMaxFileSize(" + n + ")"
		}
	}
	if option == "" {
		return "", false
	}
	return "tauriplugin." + option, true
}

// The Rust builder takes u128 bytes but clamps the result to u64. Archive
// counts must also fit Go's int when building for a 32-bit target.
func logNumber(arg, suffix string) string {
	if len(arg) == 0 || arg[0] < '0' || arg[0] > '9' {
		return ""
	}
	s := strings.ReplaceAll(strings.TrimSuffix(arg, suffix), "_", "")
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return ""
	}
	n, ok := new(big.Int).SetString(s, 10)
	if !ok || n.BitLen() > 128 || suffix == "usize" && n.BitLen() > 31 {
		return ""
	}
	if !n.IsUint64() {
		return "18446744073709551615"
	}
	return n.String()
}

func (b *pluginBuilder) logLevel(s string) string {
	name := strings.TrimPrefix(b.scope.pluginPath(strings.TrimSpace(s)), logCrate)
	for _, prefix := range []string{"log::LevelFilter::", "log::Level::"} {
		if value, ok := strings.CutPrefix(name, prefix); ok {
			switch value {
			case "Trace", "Off":
				return "tauriplugin.LogLevel" + value
			case "Info", "Warn", "Debug", "Error":
				return "slog.Level" + value
			}
		}
	}
	return ""
}

func (b *pluginBuilder) logTarget(expr string) string {
	fn, kind, ok := b.call(expr)
	if !ok || fn != logCrate+"Target::new" {
		return ""
	}
	variant, fields, hasFields := strings.Cut(kind, "{")
	name, ok := strings.CutPrefix(b.scope.pluginPath(strings.TrimSpace(variant)), logCrate+"TargetKind::")
	if !ok {
		return ""
	}
	switch name {
	case "Stdout", "Stderr", "Webview":
		if !hasFields {
			return "tauriplugin.Log" + name + "()"
		}
		return ""
	case "LogDir", "Folder":
		if !hasFields || !strings.HasSuffix(fields, "}") {
			return ""
		}
	default:
		return ""
	}
	var file, path string
	for _, field := range splitTopLevel(strings.TrimSuffix(fields, "}"), ',') {
		if strings.TrimSpace(field) == "" {
			continue
		}
		key, value, found := strings.Cut(field, ":")
		if !found {
			return ""
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "file_name":
			if file != "" {
				return ""
			}
			if value == "None" {
				file = `""`
			} else {
				wrapper, arg, ok := b.call(value)
				if !ok || wrapper != "Some" {
					return ""
				}
				file = b.label(arg)
				if file == "" || file == `""` {
					return ""
				}
			}
		case "path":
			if path != "" || name != "Folder" {
				return ""
			}
			if wrapper, arg, ok := b.call(value); ok && wrapper == "std::path::PathBuf::from" {
				value = arg
			}
			path = b.label(value)
			if path == "" || path == `""` {
				return ""
			}
		default:
			return ""
		}
	}
	if file != "" {
		if name == "LogDir" {
			return "tauriplugin.LogDir(" + file + ")"
		}
		if path != "" {
			return "tauriplugin.LogFolder(" + path + ", " + file + ")"
		}
	}
	return ""
}
