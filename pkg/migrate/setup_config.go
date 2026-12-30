package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	setupWindowList = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(?:handle\s*\(\s*\)\s*\.\s*)?config\s*\(\s*\)\s*\.\s*app\s*\.\s*windows\b`)
	setupWindowAt   = regexp.MustCompile(`^\s*\[\s*([0-9][0-9_]*(?:usize)?)\s*\]`)
)

// Resolve the selector against the active configuration at setup time.
// The platform file and a context edit can both change app.windows.
func (p *setupParser) windowSelection(expr string) (index string, end int) {
	base := setupWindowList.FindStringSubmatch(expr)
	if base == nil || base[1] != p.app {
		return "", 0
	}
	method, arg, end := setupNextMethod(expr, len(base[0]))
	if method == "iter" && arg == "" {
		method, arg, end = setupNextMethod(expr, end)
		switch method {
		case "find":
			if label := p.contextLabelPredicate(arg); label != "" {
				return fmt.Sprintf("func()int{for i:=range cfg.App.Windows{if cfg.App.Windows[i].Label==%s{return i}};return -1}()", label), end
			}
			return "", 0
		case "next":
			method = "first"
		case "nth":
			method = "get"
		case "last":
		default:
			return "", 0
		}
	}
	switch method {
	case "first":
		if arg == "" {
			return "0", end
		}
	case "last":
		if arg == "" {
			return "len(cfg.App.Windows)-1", end
		}
	case "get":
		if n, ok := contextWindowIndex(arg); ok {
			return strconv.Itoa(n), end
		}
	}
	return "", 0
}

func windowClone(expr string, pos int) int {
	if method, arg, end := setupNextMethod(expr, pos); (method == "clone" || method == "to_owned") && arg == "" {
		return end
	}
	return pos
}

// An unwrapped selection is required. Unknown predicates and fallbacks
// leave the setup callback for the developer to port as a unit.
func (p *setupParser) requiredWindowIndex(expr string) string {
	if base := setupWindowList.FindStringSubmatch(expr); base != nil && base[1] == p.app {
		if m := setupWindowAt.FindStringSubmatch(expr[len(base[0]):]); m != nil {
			end := windowClone(expr, len(base[0])+len(m[0]))
			if n, ok := contextWindowIndex(m[1]); ok && end == len(expr) {
				return strconv.Itoa(n)
			}
			return ""
		}
	}
	index, end := p.windowSelection(expr)
	if end == 0 {
		return ""
	}
	if method, arg, stop := setupNextMethod(expr, end); method == "cloned" && arg == "" {
		end = stop
	}
	method, arg, stop := setupNextMethod(expr, end)
	switch method {
	case "unwrap":
		if arg != "" {
			return ""
		}
	case "expect", "ok_or":
		if _, ok := extractRustStringLiteral(arg); !ok {
			return ""
		}
		if method == "ok_or" {
			stop = skipSpacesAndNewlines(expr, stop)
			if stop >= len(expr) || expr[stop] != '?' {
				return ""
			}
			stop++
		}
	default:
		return ""
	}
	if windowClone(expr, stop) != len(expr) {
		return ""
	}
	return index
}

// The expression can only be a validated integer, a generated local,
// or a selection from the current app configuration. Never emit Rust text.
func windowSelectionGuard(index string, id int) (name, setup, guard string) {
	name = "windowIndex" + strconv.Itoa(id)
	setup = fmt.Sprintf("%s:=%s\n", name, index)
	guard = fmt.Sprintf("%s>=0&&%s<len(cfg.App.Windows)", name, name)
	return
}

func checkedWindowIndex(code *strings.Builder, index string, id int) string {
	// A previously selected binding is already guarded at its declaration.
	if strings.HasPrefix(index, "windowIndex") {
		return index
	}
	if contextIndex.MatchString(index) {
		fmt.Fprintf(code, "if %s>=len(cfg.App.Windows){return fmt.Errorf(\"missing app.windows[%s] in setup\")}\n", index, index)
		return index
	}
	name, setup, guard := windowSelectionGuard(index, id)
	code.WriteString(setup)
	fmt.Fprintf(code, "if !(%s){return fmt.Errorf(\"missing app.windows[%%d] in setup\",%s)}\n", guard, name)
	return name
}

// The index names the source declaration. A mutable Rust clone gets its
// own Go value before the next statement, including any subsequent clone.
type setupConfigBinding struct {
	index string
	local string
}

var (
	mutableConfig    = regexp.MustCompile(`^let\s+mut\s+`)
	optionalConfig   = regexp.MustCompile(`^if\s+let\s+(Some)\s*\(\s*mut\s+([a-zA-Z_]\w*)\s*\)\s*=\s*`)
	configAssignment = regexp.MustCompile(`^([a-zA-Z_]\w*)\s*\.\s*(\w+)\s*=\s*`)
)

func (p *setupParser) configSource(expr string) setupConfigBinding {
	expr = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(expr), "&"))
	if base, end := readIdent(expr, 0); base != "" && windowClone(expr, end) == len(expr) {
		return p.configVars[base]
	}
	return setupConfigBinding{index: p.requiredWindowIndex(expr)}
}

func (ref setupConfigBinding) copyTo(code *strings.Builder, id int) setupConfigBinding {
	source := ref.local
	if source == "" {
		source = "cfg.App.Windows[" + ref.index + "]"
	}
	ref.local = "windowOptions" + strconv.Itoa(id)
	fmt.Fprintf(code, "%s:=%s\n_=%s\n", ref.local, source, ref.local)
	return ref
}

// contextWindowField replaces entire optional fields and size values,
// so editing a copy never writes through a pointer into the declaration.
func (p *setupParser) configEdit(stmt string) (string, bool) {
	match := configAssignment.FindStringSubmatch(stmt)
	if match == nil || p.configVars[match[1]].index == "" {
		return "", false
	}
	local := p.configVars[match[1]].local
	if local == "" {
		return "", true
	}
	edit := p.contextWindowField(match[2], strings.TrimSpace(stmt[len(match[0]):]))
	if edit == "" {
		return "", true
	}
	return fmt.Sprintf("{\nwindow:=&%s\n%s\n}\n", local, edit), true
}
