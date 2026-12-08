package urlpattern

// init holds the components of a constructor string; nil means "not given".
type patternInit struct {
	protocol, username, password, hostname, port, pathname, search, hash *string
}

type ctorState int

const (
	stInit ctorState = iota
	stProtocol
	stAuthority
	stUsername
	stPassword
	stHostname
	stPort
	stPathname
	stSearch
	stHash
	stDone
)

type ctorParser struct {
	input                  string
	tokens                 []token
	result                 patternInit
	componentStart         int
	tokenIndex             int
	tokenIncrement         int
	groupDepth             int
	ipv6BracketDepth       int
	protocolMatchesSpecial bool
	state                  ctorState
}

func strp(s string) *string { return &s }

func (p *ctorParser) rewind() {
	p.tokenIndex = p.componentStart
	p.tokenIncrement = 0
}

func (p *ctorParser) safeToken(i int) token {
	if i < len(p.tokens) {
		return p.tokens[i]
	}
	return p.tokens[len(p.tokens)-1]
}

func (p *ctorParser) isNonSpecialPatternChar(i int, value string) bool {
	t := p.safeToken(i)
	if t.value != value {
		return false
	}
	return t.kind == tokChar || t.kind == tokEscapedChar || t.kind == tokInvalidChar
}

func (p *ctorParser) isHashPrefix() bool     { return p.isNonSpecialPatternChar(p.tokenIndex, "#") }
func (p *ctorParser) isProtocolSuffix() bool { return p.isNonSpecialPatternChar(p.tokenIndex, ":") }
func (p *ctorParser) isPasswordPrefix() bool { return p.isNonSpecialPatternChar(p.tokenIndex, ":") }
func (p *ctorParser) isPortPrefix() bool     { return p.isNonSpecialPatternChar(p.tokenIndex, ":") }
func (p *ctorParser) isPathnameStart() bool  { return p.isNonSpecialPatternChar(p.tokenIndex, "/") }
func (p *ctorParser) isIdentityTerminator() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "@")
}
func (p *ctorParser) isIPv6Open() bool  { return p.isNonSpecialPatternChar(p.tokenIndex, "[") }
func (p *ctorParser) isIPv6Close() bool { return p.isNonSpecialPatternChar(p.tokenIndex, "]") }

func (p *ctorParser) isSearchPrefix() bool {
	if p.isNonSpecialPatternChar(p.tokenIndex, "?") {
		return true
	}
	if p.tokens[p.tokenIndex].value != "?" {
		return false
	}
	if p.tokenIndex == 0 {
		return true
	}
	prev := p.safeToken(p.tokenIndex - 1)
	return !(prev.kind == tokName || prev.kind == tokRegexp || prev.kind == tokClose || prev.kind == tokAsterisk)
}

func (p *ctorParser) makeComponentString() string {
	tok := p.tokens[p.tokenIndex]
	start := p.safeToken(p.componentStart).index
	return p.input[start:tok.index]
}

func (p *ctorParser) changeState(next ctorState, skip int) {
	switch p.state {
	case stProtocol:
		p.result.protocol = strp(p.makeComponentString())
	case stUsername:
		p.result.username = strp(p.makeComponentString())
	case stPassword:
		p.result.password = strp(p.makeComponentString())
	case stHostname:
		p.result.hostname = strp(p.makeComponentString())
	case stPort:
		p.result.port = strp(p.makeComponentString())
	case stPathname:
		p.result.pathname = strp(p.makeComponentString())
	case stSearch:
		p.result.search = strp(p.makeComponentString())
	case stHash:
		p.result.hash = strp(p.makeComponentString())
	}
	if p.state != stInit && next != stDone {
		if (p.state == stProtocol || p.state == stAuthority || p.state == stUsername || p.state == stPassword) &&
			(next == stPort || next == stPathname || next == stSearch || next == stHash) && p.result.hostname == nil {
			p.result.hostname = strp("")
		}
		if (p.state == stProtocol || p.state == stAuthority || p.state == stUsername || p.state == stPassword || p.state == stHostname || p.state == stPort) &&
			(next == stSearch || next == stHash) && p.result.pathname == nil {
			if p.protocolMatchesSpecial {
				p.result.pathname = strp("/")
			} else {
				p.result.pathname = strp("")
			}
		}
		if (p.state == stProtocol || p.state == stAuthority || p.state == stUsername || p.state == stPassword || p.state == stHostname || p.state == stPort || p.state == stPathname) &&
			next == stHash && p.result.search == nil {
			p.result.search = strp("")
		}
	}
	p.state = next
	p.tokenIndex += skip
	p.componentStart = p.tokenIndex
	p.tokenIncrement = 0
}

func (p *ctorParser) rewindAndSetState(s ctorState) {
	p.rewind()
	p.state = s
}

func (p *ctorParser) computeProtocolMatchesSpecialScheme() error {
	s := p.makeComponentString()
	c, err := compileComponent(&s, canonicalizeProtocol, defaultOptions)
	if err != nil {
		return err
	}
	if c.matchesSpecialScheme() {
		p.protocolMatchesSpecial = true
	}
	return nil
}

func (p *ctorParser) nextIsAuthoritySlashes() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex+1, "/") && p.isNonSpecialPatternChar(p.tokenIndex+2, "/")
}

func parseConstructorString(input string) (patternInit, error) {
	tokens, err := tokenize(input, policyLenient)
	if err != nil {
		return patternInit{}, err
	}
	p := &ctorParser{input: input, tokens: tokens, tokenIncrement: 1}
	for p.tokenIndex < len(p.tokens) {
		p.tokenIncrement = 1
		if p.tokens[p.tokenIndex].kind == tokEnd {
			if p.state == stInit {
				p.rewind()
				if p.isHashPrefix() {
					p.changeState(stHash, 1)
				} else if p.isSearchPrefix() {
					p.changeState(stSearch, 1)
				} else {
					p.changeState(stPathname, 0)
				}
				p.tokenIndex += p.tokenIncrement
				continue
			}
			if p.state == stAuthority {
				p.rewindAndSetState(stHostname)
				p.tokenIndex += p.tokenIncrement
				continue
			}
			p.changeState(stDone, 0)
			break
		}
		if p.tokens[p.tokenIndex].kind == tokOpen {
			p.groupDepth++
			p.tokenIndex += p.tokenIncrement
			continue
		}
		if p.groupDepth > 0 {
			if p.tokens[p.tokenIndex].kind == tokClose {
				p.groupDepth--
			} else {
				p.tokenIndex += p.tokenIncrement
				continue
			}
		}
		switch p.state {
		case stInit:
			if p.isProtocolSuffix() {
				p.rewindAndSetState(stProtocol)
			}
		case stProtocol:
			if p.isProtocolSuffix() {
				if err := p.computeProtocolMatchesSpecialScheme(); err != nil {
					return patternInit{}, err
				}
				next, skip := stPathname, 1
				if p.nextIsAuthoritySlashes() {
					next, skip = stAuthority, 3
				} else if p.protocolMatchesSpecial {
					next = stAuthority
				}
				p.changeState(next, skip)
			}
		case stAuthority:
			if p.isIdentityTerminator() {
				p.rewindAndSetState(stUsername)
			} else if p.isPathnameStart() || p.isSearchPrefix() || p.isHashPrefix() {
				p.rewindAndSetState(stHostname)
			}
		case stUsername:
			if p.isPasswordPrefix() {
				p.changeState(stPassword, 1)
			} else if p.isIdentityTerminator() {
				p.changeState(stHostname, 1)
			}
		case stPassword:
			if p.isIdentityTerminator() {
				p.changeState(stHostname, 1)
			}
		case stHostname:
			switch {
			case p.isIPv6Open():
				p.ipv6BracketDepth++
			case p.isIPv6Close():
				p.ipv6BracketDepth--
			case p.isPortPrefix() && p.ipv6BracketDepth == 0:
				p.changeState(stPort, 1)
			case p.isPathnameStart():
				p.changeState(stPathname, 0)
			case p.isSearchPrefix():
				p.changeState(stSearch, 1)
			case p.isHashPrefix():
				p.changeState(stHash, 1)
			}
		case stPort:
			switch {
			case p.isPathnameStart():
				p.changeState(stPathname, 0)
			case p.isSearchPrefix():
				p.changeState(stSearch, 1)
			case p.isHashPrefix():
				p.changeState(stHash, 1)
			}
		case stPathname:
			if p.isSearchPrefix() {
				p.changeState(stSearch, 1)
			} else if p.isHashPrefix() {
				p.changeState(stHash, 1)
			}
		case stSearch:
			if p.isHashPrefix() {
				p.changeState(stHash, 1)
			}
		}
		p.tokenIndex += p.tokenIncrement
	}
	if p.result.hostname != nil && p.result.port == nil {
		p.result.port = strp("")
	}
	return p.result, nil
}
