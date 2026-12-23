// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/component.rs.

package urlpattern

import "strings"

// Component mirrors urlpattern::component::Component.
type Component struct {
	PatternString  string
	RegExp         *RegExp
	RegExpErr      error
	GroupNameList  []string
	Matcher        Matcher
	HasRegexpGroup bool
}

func compileComponent(input *string, encodingCallback func(string) (string, error), opts ParseOptions) (Component, error) {
	in := "*"
	if input != nil {
		in = *input
	}
	partList, err := parsePatternString(in, opts, encodingCallback)
	if err != nil {
		return Component{}, err
	}
	regexpStr, nameList := generateRegexpAndNameList(partList, opts)
	flags := "u"
	if opts.IgnoreCase {
		flags = "ui"
	}
	re, reErr := CompileRegExp(regexpStr, flags)
	patternStr := generatePatternString(partList, opts)
	matcher := generateMatcher(partList, opts, flags)
	hasReGroup := false
	for _, p := range partList {
		if p.Kind == PartRegexp {
			hasReGroup = true
			break
		}
	}
	return Component{
		PatternString:  patternStr,
		RegExp:         re,
		RegExpErr:      reErr,
		GroupNameList:  nameList,
		Matcher:        matcher,
		HasRegexpGroup: hasReGroup,
	}, nil
}

func (c Component) optionallyTransposeRegexError(doTranspose bool) (Component, error) {
	if doTranspose && c.RegExpErr != nil {
		return Component{}, c.RegExpErr
	}
	return c, nil
}

func (c Component) protocolComponentMatchesSpecialScheme() bool {
	for _, scheme := range []string{"ftp", "file", "http", "https", "ws", "wss"} {
		if _, ok := c.Matcher.Matches(scheme); ok {
			return true
		}
	}
	return false
}

func (c Component) createMatchResult(input string, execResult []*string) ComponentResult {
	groups := make(map[string]*string, len(c.GroupNameList))
	for i := 0; i < len(c.GroupNameList) && i < len(execResult); i++ {
		groups[c.GroupNameList[i]] = execResult[i]
	}
	return ComponentResult{
		Input:  input,
		Groups: groups,
	}
}

func generateRegexpAndNameList(partList []Part, opts ParseOptions) (string, []string) {
	var b strings.Builder
	b.WriteByte('^')
	var nameList []string
	for _, part := range partList {
		if part.Kind == PartFixedText {
			if part.Modifier == ModNone {
				b.WriteString(opts.EscapeRegexpString(part.Value))
			} else {
				b.WriteString("(?:")
				b.WriteString(opts.EscapeRegexpString(part.Value))
				b.WriteByte(')')
				b.WriteString(part.Modifier.String())
			}
			continue
		}
		nameList = append(nameList, part.Name)
		var regexpValue string
		switch part.Kind {
		case PartSegmentWildcard:
			regexpValue = opts.GenerateSegmentWildcardRegexp()
		case PartFullWildcard:
			regexpValue = FullWildcardRegexpValue
		default:
			regexpValue = part.Value
		}
		if part.Prefix == "" && part.Suffix == "" {
			if part.Modifier == ModNone || part.Modifier == ModOptional {
				b.WriteByte('(')
				b.WriteString(regexpValue)
				b.WriteByte(')')
				b.WriteString(part.Modifier.String())
			} else {
				b.WriteString("((?:")
				b.WriteString(regexpValue)
				b.WriteByte(')')
				b.WriteString(part.Modifier.String())
				b.WriteByte(')')
			}
			continue
		}
		if part.Modifier == ModNone || part.Modifier == ModOptional {
			b.WriteString("(?:")
			b.WriteString(opts.EscapeRegexpString(part.Prefix))
			b.WriteByte('(')
			b.WriteString(regexpValue)
			b.WriteByte(')')
			b.WriteString(opts.EscapeRegexpString(part.Suffix))
			b.WriteByte(')')
			b.WriteString(part.Modifier.String())
			continue
		}
		ep := opts.EscapeRegexpString(part.Prefix)
		es := opts.EscapeRegexpString(part.Suffix)
		b.WriteString("(?:")
		b.WriteString(ep)
		b.WriteString("((?:")
		b.WriteString(regexpValue)
		b.WriteString(")(?:")
		b.WriteString(es)
		b.WriteString(ep)
		b.WriteString("(?:")
		b.WriteString(regexpValue)
		b.WriteString("))*)")
		b.WriteString(es)
		b.WriteByte(')')
		if part.Modifier == ModZeroOrMore {
			b.WriteByte('?')
		}
	}
	b.WriteByte('$')
	return b.String(), nameList
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	var last rune
	for _, r := range s {
		last = r
	}
	return last
}

func generatePatternString(partList []Part, opts ParseOptions) string {
	var b strings.Builder
	for i, part := range partList {
		var prevPart, nextPart *Part
		if i > 0 {
			prevPart = &partList[i-1]
		}
		if i+1 < len(partList) {
			nextPart = &partList[i+1]
		}
		if part.Kind == PartFixedText {
			if part.Modifier == ModNone {
				b.WriteString(escapePatternString(part.Value))
			} else {
				b.WriteByte('{')
				b.WriteString(escapePatternString(part.Value))
				b.WriteByte('}')
				b.WriteString(part.Modifier.String())
			}
			continue
		}
		customName := !isASCIIDigit(part.Name[0])
		needsGrouping := part.Suffix != "" || (part.Prefix != "" && part.Prefix != opts.PrefixCodePoint)
		if !needsGrouping && customName && part.Kind == PartSegmentWildcard && part.Modifier == ModNone &&
			nextPart != nil && nextPart.Prefix == "" && nextPart.Suffix == "" {
			if nextPart.Kind == PartFixedText {
				needsGrouping = isValidNameCodepoint(firstRune(nextPart.Value), false)
			} else {
				needsGrouping = isASCIIDigit(nextPart.Name[0])
			}
		}
		if !needsGrouping && part.Prefix == "" && prevPart != nil &&
			prevPart.Kind == PartFixedText && prevPart.Value != "" &&
			string(lastRune(prevPart.Value)) == opts.PrefixCodePoint {
			needsGrouping = true
		}
		if needsGrouping {
			b.WriteByte('{')
		}
		b.WriteString(escapePatternString(part.Prefix))
		if customName {
			b.WriteByte(':')
			b.WriteString(part.Name)
		}
		switch part.Kind {
		case PartRegexp:
			b.WriteByte('(')
			b.WriteString(part.Value)
			b.WriteByte(')')
		case PartSegmentWildcard:
			if !customName {
				b.WriteByte('(')
				b.WriteString(opts.GenerateSegmentWildcardRegexp())
				b.WriteByte(')')
			}
		case PartFullWildcard:
			if !customName && (prevPart == nil || prevPart.Kind == PartFixedText || prevPart.Modifier != ModNone || needsGrouping || part.Prefix != "") {
				b.WriteByte('*')
			} else {
				b.WriteByte('(')
				b.WriteString(FullWildcardRegexpValue)
				b.WriteByte(')')
			}
		}
		if part.Kind == PartSegmentWildcard && customName && part.Suffix != "" && isValidNameCodepoint(firstRune(part.Suffix), false) {
			b.WriteByte('\\')
		}
		b.WriteString(escapePatternString(part.Suffix))
		if needsGrouping {
			b.WriteByte('}')
		}
		b.WriteString(part.Modifier.String())
	}
	return b.String()
}

func isLiteralPart(p Part) bool {
	return p.Kind == PartFixedText && p.Modifier == ModNone
}

func generateMatcher(partList []Part, opts ParseOptions, flags string) Matcher {
	prefix := ""
	if len(partList) > 0 && isLiteralPart(partList[0]) {
		prefix = partList[0].Value
		partList = partList[1:]
	}
	suffix := ""
	if len(partList) > 0 && isLiteralPart(partList[len(partList)-1]) {
		suffix = partList[len(partList)-1].Value
		partList = partList[:len(partList)-1]
	}
	if len(partList) == 0 {
		return Matcher{
			Kind:       MatcherLiteral,
			Literal:    prefix + suffix,
			IgnoreCase: opts.IgnoreCase,
		}
	}
	if len(partList) == 1 && partList[0].Kind == PartFullWildcard && partList[0].Modifier == ModNone {
		prefix += partList[0].Prefix
		if partList[0].Suffix != "" {
			suffix = partList[0].Suffix + suffix
		}
		return Matcher{
			Prefix:     prefix,
			Suffix:     suffix,
			Kind:       MatcherSingleCapture,
			AllowEmpty: true,
			IgnoreCase: opts.IgnoreCase,
		}
	}
	if len(partList) == 1 && partList[0].Kind == PartSegmentWildcard && partList[0].Modifier == ModNone {
		prefix += partList[0].Prefix
		if partList[0].Suffix != "" {
			suffix = partList[0].Suffix + suffix
		}
		return Matcher{
			Prefix:     prefix,
			Suffix:     suffix,
			Kind:       MatcherSingleCapture,
			HasFilter:  opts.HasDelimiter,
			Filter:     opts.DelimiterCodePoint,
			AllowEmpty: false,
			IgnoreCase: opts.IgnoreCase,
		}
	}
	reStr, _ := generateRegexpAndNameList(partList, opts)
	re, reErr := CompileRegExp(reStr, flags)
	return Matcher{
		Prefix:     prefix,
		Suffix:     suffix,
		Kind:       MatcherRegExp,
		RegExp:     re,
		RegExpErr:  reErr,
		IgnoreCase: opts.IgnoreCase,
	}
}
