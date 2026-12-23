package main

import "strings"

// Local macro_rules! macros that define functions are expanded at each call, so
// every generated method and command is an entry of its own. This is a small
// macro-by-example matcher: it knows the fragments and repetitions, not hygiene.

type macroRule struct{ pattern, body []token }

// macroRules reads the rules of every macro_rules! in t. A name defined twice in
// one file keeps the last definition.
func macroRules(t []token) map[string][]macroRule {
	out := map[string][]macroRule{}
	for i := 0; i+3 < len(t); i++ {
		if t[i].text != "macro_rules" || t[i+1].text != "!" || t[i+3].match < i {
			continue
		}
		var rules []macroRule
		for j, end := i+4, t[i+3].match; j+2 < end; {
			if t[j].match < j {
				break
			}
			a := t[j].match + 2 // the body, after =>
			if a >= end || t[a-1].text != "=>" || t[a].match < a {
				break
			}
			rules = append(rules, macroRule{t[j+1 : t[j].match], t[a+1 : t[a].match]})
			j = t[a].match + 1
			if j < end && t[j].text == ";" {
				j++
			}
		}
		out[t[i+2].text] = rules
	}
	return out
}

// definesFn reports whether a rule body declares a function.
func definesFn(rules []macroRule) bool {
	for _, r := range rules {
		for i := 0; i+1 < len(r.body); i++ {
			if r.body[i].kind == tIdent && r.body[i].text == "fn" && (r.body[i+1].text == "$" || r.body[i+1].kind == tIdent) {
				return true
			}
		}
	}
	return false
}

// binding is what a macro variable matched: tokens, or one binding per repetition.
type binding struct {
	tokens []token
	reps   []map[string]binding
}

func expandMacro(rules []macroRule, args []token) ([]token, bool) {
	for _, r := range rules {
		b := map[string]binding{}
		if rest, ok := matchMacro(r.pattern, args, b); ok && len(rest) == 0 {
			return substitute(r.body, b), true
		}
	}
	return nil, false
}

// groupLen is the number of tokens of the token tree at t[0].
func groupLen(t []token) int {
	d := 0
	for i, k := range t {
		if k.kind == tPunct {
			switch k.text {
			case "(", "[", "{":
				d++
			case ")", "]", "}":
				d--
			}
		}
		if d == 0 {
			return i + 1
		}
	}
	return len(t)
}

// matchMacro matches p at the start of in and returns what is left.
func matchMacro(p, in []token, b map[string]binding) ([]token, bool) {
	for len(p) > 0 {
		if p[0].text != "$" || len(p) < 2 {
			if len(in) == 0 || in[0].text != p[0].text {
				return nil, false
			}
			p, in = p[1:], in[1:]
			continue
		}
		if p[1].text == "(" {
			n := groupLen(p[1:])
			inner := p[2:n]
			p = p[1+n:]
			sep := ""
			if len(p) > 0 && p[0].text != "*" && p[0].text != "+" && p[0].text != "?" {
				sep, p = p[0].text, p[1:]
			}
			if len(p) > 0 {
				p = p[1:]
			}
			var reps []map[string]binding
			for len(in) > 0 {
				one := map[string]binding{}
				rest := in
				if len(reps) > 0 && sep != "" {
					if in[0].text != sep {
						break
					}
					rest = in[1:]
				}
				next, ok := matchMacro(inner, rest, one)
				if !ok || len(next) == len(in) {
					break
				}
				reps, in = append(reps, one), next
			}
			for _, name := range macroVars(inner) {
				b[name] = binding{reps: reps}
			}
			continue
		}
		// $name:fragment
		name, frag := p[1].text, ""
		if len(p) >= 4 && p[2].text == ":" {
			frag = p[3].text
			p = p[4:]
		} else {
			p = p[2:]
		}
		n := fragmentLen(frag, in)
		if n < 0 {
			return nil, false
		}
		b[name] = binding{tokens: in[:n]}
		in = in[n:]
	}
	return in, true
}

func fragmentLen(frag string, in []token) int {
	switch frag {
	case "vis":
		if len(in) > 0 && in[0].text == "pub" {
			if len(in) > 1 && in[1].text == "(" {
				return 1 + groupLen(in[1:])
			}
			return 1
		}
		return 0
	case "ident", "lifetime", "literal", "tt", "block":
		if len(in) == 0 || (frag == "ident" && in[0].kind != tIdent) {
			return -1
		}
		return groupLen(in)
	}
	// ty, expr, path, pat... cannot contain a separator outside brackets.
	angle, start := 0, 0
	if frag == "expr" && len(in) > 0 && in[0].text == "|" { // closure parameters
		for start = 1; start < len(in) && in[start].text != "|"; start++ {
		}
	}
	for i := start; i < len(in); {
		switch in[i].text {
		case ",", ";", "=>", "=":
			if angle == 0 {
				if i == 0 {
					return -1
				}
				return i
			}
		case ")", "]", "}": // the end of the enclosing group
			if i == 0 {
				return -1
			}
			return i
		case "<":
			angle++
		case ">":
			angle--
		}
		i += groupLen(in[i:])
	}
	if len(in) == 0 {
		return -1
	}
	return len(in)
}

func macroVars(p []token) []string {
	var out []string
	for i := 0; i+1 < len(p); i++ {
		if p[i].text == "$" && p[i+1].kind == tIdent {
			out = append(out, p[i+1].text)
		}
	}
	return out
}

func substitute(body []token, b map[string]binding) []token {
	var out []token
	for i := 0; i < len(body); i++ {
		if body[i].text != "$" || i+1 >= len(body) {
			out = append(out, body[i])
			continue
		}
		if body[i+1].text != "(" {
			if v, ok := b[body[i+1].text]; ok {
				out = append(out, v.tokens...)
			} else {
				out = append(out, body[i+1]) // $crate
			}
			i++
			continue
		}
		n := groupLen(body[i+1:])
		inner := body[i+2 : i+n]
		i += n + 1
		sep := ""
		if i < len(body) && body[i].text != "*" && body[i].text != "+" && body[i].text != "?" {
			sep = body[i].text
			i++
		}
		var reps []map[string]binding
		for _, name := range macroVars(inner) {
			if v, ok := b[name]; ok && v.reps != nil {
				reps = v.reps
				break
			}
		}
		for k, one := range reps {
			env := map[string]binding{}
			for name, v := range b {
				env[name] = v
			}
			for name, v := range one {
				env[name] = v
			}
			if k > 0 && sep != "" {
				out = append(out, token{kind: tPunct, text: sep, match: -1})
			}
			out = append(out, substitute(inner, env)...)
		}
	}
	return out
}

// relex gives an expansion its own token list with match indexes. All tokens get
// the line of the call.
func relex(t []token, line int) []token {
	var sb strings.Builder
	for _, k := range t {
		sb.WriteString(k.text)
		sb.WriteByte(' ')
	}
	out := lexRust(sb.String())
	for i := range out {
		out[i].line = line
	}
	return out
}
