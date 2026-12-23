// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/parser.rs.

package urlpattern

import "strings"

const FullWildcardRegexpValue = ".*"

// RegexSyntax mirrors urlpattern::RegexSyntax.
type RegexSyntax uint8

const (
	RegexSyntaxRust RegexSyntax = iota
	RegexSyntaxEcmaScript
)

// ParseOptions mirrors urlpattern::parser::Options.
type ParseOptions struct {
	HasDelimiter       bool
	DelimiterCodePoint rune
	PrefixCodePoint    string
	RegexSyntax        RegexSyntax
	IgnoreCase         bool
}

func DefaultParseOptions() ParseOptions {
	return ParseOptions{}
}

func HostnameParseOptions() ParseOptions {
	return ParseOptions{HasDelimiter: true, DelimiterCodePoint: '.'}
}

func PathnameParseOptions() ParseOptions {
	return ParseOptions{HasDelimiter: true, DelimiterCodePoint: '/', PrefixCodePoint: "/"}
}

func (o ParseOptions) EscapeRegexpString(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	for _, c := range input {
		switch c {
		case '.', '+', '*', '?', '^', '$', '{', '}', '(', ')', '[', ']', '|', '\\':
			b.WriteByte('\\')
		case '/':
			if o.RegexSyntax == RegexSyntaxEcmaScript {
				b.WriteByte('\\')
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}

func (o ParseOptions) GenerateSegmentWildcardRegexp() string {
	if o.HasDelimiter {
		return "[^" + o.EscapeRegexpString(string(o.DelimiterCodePoint)) + "]+?"
	}
	return ".+?"
}

// PartType mirrors urlpattern::parser::PartType.
type PartType uint8

const (
	PartFixedText PartType = iota
	PartRegexp
	PartSegmentWildcard
	PartFullWildcard
)

// PartModifier mirrors urlpattern::parser::PartModifier.
type PartModifier uint8

const (
	ModNone PartModifier = iota
	ModOptional
	ModZeroOrMore
	ModOneOrMore
)

func (m PartModifier) String() string {
	switch m {
	case ModOptional:
		return "?"
	case ModZeroOrMore:
		return "*"
	case ModOneOrMore:
		return "+"
	default:
		return ""
	}
}

// Part mirrors urlpattern::parser::Part.
type Part struct {
	Kind     PartType
	Value    string
	Modifier PartModifier
	Name     string
	Prefix   string
	Suffix   string
}

type patternParser struct {
	tokenList             []Token
	encodingCallback      func(string) (string, error)
	segmentWildcardRegexp string
	partList              []Part
	pendingFixedValue     string
	index                 int
	nextNumericName       int
}

func (p *patternParser) tryConsumeToken(kind TokenType) (Token, bool) {
	tok := p.tokenList[p.index]
	if tok.Kind != kind {
		return Token{}, false
	}
	p.index++
	return tok, true
}

func (p *patternParser) tryConsumeRegexpOrWildcard(nameIsNone bool) (Token, bool) {
	tok, ok := p.tryConsumeToken(TokenRegexp)
	if nameIsNone && !ok {
		return p.tryConsumeToken(TokenAsterisk)
	}
	return tok, ok
}

func (p *patternParser) tryConsumeModifier() (Token, bool) {
	if tok, ok := p.tryConsumeToken(TokenOtherModifier); ok {
		return tok, true
	}
	return p.tryConsumeToken(TokenAsterisk)
}

func (p *patternParser) maybeAddPartFromPendingFixed() error {
	if p.pendingFixedValue == "" {
		return nil
	}
	enc, err := p.encodingCallback(p.pendingFixedValue)
	if err != nil {
		return err
	}
	p.pendingFixedValue = ""
	p.partList = append(p.partList, Part{
		Kind:     PartFixedText,
		Value:    enc,
		Modifier: ModNone,
	})
	return nil
}

func (p *patternParser) isDuplicateName(name string) bool {
	for _, part := range p.partList {
		if part.Name == name {
			return true
		}
	}
	return false
}

func (p *patternParser) addPart(prefix string, nameTok *Token, rwTok *Token, suffix string, modTok *Token) error {
	mod := ModNone
	if modTok != nil {
		switch modTok.Value {
		case "?":
			mod = ModOptional
		case "*":
			mod = ModZeroOrMore
		case "+":
			mod = ModOneOrMore
		}
	}
	if nameTok == nil && rwTok == nil && mod == ModNone {
		p.pendingFixedValue += prefix
		return nil
	}
	if err := p.maybeAddPartFromPendingFixed(); err != nil {
		return err
	}
	if nameTok == nil && rwTok == nil {
		if prefix == "" {
			return nil
		}
		enc, err := p.encodingCallback(prefix)
		if err != nil {
			return err
		}
		p.partList = append(p.partList, Part{
			Kind:     PartFixedText,
			Value:    enc,
			Modifier: mod,
		})
		return nil
	}

	var regexpValue string
	if rwTok == nil {
		regexpValue = p.segmentWildcardRegexp
	} else if rwTok.Kind == TokenAsterisk {
		regexpValue = FullWildcardRegexpValue
	} else {
		regexpValue = rwTok.Value
	}

	kind := PartRegexp
	if regexpValue == p.segmentWildcardRegexp {
		kind = PartSegmentWildcard
		regexpValue = ""
	} else if regexpValue == FullWildcardRegexpValue {
		kind = PartFullWildcard
		regexpValue = ""
	}

	name := ""
	if nameTok != nil {
		name = nameTok.Value
	} else if rwTok != nil {
		name = itoa(p.nextNumericName)
		p.nextNumericName++
	}
	if p.isDuplicateName(name) {
		return errParserDuplicateName(name)
	}
	encPrefix, err := p.encodingCallback(prefix)
	if err != nil {
		return err
	}
	encSuffix, err := p.encodingCallback(suffix)
	if err != nil {
		return err
	}
	p.partList = append(p.partList, Part{
		Kind:     kind,
		Value:    regexpValue,
		Modifier: mod,
		Name:     name,
		Prefix:   encPrefix,
		Suffix:   encSuffix,
	})
	return nil
}

func (p *patternParser) consumeText() string {
	var b strings.Builder
	for {
		tok, ok := p.tryConsumeToken(TokenChar)
		if !ok {
			tok, ok = p.tryConsumeToken(TokenEscapedChar)
		}
		if !ok {
			break
		}
		b.WriteString(tok.Value)
	}
	return b.String()
}

func (p *patternParser) consumeRequired(kind TokenType) (Token, error) {
	tok, ok := p.tryConsumeToken(kind)
	if !ok {
		cur := p.tokenList[p.index]
		return Token{}, errParserExpected(kind, cur.Kind, cur.Value)
	}
	return tok, nil
}

func parsePatternString(input string, opts ParseOptions, encodingCallback func(string) (string, error)) ([]Part, error) {
	tokens, err := tokenize(input, PolicyStrict)
	if err != nil {
		return nil, err
	}
	p := patternParser{
		tokenList:             tokens,
		encodingCallback:      encodingCallback,
		segmentWildcardRegexp: opts.GenerateSegmentWildcardRegexp(),
	}
	for p.index < len(p.tokenList) {
		charTok, hasChar := p.tryConsumeToken(TokenChar)
		nameTok, hasName := p.tryConsumeToken(TokenName)
		rwTok, hasRW := p.tryConsumeRegexpOrWildcard(!hasName)
		if hasName || hasRW {
			prefix := ""
			if hasChar {
				prefix = charTok.Value
			}
			if prefix != "" && prefix != opts.PrefixCodePoint {
				p.pendingFixedValue += prefix
				prefix = ""
			}
			if err := p.maybeAddPartFromPendingFixed(); err != nil {
				return nil, err
			}
			modTok, hasMod := p.tryConsumeModifier()
			var np, rp, mp *Token
			if hasName {
				nt := nameTok
				np = &nt
			}
			if hasRW {
				rt := rwTok
				rp = &rt
			}
			if hasMod {
				mt := modTok
				mp = &mt
			}
			if err := p.addPart(prefix, np, rp, "", mp); err != nil {
				return nil, err
			}
			continue
		}
		fixedTok, hasFixed := charTok, hasChar
		if !hasFixed {
			fixedTok, hasFixed = p.tryConsumeToken(TokenEscapedChar)
		}
		if hasFixed {
			p.pendingFixedValue += fixedTok.Value
			continue
		}
		if _, hasOpen := p.tryConsumeToken(TokenOpen); hasOpen {
			prefix := p.consumeText()
			nameTok, hasName = p.tryConsumeToken(TokenName)
			rwTok, hasRW = p.tryConsumeRegexpOrWildcard(!hasName)
			suffix := p.consumeText()
			if _, err := p.consumeRequired(TokenClose); err != nil {
				return nil, err
			}
			modTok, hasMod := p.tryConsumeModifier()
			var np, rp, mp *Token
			if hasName {
				nt := nameTok
				np = &nt
			}
			if hasRW {
				rt := rwTok
				rp = &rt
			}
			if hasMod {
				mt := modTok
				mp = &mt
			}
			if err := p.addPart(prefix, np, rp, suffix, mp); err != nil {
				return nil, err
			}
			continue
		}
		if err := p.maybeAddPartFromPendingFixed(); err != nil {
			return nil, err
		}
		if _, err := p.consumeRequired(TokenEnd); err != nil {
			return nil, err
		}
	}
	return p.partList, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
