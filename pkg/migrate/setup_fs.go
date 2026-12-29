package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var fsSetupCall = regexp.MustCompile(`\.\s*(?:fs|fs_scope|asset_protocol_scope)\s*\(`)

// Scope, path and AppHandle locals live only in the block that introduced
// them. The Go names come from the statement number, not the Rust source.
type fsBinding struct {
	kind, value string
}

func (p *setupParser) fsReceiver(expr string) (fsBinding, int) {
	owner, end := readIdent(expr, 0)
	binding := p.fsVars[owner]
	if owner == p.app {
		binding = fsBinding{"app", "app"}
	} else if win := p.fsWindows[owner]; win != nil && !win.openedURLs {
		// A Tauri window resolves paths and scopes through the same manager.
		// The original window lookup must still succeed before this code runs.
		binding = fsBinding{"window", "app"}
	}
	if binding.kind == "app" || binding.kind == "window" {
		method, arg, next := setupNextMethod(expr, end)
		if (method == "app_handle" || method == "handle" && binding.kind == "app") && arg == "" {
			end = next
			binding.kind = "app"
		}
	}
	if binding.kind != "" && binding.kind != "window" {
		if method, arg, next := setupNextMethod(expr, end); method == "clone" && arg == "" {
			end = next
		}
	}
	return binding, end
}

// A scope handle can be bound, used immediately or looked up in a
// condition. Resolving the handle never changes the caller's permissions.
func (p *setupParser) scopeReceiver(expr string, index string) (fsBinding, int, string) {
	receiver, pos := p.fsReceiver(expr)
	if receiver.kind != "app" && receiver.kind != "window" {
		return receiver, pos, ""
	}
	method, arg, end := setupNextMethod(expr, pos)
	if arg != "" {
		return receiver, pos, ""
	}
	var getter string
	switch method {
	case "fs":
		if !p.hasFS {
			return receiver, pos, ""
		}
		handle := "files" + index
		return fsBinding{"files", handle}, end, handle + ",err:=tauriplugin.FSFor(app)\nif err!=nil{return err}\n"
	case "fs_scope":
		if !p.hasFS {
			return receiver, pos, ""
		}
		getter = "FSScope"
	case "asset_protocol_scope":
		getter = "AssetProtocolScope"
	default:
		return receiver, pos, ""
	}
	handle := "fileScope" + index
	return fsBinding{"scope", handle}, end, handle + ",err:=tauriplugin." + getter + "(app)\nif err!=nil{return err}\n"
}

func scopeResolver(index string) (string, string) {
	name := "resolver" + index
	return name, name + ",err:=gourirt.PathFor(app)\nif err!=nil{return err}\n"
}

func (p *setupParser) fsStatement(stmt string, id int) (string, bool) {
	var name string
	if m := setupLet.FindStringSubmatch(stmt); m != nil {
		name = m[1]
		if name == p.app {
			return "", false
		}
		stmt = strings.TrimSpace(stmt[len(m[0]):])
	}
	index := strconv.Itoa(id)
	receiver, pos, setup := p.scopeReceiver(stmt, index)
	bind := name != "" && name != "_"
	if bind && receiver.kind == "app" && pos == len(stmt) {
		p.fsVars[name] = receiver
		return "", true
	}
	if bind && (receiver.kind == "app" || receiver.kind == "window") {
		if method, arg, next := setupNextMethod(stmt, pos); method == "path" && arg == "" && next == len(stmt) {
			ref, code := scopeResolver(index)
			p.fsVars[name] = fsBinding{"resolver", ref}
			return code + "_=" + ref + "\n", true
		}
	}
	if receiver.kind == "files" && pos != len(stmt) {
		return p.bindFileRead(stmt, name, id)
	}
	if receiver.kind == "scope" || receiver.kind == "files" {
		if bind {
			if pos != len(stmt) {
				return "", false
			}
			p.fsVars[name] = receiver
			if setup != "" {
				setup += "_=" + receiver.value + "\n"
			}
			return setup, true
		}
		method, raw, end := setupNextMethod(stmt, pos)
		args := menuArgs(raw)
		var flag string
		switch method {
		case "allow_file", "forbid_file":
			if len(args) != 1 {
				return "", false
			}
		case "allow_directory", "forbid_directory":
			if len(args) != 2 || (args[1] != "true" && args[1] != "false") {
				return "", false
			}
			flag = "," + args[1]
		default:
			return "", false
		}
		prefix, path := p.scopePath(args[0], index)
		if path == "" {
			return "", false
		}
		call := receiver.value + "." + rustIdentToGoPascal(method) + "(" + path + flag + ")"
		if end == len(stmt) {
			return setup + prefix + "_=" + call + "\n", true
		}
		stop, ok := consumeBuilderResult(stmt, end)
		if !ok || stop != len(stmt) {
			return "", false
		}
		return setup + prefix + "if err:=" + call + ";err!=nil{return err}\n", true
	}
	if !bind || (receiver.kind != "app" && receiver.kind != "window" && receiver.kind != "path" && receiver.kind != "resolver") {
		return "", false
	}
	prefix, path := p.scopePath(stmt, index)
	if path == "" {
		return "", false
	}
	handle := "filePath" + index
	p.fsVars[name] = fsBinding{"path", handle}
	return prefix + handle + ":=" + path + "\n_=" + handle + "\n", true
}

// A directory lookup is fallible and must run in statement order. A
// literal path or a join on a known path needs no preceding statements.
func (p *setupParser) scopePath(expr, index string) (prefix, value string) {
	expr = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expr), "&"))
	receiver, pos := p.fsReceiver(expr)
	switch receiver.kind {
	case "path":
		value = receiver.value
	case "app", "window", "resolver":
		if index == "" {
			return "", ""
		}
		resolver := receiver.value
		if receiver.kind != "resolver" {
			method, arg, next := setupNextMethod(expr, pos)
			if method != "path" || arg != "" {
				return "", ""
			}
			resolver, prefix = scopeResolver(index)
			pos = next
		}
		method, arg, next := setupNextMethod(expr, pos)
		call := p.scopeDirectory(method, arg)
		if call == "" {
			return "", ""
		}
		stop, ok := consumeBuilderResult(expr, next)
		if !ok {
			return "", ""
		}
		value = "scopeRoot" + index
		prefix += value + ",err:=" + resolver + "." + call + "\nif err!=nil{return err}\n"
		pos = stop
	default:
		return "", p.label(expr)
	}
	var tails []string
	for pos < len(expr) {
		method, arg, end := setupNextMethod(expr, pos)
		if method != "join" {
			return "", ""
		}
		part := p.label(arg)
		if part == "" {
			return "", ""
		}
		tails = append(tails, part)
		pos = end
	}
	if len(tails) != 0 {
		value = "gourirt.JoinPath(" + value + "," + strings.Join(tails, ",") + ")"
	}
	return prefix, value
}

// Resolve and Parse have different handling of leading directory
// variables and parent components. Leave both to the runtime resolver.
func (p *setupParser) scopeDirectory(method, arg string) string {
	switch method {
	case "parse":
		if path := p.label(arg); path != "" {
			return "Parse(" + path + ")"
		}
	case "resolve":
		a := menuArgs(arg)
		if len(a) != 2 {
			return ""
		}
		path := p.label(a[0])
		dir, ok := strings.CutPrefix(p.scope.pluginPath(a[1]), "tauri::path::BaseDirectory::")
		if !ok || path == "" {
			return ""
		}
		switch dir {
		case "AppData", "AppConfig", "AppCache", "AppLog", "AppLocalData",
			"Audio", "Cache", "Config", "Data", "LocalData", "Document", "Download", "Picture", "Public", "Video",
			"Resource", "Temp", "Desktop", "Executable", "Font", "Home", "Runtime", "Template":
			return "Resolve(" + path + ",gourirt.BaseDirectory" + dir + ")"
		}
	case "app_data_dir", "app_config_dir", "app_cache_dir", "app_log_dir", "app_local_data_dir",
		"audio_dir", "cache_dir", "config_dir", "data_dir", "local_data_dir", "document_dir", "download_dir",
		"picture_dir", "public_dir", "video_dir", "resource_dir", "temp_dir", "desktop_dir", "executable_dir",
		"font_dir", "home_dir", "runtime_dir", "template_dir":
		if arg == "" {
			return rustIdentToGoPascal(method) + "()"
		}
	}
	return ""
}

func (p *setupParser) fsCondition(expr string, step *setupStep) bool {
	if p.fsVars == nil {
		return false
	}
	if p.fileReadCondition(expr, step) {
		return true
	}
	terms := 0
	var setup strings.Builder
	condition := predicateExpression(p.app, expr, func(_, test string) string {
		terms++
		receiver, pos, pre := p.scopeReceiver(test, fmt.Sprintf("%d_%d", step.id, terms))
		setup.WriteString(pre)
		if receiver.kind == "text" || receiver.kind == "bytes" {
			return fileSizeCondition(receiver, test, pos)
		}
		if receiver.kind != "scope" {
			return ""
		}
		method, arg, end := setupNextMethod(test, pos)
		if (method != "is_allowed" && method != "is_forbidden") || end != len(test) {
			return ""
		}
		_, path := p.scopePath(arg, "")
		if path == "" {
			return ""
		}
		return receiver.value + "." + rustIdentToGoPascal(method) + "(" + path + ")"
	})
	if condition == "" || terms == 0 {
		return false
	}
	step.guard, step.guardSetup = condition, setup.String()
	return true
}
