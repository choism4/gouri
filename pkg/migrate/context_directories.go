package migrate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const contextDirectoriesPath = ".config_mut().app.app_directories_override"

func (b *pluginBuilder) contextSome(expr string) (string, bool) {
	name, inner, ok := b.call(strings.TrimSpace(expr))
	return inner, ok && (name == "Some" || name == "Option::Some" || name == "std::option::Option::Some")
}

func (b *pluginBuilder) contextDirectoryVariant(expr string) (string, string) {
	value, ok := b.contextSome(expr)
	if !ok {
		return "", ""
	}
	name, arg, ok := b.call(value)
	if !ok {
		return "", ""
	}
	for _, prefix := range []string{"tauri::utils::config::AppDirectoriesOverride::", "tauri_utils::config::AppDirectoriesOverride::"} {
		if kind, ok := strings.CutPrefix(name, prefix); ok {
			return kind, arg
		}
	}
	return "", ""
}

func (b *pluginBuilder) contextDirectories(expr string) string {
	switch b.scope.pluginPath(expr) {
	case "None", "Option::None", "std::option::Option::None":
		return "cfg.App.AppDirectoriesOverride=nil\n"
	}
	var data []byte
	kind, arg := b.contextDirectoryVariant(expr)
	switch kind {
	case "Root":
		path, err := strconv.Unquote(b.setupPath(arg))
		if err != nil {
			return ""
		}
		data, _ = json.Marshal(path)
	case "Directories":
		fields, ok := b.contextDirectoryFields(arg)
		if !ok {
			return ""
		}
		data, _ = json.Marshal(fields)
	default:
		return ""
	}
	return "cfg.App.AppDirectoriesOverride=json.RawMessage(" + strconv.Quote(string(data)) + ")\n"
}

func (b *pluginBuilder) contextDirectoryFields(arg string) (map[string]string, bool) {
	typ, body, ok := strings.Cut(arg, "{")
	if !ok || !strings.HasSuffix(body, "}") {
		return nil, false
	}
	path := b.scope.pluginPath(strings.TrimSpace(typ))
	if path != "tauri::utils::config::AppDirectoryOverrides" && path != "tauri_utils::config::AppDirectoryOverrides" {
		return nil, false
	}
	out := map[string]string{}
	seen := map[string]bool{}
	items := menuArgs(strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(body, "}")), ","))
	for i, field := range items {
		if rest, ok := strings.CutPrefix(field, ".."); ok {
			def, params, ok := b.call(strings.TrimSpace(rest))
			if !ok || params != "" || i != len(items)-1 || def != "Default::default" && def != "std::default::Default::default" && def != path+"::default" {
				return nil, false
			}
			return out, true
		}
		key, value, ok := strings.Cut(field, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || seen[key] {
			return nil, false
		}
		seen[key] = true
		switch key {
		case "config", "data", "cache", "log":
		case "local_data":
			key = "localData"
		default:
			return nil, false
		}
		switch b.scope.pluginPath(value) {
		case "None", "Option::None", "std::option::Option::None":
			continue
		}
		item, ok := b.contextSome(value)
		if !ok {
			return nil, false
		}
		value, err := strconv.Unquote(b.setupPath(item))
		if err != nil {
			return nil, false
		}
		out[key] = value
	}
	return out, len(seen) == 5
}

// Keep the exact byte offset of the closing brace. Trimming the suffix
// would also consume bytes from the next edit for a multi-line builder.
func contextIfBody(text string, start int) (string, int, bool) {
	start = skipSpacesAndNewlines(text, start)
	if start >= len(text) || text[start] != '{' {
		return "", 0, false
	}
	end, _ := matchBalanced(text, start, '{', '}')
	if end <= start+1 || text[end-1] != '}' {
		return "", 0, false
	}
	if next, _ := readIdent(text, skipSpacesAndNewlines(text, end)); next == "else" {
		return "", 0, false
	}
	return strings.TrimSpace(text[start+1 : end-1]), end, true
}

var contextEnv = regexp.MustCompile(`^if\s+let\s+Ok\s*\(\s*([a-zA-Z_]\w*)\s*\)\s*=\s*([a-zA-Z_]\w*(?:\s*::\s*[a-zA-Z_]\w*)*)\s*\(`)

// Keep the lookup in the launched app. A missing or non-Unicode variable
// must leave the configured folders alone, just like if let Ok(v) = env::var.
func (b *pluginBuilder) contextEnvRoot(text string, paths map[string]string) (string, int) {
	m := contextEnv.FindStringSubmatch(text)
	if m == nil || m[1] == "_" || b.scope.pluginPath(m[2]) != "std::env::var" {
		return "", 0
	}
	if _, shadow := paths[m[1]]; shadow {
		return "", 0
	}
	arg, end := setupArguments(text, len(m[0])-1)
	if end == 0 {
		return "", 0
	}
	key := b.label(arg)
	if key == "" {
		return "", 0
	}
	body, end, ok := contextIfBody(text, end)
	if !ok {
		return "", 0
	}
	left, right, ok := strings.Cut(strings.TrimSuffix(body, ";"), "=")
	if !ok {
		return "", 0
	}
	left = strings.Join(strings.Fields(left), "")
	id, off := readIdent(left, 0)
	base, ok := paths[id]
	if !ok || base+left[off:] != contextDirectoriesPath {
		return "", 0
	}
	kind, value := b.contextDirectoryVariant(right)
	if kind != "Root" {
		return "", 0
	}
	if name, item, call := b.call(value); call && name == "std::path::PathBuf::from" {
		value = item
	} else if raw, ok := strings.CutSuffix(value, ".into()"); ok {
		value = strings.TrimSpace(raw)
	} else {
		return "", 0
	}
	if value != m[1] {
		return "", 0
	}
	return fmt.Sprintf("if dir,ok:=os.LookupEnv(%s);ok && utf8.ValidString(dir){cfg.App.AppDirectoriesOverride,_=json.Marshal(dir)}\n", key), end
}
