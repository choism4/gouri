package migrate

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	stateLabelClosure = regexp.MustCompile(`^(?:move\s*)?\|\s*([a-zA-Z_]\w*)\s*(?::\s*&\s*str\s*)?\|\s*`)
	stateTuple        = regexp.MustCompile(`^\|\s*\(\s*([a-zA-Z_]\w*)\s*,\s*([a-zA-Z_]\w*)\s*\)\s*\|\s*([a-zA-Z_]\w*)$`)
	stateMatches      = regexp.MustCompile(`^(?:std\s*::\s*)?matches\s*!\s*\(`)
)

func labelChoices(choices []string) string {
	if len(choices) == 0 {
		return ""
	}
	return "(label==" + strings.Join(choices, "||label==") + ")"
}

func (b *pluginBuilder) labelPatterns(pattern string) string {
	var parts []string
	for _, expr := range splitTopLevel(strings.TrimSpace(pattern), '|') {
		text := b.label(expr)
		if text == "" {
			return ""
		}
		parts = append(parts, text)
	}
	return labelChoices(parts)
}

func (b *pluginBuilder) labelMembership(name, expr string) string {
	if name == "_" {
		return ""
	}
	if macro := stateMatches.FindString(expr); macro != "" {
		raw, end := setupArguments(expr, len(macro)-1)
		args := splitTopLevel(raw, ',')
		if end != len(expr) || len(args) != 2 || strings.TrimSpace(args[0]) != name {
			return ""
		}
		return b.labelPatterns(args[1])
	}
	if !strings.HasPrefix(expr, "[") {
		return ""
	}
	end, _ := matchBalanced(expr, 0, '[', ']')
	method, arg, after := setupNextMethod(expr, end)
	if method != "contains" || after != len(expr) || strings.Join(strings.Fields(arg), "") != "&"+name {
		return ""
	}
	list, ok := listValues(expr[:end], b.label)
	if !ok {
		return ""
	}
	return labelChoices(list)
}

func (b *pluginBuilder) labelValue(name, expr string) string {
	if name != "_" && strings.TrimSpace(expr) == name {
		return "label"
	}
	return b.label(expr)
}

// A match is ordered, including alternatives in one arm. Only consume a
// complete match with an unconditional final branch.
func (b *pluginBuilder) stateLabelMatch(name, expr string) string {
	m := eventMatch.FindStringSubmatch(expr)
	if m == nil || m[1] != name || name == "_" {
		return ""
	}
	body, rest, ok := eventBlock(expr[len(m[0]):])
	if !ok || rest != "" {
		return ""
	}
	arms := splitTopLevel(strings.TrimSuffix(body, ","), ',')
	var code strings.Builder
	for i, arm := range arms {
		index := strings.Index(maskRustLiterals(arm), "=>")
		if index < 0 {
			return ""
		}
		pattern := strings.TrimSpace(arm[:index])
		result := b.labelValue(name, strings.TrimSpace(arm[index+2:]))
		if result == "" {
			return ""
		}
		if pattern == "_" && i == len(arms)-1 {
			return code.String() + "return " + result
		}
		test := b.labelPatterns(pattern)
		if test == "" {
			return ""
		}
		code.WriteString("if " + test + "{return " + result + "}\n")
	}
	return ""
}

func (b *pluginBuilder) labelSeparator(arg string) string {
	v := b.label(arg)
	if strings.HasPrefix(arg, "'") {
		raw, err := strconv.Unquote(arg)
		if err != nil {
			return ""
		}
		v = strconv.Quote(raw)
	}
	// Empty patterns split between characters and require special treatment.
	if v == `""` {
		return ""
	}
	return v
}

func (b *pluginBuilder) stateLabelResult(name, expr string) string {
	if value := b.labelValue(name, expr); value != "" {
		return "return " + value
	}
	if strings.HasPrefix(expr, "match") {
		return b.stateLabelMatch(name, expr)
	}
	id, off := readIdent(expr, 0)
	if id != name || id == "_" {
		return ""
	}
	method, arg, end := setupNextMethod(expr, off)
	if end == 0 {
		return ""
	}
	sep := b.labelSeparator(arg)
	if sep == "" {
		return ""
	}
	var unpack string
	switch method {
	case "trim_start_matches", "trim_end_matches":
		if end != len(expr) {
			return ""
		}
		side := "Prefix"
		if method == "trim_end_matches" {
			side = "Suffix"
		}
		return "for strings.Has" + side + "(label," + sep + "){label=strings.Trim" + side + "(label," + sep + ")};return label"
	case "strip_prefix":
		unpack = "part,found:=strings.CutPrefix(label," + sep + ")"
	case "strip_suffix":
		unpack = "part,found:=strings.CutSuffix(label," + sep + ")"
	case "split_once":
		op, closure, next := setupNextMethod(expr, end)
		pair := stateTuple.FindStringSubmatch(closure)
		if op != "map" || pair == nil || pair[3] == "_" || pair[1] == pair[2] {
			return ""
		}
		switch pair[3] {
		case pair[1]:
			unpack = "part,_,found:=strings.Cut(label," + sep + ")"
		case pair[2]:
			unpack = "_,part,found:=strings.Cut(label," + sep + ")"
		default:
			return ""
		}
		end = next
	case "split":
		op, args, next := setupNextMethod(expr, end)
		if op != "next" || args != "" {
			return ""
		}
		end = next
	default:
		return ""
	}
	op, arg, last := setupNextMethod(expr, end)
	if last != len(expr) {
		return ""
	}
	fallback := ""
	switch op {
	case "unwrap_or":
		fallback = b.labelValue(name, arg)
	case "unwrap_or_default":
		if arg == "" {
			fallback = `""`
		}
	case "unwrap":
		if method != "split" || arg != "" {
			return ""
		}
	default:
		return ""
	}
	if op != "unwrap" && fallback == "" {
		return ""
	}
	if method == "split" {
		// next() always returns a value for this split, even for an empty label.
		return "part,_,_:=strings.Cut(label," + sep + ");return part"
	}
	return unpack + ";if found{return part};return " + fallback
}
