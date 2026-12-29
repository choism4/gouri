package migrate

import (
	"strconv"
	"strings"
)

// Native Fs reads run in the backend. They neither check nor grant the
// invoking webview's command permissions or file scope.
type setupFileRead struct {
	binding      fsBinding
	prefix, call string
}

func (r setupFileRead) errName() string { return r.binding.value + "Err" }
func (r setupFileRead) code() string {
	v := r.binding.value
	return r.prefix + v + "," + r.errName() + ":=" + r.call + "\n_=" + v + "\n"
}

func (p *setupParser) fsRead(expr string, id int) (setupFileRead, int) {
	index := strconv.Itoa(id)
	files, pos, setup := p.scopeReceiver(expr, index)
	if files.kind != "files" {
		return setupFileRead{}, 0
	}
	method, arg, end := setupNextMethod(expr, pos)
	var kind, call string
	switch method {
	case "read_to_string":
		kind, call = "text", "ReadToString"
	case "read":
		kind, call = "bytes", "Read"
	default:
		return setupFileRead{}, 0
	}
	prefix, path := p.scopePath(arg, index)
	if path == "" {
		return setupFileRead{}, 0
	}
	return setupFileRead{binding: fsBinding{kind, "fileContent" + index}, prefix: setup + prefix, call: files.value + "." + call + "(tauricmd.LocalFilePath(" + path + "))"}, end
}

func (p *setupParser) bindFileRead(stmt, name string, id int) (string, bool) {
	read, end := p.fsRead(stmt, id)
	if end == 0 {
		return "", false
	}
	if name == "" || name == "_" {
		if tail, discard, ok := setupResult(stmt, end); ok && tail == "" && discard {
			return read.prefix + "_,_=" + read.call + "\n", true
		}
	}
	bind := func(code string) (string, bool) {
		if name != "" && name != "_" {
			p.fsVars[name] = read.binding
		}
		return code, true
	}
	errName := read.errName()
	if stop, ok := consumeBuilderResult(stmt, end); ok && stop == len(stmt) {
		return bind(read.code() + "if " + errName + "!=nil{return " + errName + "}\n")
	}
	method, arg, stop := setupNextMethod(stmt, end)
	if stop != len(stmt) {
		return "", false
	}
	var fallback string
	switch method {
	case "unwrap_or_default":
		if arg != "" {
			return "", false
		}
		fallback = `""`
		if read.binding.kind == "bytes" {
			fallback = "[]byte{}"
		}
	case "unwrap_or":
		if read.binding.kind != "text" {
			return "", false
		}
		fallback = p.label(arg)
		if fallback == "" {
			return "", false
		}
	default:
		return "", false
	}
	return bind(read.code() + "if " + errName + "!=nil{" + read.binding.value + "=" + fallback + "}\n")
}

func (p *setupParser) fileReadCondition(expr string, step *setupStep) bool {
	expr = strings.TrimSpace(expr)
	read, end := p.fsRead(expr, step.id)
	if end == 0 {
		return false
	}
	method, arg, stop := setupNextMethod(expr, end)
	if stop != len(expr) || arg != "" {
		return false
	}
	switch method {
	case "is_ok":
		step.guard = read.errName() + "==nil"
	case "is_err":
		step.guard = read.errName() + "!=nil"
	default:
		return false
	}
	step.guardSetup = read.code()
	return true
}

func fileSizeCondition(binding fsBinding, test string, pos int) string {
	method, arg, end := setupNextMethod(test, pos)
	if arg != "" {
		return ""
	}
	size := "len(" + binding.value + ")"
	switch method {
	case "is_empty":
		if end == len(test) {
			return size + "==0"
		}
	case "len":
		return lengthCondition(size, test[end:])
	}
	return ""
}

func (p *setupParser) fileText(arg string) string {
	expr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(arg), "&"))
	receiver, pos := p.fsReceiver(expr)
	if receiver.kind != "text" {
		return ""
	}
	if pos == len(expr) {
		return receiver.value
	}
	method, params, end := setupNextMethod(expr, pos)
	if end != len(expr) || params != "" {
		return ""
	}
	switch method {
	case "as_str":
		return receiver.value
	case "trim":
		return "strings.TrimSpace(" + receiver.value + ")"
	}
	return ""
}

// Only owned String and Vec<u8> values can outlive setup. A transformed
// string may be registered only with an explicit owned conversion.
func (p *setupParser) fileState(arg string) string {
	if p.fsVars == nil {
		return ""
	}
	expr := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(arg), ","))
	v, pos := p.fsReceiver(expr)
	if v.kind != "text" && v.kind != "bytes" {
		return ""
	}
	if pos == len(expr) {
		if v.kind == "bytes" {
			return "tauricmd.Bytes(" + v.value + ")"
		}
		return v.value
	}
	if v.kind == "text" {
		for _, suffix := range []string{".to_owned()", ".to_string()"} {
			if s, ok := strings.CutSuffix(expr, suffix); ok {
				return p.fileText(s)
			}
		}
	}
	return ""
}

func (p *setupParser) fileTitle(tail string) (string, bool) {
	if p.fsVars == nil {
		return "", false
	}
	method, arg, end := setupNextMethod(tail, 0)
	if method != "set_title" {
		return "", false
	}
	rest, discard, ok := setupResult(tail, end)
	text := p.fileText(arg)
	if !ok || rest != "" || text == "" {
		return "", false
	}
	return "SetTitle(" + text + ")", discard
}
