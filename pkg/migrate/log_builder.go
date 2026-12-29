package migrate

import (
	"math/big"
	"regexp"
	"strings"
)

const logCrate = "tauri_plugin_log::"

func (b *pluginBuilder) logOption(method, arg string) (string, bool) {
	var option string
	switch method {
	case "format":
		if f := b.logFormat(arg); f != "" {
			option = "LogFormat(" + f + ")"
		}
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
	case "filter":
		if f := b.logFilter(arg); f != "" {
			option = "LogFilter(" + f + ")"
		}
	case "target":
		if target, rest := b.logTarget(arg); target != "" && rest == "" {
			option = "AddLogTarget(" + target + ")"
		}
	case "targets":
		list := strings.TrimSpace(strings.TrimPrefix(arg, "vec!"))
		if !strings.HasPrefix(list, "[") || !strings.HasSuffix(list, "]") {
			return "", false
		}
		var targets []string
		// A level comparison inside filter can contain < or >. Consume
		// whole target calls so those operators cannot hide a separator.
		for list = strings.TrimSpace(list[1 : len(list)-1]); list != ""; {
			target, rest := b.logTarget(list)
			if target == "" {
				return "", false
			}
			targets = append(targets, target)
			if rest == "" {
				break
			}
			if rest[0] != ',' {
				return "", false
			}
			list = strings.TrimSpace(rest[1:])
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

// logTarget consumes a destination and the options that belong to it.
// A filter here must not apply to other destinations in the dispatch.
func (b *pluginBuilder) logTarget(expr string) (string, string) {
	open := strings.IndexByte(expr, '(')
	if open < 1 {
		return "", ""
	}
	end, _ := matchBalanced(expr, open, '(', ')')
	if end <= open+1 || expr[end-1] != ')' {
		return "", ""
	}
	target := b.logDestination(expr[:end])
	if target == "" {
		return "", ""
	}
	for {
		m := setupMethod.FindStringSubmatch(expr[end:])
		if m == nil {
			return target, strings.TrimSpace(expr[end:])
		}
		open = end + len(m[0]) - 1
		end, _ = matchBalanced(expr, open, '(', ')')
		if end <= open+1 || expr[end-1] != ')' {
			return "", ""
		}
		raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr[open+1:end-1]), ","))
		switch m[1] {
		case "format":
			f := b.logFormat(raw)
			if f == "" {
				return "", ""
			}
			target += ".Format(" + f + ")"
		case "filter":
			f := b.logFilter(raw)
			if f == "" {
				return "", ""
			}
			target += ".Filter(" + f + ")"
		default:
			return "", ""
		}
	}
}

var logMetadata = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(target|level)\s*\(\s*\)\s*`)

func (b *pluginBuilder) logFilter(expr string) string {
	m := eventClosure.FindStringSubmatch(expr)
	if m == nil || m[2] != "" {
		return ""
	}
	body := strings.TrimSpace(expr[len(m[0]):])
	if matchesOuterDelim(body, '{', '}') {
		body = strings.TrimSpace(body[1 : len(body)-1])
	}
	condition := predicateExpression(m[1], body, b.logTerm)
	if condition == "" {
		return ""
	}
	return "func(level slog.Level,target string)bool{return " + condition + "}"
}

func (b *pluginBuilder) logTerm(name, expr string) string {
	m := logMetadata.FindStringSubmatch(expr)
	if m == nil || m[1] != name {
		return ""
	}
	tail := expr[len(m[0]):]
	if m[2] == "target" {
		if strings.HasPrefix(tail, "==") || strings.HasPrefix(tail, "!=") {
			if value := b.label(tail[2:]); value != "" {
				return "target" + tail[:2] + value
			}
		}
		if method, ok := strings.CutPrefix(tail, "."); ok {
			return b.stringPredicate("target", method)
		}
		return ""
	}
	// log::Level starts with Error, whereas slog starts with Trace.
	for _, op := range [][2]string{{"==", "=="}, {"!=", "!="}, {"<=", ">="}, {">=", "<="}, {"<", ">"}, {">", "<"}} {
		if right, ok := strings.CutPrefix(tail, op[0]); ok {
			value := b.logLevel(right)
			if value == "" {
				return ""
			}
			return "level" + op[1] + value
		}
	}
	return ""
}

func (b *pluginBuilder) logDestination(expr string) string {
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
