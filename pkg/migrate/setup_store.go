package migrate

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var storeSetupCall = regexp.MustCompile(`\.\s*(?:store|store_builder|get_store)\s*\(|\bStoreBuilder\b`)
var storeNumber = regexp.MustCompile(`^(-?[0-9][0-9_]*(?:\.[0-9_]+)?(?:[eE][+-]?[0-9_]+)?)(?:[ui](?:8|16|32|64|size)|f64)?$`)

func (p *setupParser) storeBinding(name string) bool {
	return p.stores[name] != "" || p.storeValues[name] != ""
}

func (s *setupStep) storeValueName() string {
	return "storeValue" + strconv.Itoa(s.id)
}

// A value obtained by Store::get is an owned snapshot. Keep the JSON
// bytes even if the source key is changed or deleted within the branch.
// A present null must still enter the Some arm.
func (p *setupParser) readStoreValue(expr string, step *setupStep) int {
	name, pos := readIdent(expr, 0)
	handle := p.stores[name]
	if handle == "" {
		return 0
	}
	method, arg, end := setupNextMethod(expr, pos)
	if method != "get" {
		return 0
	}
	key := p.label(arg)
	if key == "" {
		return 0
	}
	step.storeRead = handle + ".Get(" + key + ",&" + step.storeValueName() + ")"
	step.guard = "found"
	return end
}

var setupLengthComparison = regexp.MustCompile(`^(==|!=|>=|<=|>|<)\s*([0-9][0-9_]*(?:usize)?)$`)
var storeAsBool = regexp.MustCompile(`^\|\s*(\w+)\s*\|\s*(\w+)\s*\.\s*as_bool\s*\(\s*\)$`)

// Rust String and Vec<u8> lengths and Store::length return usize. Keep
// literal comparisons valid on 32-bit hosts.
func lengthCondition(value, expr string) string {
	cmp := setupLengthComparison.FindStringSubmatch(strings.TrimSpace(expr))
	if cmp == nil {
		return ""
	}
	count := strings.ReplaceAll(strings.TrimSuffix(cmp[2], "usize"), "_", "")
	if n, err := strconv.ParseUint(count, 10, 31); err == nil {
		return value + cmp[1] + strconv.FormatUint(n, 10)
	}
	return ""
}

// Evaluate preferences at startup, after all preceding writes. Only
// accept complete predicates on known store handles.
func (p *setupParser) storeCondition(expr string, step *setupStep) bool {
	expr = strings.TrimSpace(expr)
	expr, negate := strings.CutPrefix(expr, "!")
	expr = strings.TrimSpace(expr)
	name, pos := readIdent(expr, 0)
	handle := p.stores[name]
	if handle == "" {
		return false
	}
	method, arg, end := setupNextMethod(expr, pos)
	switch method {
	case "has":
		if key := p.label(arg); key != "" && end == len(expr) {
			step.guard = handle + ".Has(" + key + ")"
		}
	case "is_empty":
		if arg == "" && end == len(expr) {
			step.guard = handle + ".IsEmpty()"
		}
	case "length":
		if negate || arg != "" {
			return false
		}
		step.guard = lengthCondition(handle+".Length()", expr[end:])
	case "get":
		key := p.label(arg)
		if key == "" {
			return false
		}
		next, fn, stop := setupNextMethod(expr, end)
		switch next {
		case "is_some", "is_none":
			if fn == "" && stop == len(expr) {
				step.guard = handle + ".Has(" + key + ")"
				negate = negate != (next == "is_none")
			}
		case "and_then":
			m := storeAsBool.FindStringSubmatch(fn)
			last, fallback, final := setupNextMethod(expr, stop)
			if m == nil || m[1] != m[2] || final != len(expr) {
				return false
			}
			if last == "unwrap_or_default" && fallback == "" {
				fallback = "false"
			} else if last != "unwrap_or" || !menuBool(fallback) {
				return false
			}
			if p.readStoreValue(expr, step) == 0 {
				return false
			}
			// A non-boolean, including null, takes the same fallback as a
			// missing key. A JSON string "true" is not a boolean.
			if fallback == "true" {
				step.guard = `!found || string(` + step.storeValueName() + `)!="false"`
			} else {
				step.guard = `found && string(` + step.storeValueName() + `)=="true"`
			}
		}
	}
	if step.guard == "" {
		return false
	}
	if negate {
		step.guard = "!(" + step.guard + ")"
	}
	return true
}

// A store opened by native setup is also the store returned to the
// frontend by load and get_store. Keep that handle registered even
// after the Rust local goes out of scope.
func (p *setupParser) storeStatement(stmt string, id int) string {
	name := ""
	if m := setupLet.FindStringSubmatch(stmt); m != nil {
		name = m[1]
		stmt = strings.TrimSpace(stmt[len(m[0]):])
	}
	owner, end := readIdent(stmt, 0)
	if store := p.stores[owner]; store != "" {
		if name != "" && name != "_" {
			return ""
		}
		return p.storeChange(store, stmt[end:])
	}
	result, pos := p.storeCall(stmt, "")
	if pos == 0 || name == p.app {
		return ""
	}
	if strings.TrimSpace(stmt[pos:]) == "" && (name == "" || name == "_") {
		return "_,_=" + result + "\n"
	}
	pos, ok := consumeBuilderResult(stmt, pos)
	if !ok {
		return ""
	}
	handle := "store" + strconv.Itoa(id)
	code := fmt.Sprintf("%s,err:=%s\nif err!=nil{return err}\n", handle, result)
	rest := strings.TrimSpace(stmt[pos:])
	if rest != "" {
		if name != "" && name != "_" {
			return ""
		}
		action := p.storeChange(handle, rest)
		if action == "" {
			return ""
		}
		return code + action
	}
	if name != "" && name != "_" {
		p.stores[name] = handle
	}
	return code + "_=" + handle + "\n"
}

// A Result matched by if let Ok, or converted with .ok(), keeps
// the original failure branch. A get_store lookup must never open a file.
func (p *setupParser) storeCall(expr, pattern string) (string, int) {
	owner, pos := readIdent(expr, 0)
	var path string
	var builder bool
	if owner == p.app {
		method, arg, end := setupNextMethod(expr, pos)
		if method == "handle" && arg == "" {
			method, arg, end = setupNextMethod(expr, end)
		}
		path, pos = p.label(arg), end
		switch method {
		case "get_store":
			if path == "" || pattern != "Some" {
				return "", 0
			}
			return "tauriplugin.GetStore(app," + path + ")", pos
		case "store":
		case "store_builder":
			builder = true
		default:
			return "", 0
		}
	} else if m := rustPluginCall.FindStringSubmatch(expr); m != nil && strings.HasPrefix(expr, m[0]) && p.scope.pluginPath(m[1]) == "tauri_plugin_store::StoreBuilder::new" {
		raw, end := setupArguments(expr, len(m[0])-1)
		a := menuArgs(raw)
		if len(a) != 2 || !(&menuParser{app: p.app}).appRef(a[0]) {
			return "", 0
		}
		path, pos, builder = p.label(a[1]), end, true
	}
	if path == "" || pos == 0 {
		return "", 0
	}
	var args string
	if builder {
		args, pos = p.storeOptions(expr, pos)
		if pos == 0 {
			return "", 0
		}
	}
	if pattern == "Some" {
		suffix := setupOK.FindStringIndex(expr[pos:])
		if suffix == nil {
			return "", 0
		}
		pos += suffix[1]
	}
	return "tauriplugin.OpenStore(app," + path + args + ")", pos
}

func mentionsSetupStore(m *rustModule, masked string) bool {
	if storeSetupCall.MatchString(masked) {
		return true
	}
	for _, call := range rustPluginCall.FindAllStringSubmatch(masked, -1) {
		if m.pluginPath(call[1]) == "tauri_plugin_store::StoreBuilder::new" {
			return true
		}
	}
	return false
}

// Only accept values whose Rust meaning is known. For literal json!
// objects keep the source key order and number spelling in the input
// to the runtime's version-specific serde_json decoder.
func (b *pluginBuilder) storeValue(expr string) string {
	expr = strings.TrimSpace(expr)
	if key := b.label(expr); key != "" {
		return key
	}
	if menuBool(expr) {
		return expr
	}
	if b.scope.pluginPath(expr) == "serde_json::Value::Null" {
		return "nil"
	}
	if m := storeNumber.FindStringSubmatch(expr); m != nil {
		if n := strings.ReplaceAll(m[1], "_", ""); json.Valid([]byte(n)) {
			return "json.RawMessage(" + strconv.Quote(n) + ")"
		}
	}
	name, raw, ok := strings.Cut(expr, "!")
	if !ok || b.scope.pluginPath(strings.TrimSpace(name)) != "serde_json::json" {
		return ""
	}
	raw = strings.TrimSpace(raw)
	if !matchesOuterDelim(raw, '(', ')') {
		return ""
	}
	value := strings.TrimSpace(raw[1 : len(raw)-1])
	if json.Valid([]byte(value)) {
		return "json.RawMessage(" + strconv.Quote(value) + ")"
	}
	return b.label(value)
}

func (p *setupParser) storeChange(handle, stmt string) string {
	method, arg, end := setupNextMethod(stmt, 0)
	if end == 0 {
		return ""
	}
	a := menuArgs(arg)
	call := handle + "." + rustIdentToGoPascal(method)
	switch method {
	case "set":
		if end != len(stmt) || len(a) != 2 {
			return ""
		}
		name := a[1]
		if m := setupClone.FindStringSubmatch(name); m != nil {
			name = m[1]
		}
		key, value := p.label(a[0]), p.storeValues[name]
		if value == "" {
			value = p.storeValue(a[1])
		}
		if key == "" || value == "" {
			return ""
		}
		return fmt.Sprintf("if err:=%s(%s,%s);err!=nil{return err}\n", call, key, value)
	case "delete":
		if key := p.label(arg); end == len(stmt) && key != "" {
			return call + "(" + key + ")\n"
		}
	case "clear", "reset":
		if end == len(stmt) && arg == "" {
			return call + "()\n"
		}
	case "save", "reload", "reload_ignore_defaults":
		tail, discard, ok := setupResult(stmt, end)
		if !ok || arg != "" || tail != "" {
			return ""
		}
		if discard {
			return "_=" + call + "()\n"
		}
		return "if err:=" + call + "();err!=nil{return err}\n"
	}
	return ""
}

// StoreBuilder::defaults replaces earlier defaults. Further default
// calls replace the value of one key without changing the other keys.
func (b *pluginBuilder) storeDefaults(expr string) map[string]string {
	name, raw, ok := b.call(expr)
	if !ok || name != "std::collections::HashMap::from" || !matchesOuterDelim(raw, '[', ']') {
		return nil
	}
	fields := map[string]string{}
	items := strings.TrimSuffix(strings.TrimSpace(raw[1:len(raw)-1]), ",")
	for _, pair := range menuArgs(items) {
		if !matchesOuterDelim(pair, '(', ')') {
			return nil
		}
		params := menuArgs(strings.TrimSuffix(strings.TrimSpace(pair[1:len(pair)-1]), ","))
		if len(params) != 2 {
			return nil
		}
		key, value := b.label(params[0]), b.storeValue(params[1])
		if key == "" || value == "" {
			return nil
		}
		fields[key] = value
	}
	return fields
}

func (p *setupParser) storeOptions(stmt string, pos int) (string, int) {
	var opts []string
	var defaults map[string]string
	auto := ""
	for {
		method, arg, end := setupNextMethod(stmt, pos)
		switch method {
		case "build":
			if arg != "" {
				return "", 0
			}
			if defaults != nil {
				var values []string
				for _, k := range slices.Sorted(maps.Keys(defaults)) {
					values = append(values, k+":"+defaults[k])
				}
				opts = append(opts, ",tauriplugin.StoreDefaults(map[string]any{"+strings.Join(values, ",")+"})")
			}
			return strings.Join(opts, "") + auto, end
		case "default":
			a := menuArgs(arg)
			if len(a) != 2 {
				return "", 0
			}
			key, value := p.label(a[0]), p.storeValue(a[1])
			if key == "" || value == "" {
				return "", 0
			}
			if defaults == nil {
				defaults = map[string]string{}
			}
			defaults[key] = value
		case "defaults":
			defaults = p.storeDefaults(arg)
			if defaults == nil {
				return "", 0
			}
		case "create_new", "override_defaults", "disable_auto_save":
			if arg != "" {
				return "", 0
			}
			if method == "disable_auto_save" {
				auto = ",tauriplugin.StoreManualSave()"
			} else {
				opts = append(opts, ",tauriplugin.Store"+rustIdentToGoPascal(method)+"()")
			}
		case "auto_save":
			name, raw, ok := p.call(arg)
			if !ok {
				return "", 0
			}
			var factor uint64
			var unit string
			switch name {
			case "std::time::Duration::from_millis", "core::time::Duration::from_millis":
				factor, unit = 1_000_000, "time.Millisecond"
			case "std::time::Duration::from_secs", "core::time::Duration::from_secs":
				factor, unit = 1_000_000_000, "time.Second"
			default:
				return "", 0
			}
			n, err := strconv.ParseUint(strings.ReplaceAll(strings.TrimSuffix(raw, "u64"), "_", ""), 10, 64)
			if err != nil || n > (1<<63-1)/factor {
				return "", 0
			}
			auto = fmt.Sprintf(",tauriplugin.StoreAutoSave(%d*%s)", n, unit)
		default:
			return "", 0
		}
		pos = end
	}
}
