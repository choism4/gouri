package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Resolve only the application (or its AppHandle) and a direct call.
// Scheme registration is opt-in in Tauri. A configured scheme alone must
// not modify the desktop's URL associations during setup.
const deepLinkReceiver = `^([a-zA-Z_]\w*)(?:\s*\.\s*handle\s*\(\s*\))?\s*\.\s*deep_link\s*\(\s*\)\s*\.\s*`

var (
	deepLinkSetupCall = regexp.MustCompile(`\.\s*deep_link\s*\(\s*\)\s*\.\s*(?:register_all|register|unregister|get_current)\s*\(`)
	deepLinkChange    = regexp.MustCompile(deepLinkReceiver + `(register_all|register|unregister)\s*\(`)
	deepLinkCurrent   = regexp.MustCompile(deepLinkReceiver + `get_current\s*\(\s*\)`)
)

func (p *setupParser) changeScheme(stmt string) string {
	if !p.deepLinks {
		return ""
	}
	if decl := setupLet.FindStringSubmatch(stmt); decl != nil && decl[1] == "_" {
		stmt = strings.TrimSpace(stmt[len(decl[0]):])
	}
	m := deepLinkChange.FindStringSubmatch(stmt)
	if m == nil || m[1] != p.app {
		return ""
	}
	open := len(m[0]) - 1
	end, _ := matchBalanced(stmt, open, '(', ')')
	if end <= open+1 || stmt[end-1] != ')' {
		return ""
	}
	args := menuArgs(stmt[open+1 : end-1])
	var call string
	if m[2] == "register_all" {
		if len(args) != 0 {
			return ""
		}
		call = "tauriplugin.RegisterSchemes(app)"
	} else {
		if len(args) != 1 {
			return ""
		}
		scheme := p.label(args[0])
		if scheme == "" {
			return ""
		}
		call = "tauriplugin." + rustIdentToGoPascal(m[2]) + "Scheme(app," + scheme + ")"
	}
	tail, discard, ok := setupResult(stmt, end)
	if !ok || tail != "" {
		return ""
	}
	if discard {
		return "_=" + call + "\n"
	}
	return "if err:=" + call + ";err!=nil{return err}\n"
}

// Keep nil (no URL) and an empty but present list distinct. Calling
// get_current in setup does not subscribe to future events.
func (s *setupStep) urls() string { return "urls" + strconv.Itoa(s.id) }

func (s *setupStep) writeOpenedURLs(code *strings.Builder) {
	fmt.Fprintf(code, "if %s,err:=tauriplugin.OpenedURLs(app);err!=nil{return err}else if %s!=nil{\n", s.urls(), s.urls())
	writeSetupBranches(code, s)
}

func setupURLValue(expr string, bindings map[string]*setupStep, asText bool) string {
	raw := strings.TrimPrefix(strings.Join(strings.Fields(expr), ""), "&")
	name, n := readIdent(raw, 0)
	binding := bindings[name]
	if binding == nil || !binding.openedURLs {
		return ""
	}
	rest := strings.TrimSuffix(raw[n:], ".clone()")
	switch rest {
	case "", ".as_slice()":
		if !asText {
			return binding.urls()
		}
	case "[0].as_str()", "[0].to_string()", ".first().unwrap().as_str()", ".first().unwrap().to_string()":
		return binding.urls() + "[0]"
	case "[0]", ".first().unwrap()":
		if !asText {
			return binding.urls() + "[0]"
		}
	}
	return ""
}
