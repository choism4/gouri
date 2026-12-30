package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	cliField   = regexp.MustCompile(`^(\w+)\s*\.\s*(args|subcommand)\b\s*`)
	cliRead    = regexp.MustCompile(`^(\w+)\s*\.\s*(value|occurrences)\b\s*`)
	cliClosure = regexp.MustCompile(`^\|\s*(\w+)\s*\|\s*`)
	cliSome    = regexp.MustCompile(`^(==|!=)\s*Some\s*\(`)
)

// Direct indexing is fallible: in particular, help and version replace
// the configured arguments. Only optional lookups use a missing fallback.
func (p *setupParser) cliCondition(expr string, step *setupStep) bool {
	expr, negate := strings.CutPrefix(strings.TrimSpace(expr), "!")
	expr = strings.TrimSpace(expr)
	f := cliField.FindStringSubmatch(expr)
	if f == nil || p.cliVars[f[1]] == "" {
		return false
	}
	launch := p.cliVars[f[1]]
	tail := expr[len(f[0]):]
	method, arg, end := setupNextMethod(tail, 0)
	var guard, setup string
	if f[2] == "subcommand" {
		if end == len(tail) && arg == "" {
			switch method {
			case "is_some":
				guard = launch + ".Subcommand!=nil"
			case "is_none":
				guard = launch + ".Subcommand==nil"
			}
		}
	} else {
		indexed := strings.HasPrefix(tail, "[")
		if indexed {
			end, _ = matchBalanced(tail, 0, '[', ']')
			if end <= 1 || tail[end-1] != ']' {
				return false
			}
			arg = tail[1 : end-1]
		} else if method != "contains_key" && method != "get" {
			return false
		}
		key := p.label(arg)
		if key == "" {
			return false
		}
		value := fmt.Sprintf("launchArg%d", step.id)
		found := fmt.Sprintf("launchFound%d", step.id)
		rest := strings.TrimSpace(tail[end:])
		switch {
		case indexed:
			// A leading ! on an integer negates its bits before a comparison.
			if negate {
				if f := cliRead.FindStringSubmatch("arg" + rest); f != nil && f[2] == "occurrences" {
					return false
				}
			}
			guard = p.cliArgument("arg"+rest, "arg", value)
		case method == "contains_key" && rest == "":
			value, guard = "_", found
		case method == "get":
			guard = p.cliLookup(rest, value, found)
		}
		setup = fmt.Sprintf("%s,%s:=%s.Args[%s]\n", value, found, launch, key)
		if indexed {
			setup += fmt.Sprintf("if !%s{return fmt.Errorf(\"missing command line argument %%q\",%s)}\n", found, key)
		} else if value != "_" {
			setup += "_=" + found + "\n"
		}
	}
	if guard == "" {
		return false
	}
	if negate {
		guard = "!(" + guard + ")"
	}
	step.guardSetup, step.guard = setup, guard
	return true
}

func cliDefault(expr string) string {
	op, arg, end := setupNextMethod(expr, 0)
	if end == len(expr) {
		if op == "unwrap_or_default" && arg == "" {
			return "false"
		}
		if op == "unwrap_or" && menuBool(arg) {
			return arg
		}
	}
	return ""
}

func (p *setupParser) cliLookup(expr, value, found string) string {
	op, arg, end := setupNextMethod(expr, 0)
	m := cliClosure.FindStringSubmatch(arg)
	if m == nil {
		return ""
	}
	body := strings.TrimSpace(arg[len(m[0]):])
	tail := strings.TrimSpace(expr[end:])
	if op == "and_then" {
		// ArgData defaults to a nil Value. For these conversions missing
		// and JSON null both result in None.
		field := cliRead.FindStringSubmatch(body)
		if field == nil || field[2] != "value" {
			return ""
		}
		kind, params, stop := setupNextMethod(body, len(field[0]))
		if stop != len(body) || params != "" || (kind != "as_bool" && kind != "as_str") {
			return ""
		}
		return p.cliArgument(body+tail, m[1], value)
	}
	test := p.cliArgument(body, m[1], value)
	if test == "" {
		return ""
	}
	if op == "is_some_and" && tail == "" {
		return found + "&&(" + test + ")"
	}
	if op == "map" {
		switch cliDefault(tail) {
		case "true":
			return "!" + found + "||(" + test + ")"
		case "false":
			return found + "&&(" + test + ")"
		}
	}
	return ""
}

func (p *setupParser) cliArgument(expr, name, value string) string {
	field := cliRead.FindStringSubmatch(expr)
	if field == nil || field[1] != name {
		return ""
	}
	expr = expr[len(field[0]):]
	if field[2] == "occurrences" {
		if strings.HasSuffix(expr, "usize") {
			return ""
		}
		return lengthCondition(value+".Occurrences", strings.TrimSuffix(expr, "u8"))
	}
	op, arg, end := setupNextMethod(expr, 0)
	if arg != "" {
		return ""
	}
	rest := strings.TrimSpace(expr[end:])
	switch op {
	case "is_null":
		if rest == "" {
			return value + ".Value==nil"
		}
	case "as_bool":
		switch cliDefault(rest) {
		case "true":
			return value + ".Value!=false"
		case "false":
			return value + ".Value==true"
		}
	case "as_str":
		if cmp := cliSome.FindStringSubmatch(rest); cmp != nil {
			key, end := setupArguments(rest, len(cmp[0])-1)
			if s := p.label(key); end == len(rest) && s != "" {
				return value + ".Value" + cmp[1] + s
			}
		}
	}
	return ""
}
