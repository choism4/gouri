package urlpattern

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const fullWildcardRegexp = ".*"

type options struct {
	delimiter  string // one code point or ""
	prefix     string // one code point or ""
	ignoreCase bool
}

var (
	defaultOptions  = options{}
	hostnameOptions = options{delimiter: "."}
	pathnameOptions = options{delimiter: "/", prefix: "/"}
)

func escapeRegexpString(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '.', '+', '*', '?', '^', '$', '{', '}', '(', ')', '[', ']', '|', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (o options) segmentWildcardRegexp() string {
	if o.delimiter != "" {
		return "[^" + escapeRegexpString(o.delimiter) + "]+?"
	}
	return ".+?"
}

type partType int

const (
	partFixedText partType = iota
	partRegexp
	partSegmentWildcard
	partFullWildcard
)

type partModifier string

const (
	modNone       partModifier = ""
	modOptional   partModifier = "?"
	modZeroOrMore partModifier = "*"
	modOneOrMore  partModifier = "+"
)

type part struct {
	kind     partType
	value    string
	modifier partModifier
	name     string
	prefix   string
	suffix   string
}

type encodingCallback func(string) (string, error)

type patternParser struct {
	tokens          []token
	encode          encodingCallback
	segmentWildcard string
	parts           []part
	pendingFixed    string
	index           int
	nextNumericName int
}

func (p *patternParser) tryConsume(kind tokenType) *token {
	tok := p.tokens[p.index]
	if tok.kind != kind {
		return nil
	}
	p.index++
	return &tok
}

func (p *patternParser) tryConsumeRegexpOrWildcard(nameIsNone bool) *token {
	tok := p.tryConsume(tokRegexp)
	if nameIsNone && tok == nil {
		return p.tryConsume(tokAsterisk)
	}
	return tok
}

func (p *patternParser) tryConsumeModifier() *token {
	if tok := p.tryConsume(tokOtherModifier); tok != nil {
		return tok
	}
	return p.tryConsume(tokAsterisk)
}

func (p *patternParser) flushPendingFixed() error {
	if p.pendingFixed == "" {
		return nil
	}
	enc, err := p.encode(p.pendingFixed)
	if err != nil {
		return err
	}
	p.pendingFixed = ""
	p.parts = append(p.parts, part{kind: partFixedText, value: enc, modifier: modNone})
	return nil
}

func (p *patternParser) addPart(prefix string, name, regexpOrWildcard *token, suffix string, modifierTok *token) error {
	modifier := modNone
	if modifierTok != nil {
		modifier = partModifier(modifierTok.value)
	}
	if name == nil && regexpOrWildcard == nil && modifier == modNone {
		p.pendingFixed += prefix
		return nil
	}
	if err := p.flushPendingFixed(); err != nil {
		return err
	}
	if name == nil && regexpOrWildcard == nil {
		if prefix == "" {
			return nil
		}
		enc, err := p.encode(prefix)
		if err != nil {
			return err
		}
		p.parts = append(p.parts, part{kind: partFixedText, value: enc, modifier: modifier})
		return nil
	}
	var regexpValue string
	switch {
	case regexpOrWildcard == nil:
		regexpValue = p.segmentWildcard
	case regexpOrWildcard.kind == tokAsterisk:
		regexpValue = fullWildcardRegexp
	default:
		regexpValue = regexpOrWildcard.value
	}
	kind := partRegexp
	if regexpValue == p.segmentWildcard {
		kind, regexpValue = partSegmentWildcard, ""
	} else if regexpValue == fullWildcardRegexp {
		kind, regexpValue = partFullWildcard, ""
	}
	partName := ""
	if name != nil {
		partName = name.value
	} else if regexpOrWildcard != nil {
		partName = strconv.Itoa(p.nextNumericName)
		p.nextNumericName++
	}
	for _, existing := range p.parts {
		if existing.name == partName {
			return fmt.Errorf("parser error: duplicate name %q", partName)
		}
	}
	encPrefix, err := p.encode(prefix)
	if err != nil {
		return err
	}
	encSuffix, err := p.encode(suffix)
	if err != nil {
		return err
	}
	p.parts = append(p.parts, part{kind: kind, value: regexpValue, modifier: modifier, name: partName, prefix: encPrefix, suffix: encSuffix})
	return nil
}

func (p *patternParser) consumeText() string {
	var b strings.Builder
	for {
		tok := p.tryConsume(tokChar)
		if tok == nil {
			tok = p.tryConsume(tokEscapedChar)
		}
		if tok == nil {
			return b.String()
		}
		b.WriteString(tok.value)
	}
}

func (p *patternParser) consumeRequired(kind tokenType) error {
	if p.tryConsume(kind) == nil {
		return fmt.Errorf("parser error: unexpected token %q", p.tokens[p.index].value)
	}
	return nil
}

func parsePatternString(input string, o options, encode encodingCallback) ([]part, error) {
	tokens, err := tokenize(input, policyStrict)
	if err != nil {
		return nil, err
	}
	p := &patternParser{tokens: tokens, encode: encode, segmentWildcard: o.segmentWildcardRegexp()}
	for p.index < len(p.tokens) {
		charTok := p.tryConsume(tokChar)
		nameTok := p.tryConsume(tokName)
		rw := p.tryConsumeRegexpOrWildcard(nameTok == nil)
		if nameTok != nil || rw != nil {
			prefix := ""
			if charTok != nil {
				prefix = charTok.value
			}
			if prefix != "" && prefix != o.prefix {
				p.pendingFixed += prefix
				prefix = ""
			}
			if err := p.flushPendingFixed(); err != nil {
				return nil, err
			}
			if err := p.addPart(prefix, nameTok, rw, "", p.tryConsumeModifier()); err != nil {
				return nil, err
			}
			continue
		}
		fixed := charTok
		if fixed == nil {
			fixed = p.tryConsume(tokEscapedChar)
		}
		if fixed != nil {
			p.pendingFixed += fixed.value
			continue
		}
		if p.tryConsume(tokOpen) != nil {
			prefix := p.consumeText()
			nameTok = p.tryConsume(tokName)
			rw = p.tryConsumeRegexpOrWildcard(nameTok == nil)
			suffix := p.consumeText()
			if err := p.consumeRequired(tokClose); err != nil {
				return nil, err
			}
			if err := p.addPart(prefix, nameTok, rw, suffix, p.tryConsumeModifier()); err != nil {
				return nil, err
			}
			continue
		}
		if err := p.flushPendingFixed(); err != nil {
			return nil, err
		}
		if err := p.consumeRequired(tokEnd); err != nil {
			return nil, err
		}
	}
	return p.parts, nil
}

func generateRegexp(parts []part, o options) string {
	var b strings.Builder
	b.WriteString("^")
	for _, pt := range parts {
		if pt.kind == partFixedText {
			if pt.modifier == modNone {
				b.WriteString(escapeRegexpString(pt.value))
			} else {
				fmt.Fprintf(&b, "(?:%s)%s", escapeRegexpString(pt.value), pt.modifier)
			}
			continue
		}
		var value string
		switch pt.kind {
		case partSegmentWildcard:
			value = o.segmentWildcardRegexp()
		case partFullWildcard:
			value = fullWildcardRegexp
		default:
			value = pt.value
		}
		if pt.prefix == "" && pt.suffix == "" {
			if pt.modifier == modNone || pt.modifier == modOptional {
				fmt.Fprintf(&b, "(%s)%s", value, pt.modifier)
			} else {
				fmt.Fprintf(&b, "((?:%s)%s)", value, pt.modifier)
			}
			continue
		}
		pre, suf := escapeRegexpString(pt.prefix), escapeRegexpString(pt.suffix)
		if pt.modifier == modNone || pt.modifier == modOptional {
			fmt.Fprintf(&b, "(?:%s(%s)%s)%s", pre, value, suf, pt.modifier)
			continue
		}
		lazy := ""
		if pt.modifier == modZeroOrMore {
			lazy = "?"
		}
		fmt.Fprintf(&b, "(?:%s((?:%s)(?:%s%s(?:%s))*)%s)%s", pre, value, suf, pre, value, suf, lazy)
	}
	b.WriteString("$")
	return b.String()
}

// component is one compiled URL component (protocol, hostname, ...).
type component struct {
	re *regexp.Regexp
}

func compileComponent(input *string, encode encodingCallback, o options) (*component, error) {
	pattern := "*"
	if input != nil {
		pattern = *input
	}
	parts, err := parsePatternString(pattern, o, encode)
	if err != nil {
		return nil, err
	}
	src := generateRegexp(parts, o)
	if o.ignoreCase {
		src = "(?i)" + src
	}
	// Like the Rust regex crate the crate compiles with, Go's "." matches any
	// code point except a newline.
	re, err := regexp.Compile(src)
	if err != nil {
		return nil, fmt.Errorf("regexp error: %v", err)
	}
	return &component{re: re}, nil
}

func (c *component) matches(s string) bool {
	return c.re.MatchString(s)
}

var specialSchemes = []string{"ftp", "file", "http", "https", "ws", "wss"}

func (c *component) matchesSpecialScheme() bool {
	for _, s := range specialSchemes {
		if c.matches(s) {
			return true
		}
	}
	return false
}
