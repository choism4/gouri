package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var fileScopeCall = regexp.MustCompile(`\.\s*(?:fs_scope|asset_protocol_scope)\s*\(`)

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
	}
	if binding.kind == "app" {
		method, arg, next := setupNextMethod(expr, end)
		if method == "handle" && arg == "" {
			end = next
		}
	}
	return binding, end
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
	receiver, pos := p.fsReceiver(stmt)
	bind := name != "" && name != "_"
	if receiver.kind == "app" && bind && pos == len(stmt) {
		p.fsVars[name] = receiver
		return "", true
	}
	index := strconv.Itoa(id)
	var setup string
	if receiver.kind == "app" {
		method, arg, end := setupNextMethod(stmt, pos)
		getter := ""
		switch method {
		case "fs_scope":
			if p.hasFS {
				getter = "FSScope"
			}
		case "asset_protocol_scope":
			// The manager owns this scope even without tauri-plugin-fs. Never
			// substitute the plugin scope or change the asset protocol setting.
			getter = "AssetProtocolScope"
		}
		if getter != "" && arg == "" {
			handle := "fileScope" + index
			setup = handle + ",err:=tauriplugin." + getter + "(app)\nif err!=nil{return err}\n"
			receiver = fsBinding{"scope", handle}
			pos = end
		}
	}
	if receiver.kind == "scope" {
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
	if !bind || (receiver.kind != "app" && receiver.kind != "path") {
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
	case "app":
		method, arg, next := setupNextMethod(expr, pos)
		if method != "path" || arg != "" || index == "" {
			return "", ""
		}
		method, arg, next = setupNextMethod(expr, next)
		if arg != "" {
			return "", ""
		}
		switch method {
		case "app_data_dir", "app_config_dir", "app_cache_dir", "app_log_dir", "app_local_data_dir",
			"audio_dir", "cache_dir", "config_dir", "data_dir", "local_data_dir", "document_dir", "download_dir",
			"picture_dir", "public_dir", "video_dir", "resource_dir", "temp_dir", "desktop_dir", "executable_dir",
			"font_dir", "home_dir", "runtime_dir", "template_dir":
		default:
			return "", ""
		}
		stop, ok := consumeBuilderResult(expr, next)
		if !ok {
			return "", ""
		}
		value = "scopeRoot" + index
		prefix = fmt.Sprintf("resolver%s,err:=gourirt.PathFor(app)\nif err!=nil{return err}\n%s,err:=resolver%s.%s()\nif err!=nil{return err}\n", index, value, index, rustIdentToGoPascal(method))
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

func (p *setupParser) fsCondition(expr string, step *setupStep) bool {
	if p.fsVars == nil {
		return false
	}
	used := false
	condition := predicateExpression(p.app, expr, func(_, test string) string {
		receiver, pos := p.fsReceiver(test)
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
		used = true
		return receiver.value + "." + rustIdentToGoPascal(method) + "(" + path + ")"
	})
	if condition == "" || !used {
		return false
	}
	step.guard = condition
	return true
}
