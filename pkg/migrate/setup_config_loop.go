package migrate

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var setupConfiguredLoop = regexp.MustCompile(`^for\s+([a-zA-Z_]\w*)\s+in\s+(&\s*)?`)

func (b setupConfigBinding) options() string {
	if b.local != "" {
		return b.local
	}
	return "cfg.App.Windows[" + b.index + "]"
}

// configCondition only accepts a field on the selected declaration.
// Quoted text is opaque to operator matching.
func (p *setupParser) configCondition(expr string) string {
	expr = strings.TrimSpace(expr)
	masked := maskRustLiterals(expr)
	for _, op := range []string{"==", "!="} {
		if at := strings.Index(masked, op); at >= 0 {
			lhs, rhs := expr[:at], expr[at+2:]
			for attempt := 0; attempt < 2; attempt++ {
				name, field, _ := strings.Cut(strings.Join(strings.Fields(lhs), ""), ".")
				if ref := p.configVars[name]; ref.index != "" && (field == "label" || field == "label.as_str()") {
					if value := p.label(rhs); value != "" {
						return ref.options() + ".Label" + op + value
					}
				}
				lhs, rhs = rhs, lhs
			}
			return ""
		}
	}
	flat := strings.Join(strings.Fields(expr), "")
	sign := ""
	if strings.HasPrefix(flat, "!") {
		sign = "!"
		flat = flat[1:]
	}
	name, field, _ := strings.Cut(flat, ".")
	ref := p.configVars[name]
	if ref.index == "" {
		return ""
	}
	switch field {
	case "create":
		return sign + ref.options() + ".CreatesOnStartup()"
	case "visible":
		return sign + ref.options() + ".IsVisible()"
	case "resizable":
		return sign + ref.options() + ".Resizable"
	}
	return ""
}

// Generate a runtime loop. In particular, a filter after skip/take
// applies to the original indices in the active configuration.
func (p *setupParser) configuredLoop(body string, step *setupStep, bindings map[string]*setupStep, blocked func(string) bool) int {
	loop := setupConfiguredLoop.FindStringSubmatch(body)
	if loop == nil || loop[1] == "_" || blocked(loop[1]) {
		return 0
	}
	owner := setupWindowList.FindStringSubmatch(body[len(loop[0]):])
	if owner == nil || owner[1] != p.app {
		return 0
	}
	pos := len(loop[0]) + len(owner[0])
	idx := "windowIndex" + strconv.Itoa(step.id)
	ref := setupConfigBinding{index: idx}
	var tests []string
	if loop[2] == "" {
		method, arg, end := setupNextMethod(body, pos)
		if method != "iter" || arg != "" {
			return 0
		}
		pos = end
		skip := 0
		for _, allowed := range []string{"skip", "take", "filter"} {
			method, arg, end = setupNextMethod(body, pos)
			if method != allowed {
				continue
			}
			pos = end
			if method == "filter" {
				pred := contextPredicate.FindStringSubmatch(arg)
				if pred == nil || pred[1] == "_" {
					return 0
				}
				// In the predicate only the closure parameter is a window.
				parent := p.configVars
				p.configVars = map[string]setupConfigBinding{pred[1]: ref}
				condition := p.configCondition(arg[len(pred[0]):])
				p.configVars = parent
				if condition == "" {
					return 0
				}
				tests = append(tests, "!("+condition+")")
			} else {
				n, ok := contextWindowIndex(arg)
				if !ok {
					return 0
				}
				if method == "skip" {
					skip = n
					tests = append(tests, fmt.Sprintf("%s<%d", idx, n))
				} else {
					tests = append(tests, fmt.Sprintf("%s-%d>=%d", idx, skip, n))
				}
			}
		}
	}
	p.configVars[loop[1]] = ref
	p.configLoopDepth++
	steps, end, ok := p.braced(body, pos, bindings)
	p.configLoopDepth--
	delete(p.configVars, loop[1])
	if !ok {
		return 0
	}
	step.loop = "for " + idx + ":=range cfg.App.Windows{\n_=" + idx + "\n"
	if len(tests) > 0 {
		step.loop += "if " + strings.Join(tests, "||") + "{continue}\n"
	}
	step.present = steps
	return end
}
