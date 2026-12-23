// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/constructor_parser.rs.

package urlpattern

type ctorState uint8

const (
	csInit ctorState = iota
	csProtocol
	csAuthority
	csUsername
	csPassword
	csHostname
	csPort
	csPathname
	csSearch
	csHash
	csDone
)

type constructorStringParser struct {
	input                         string
	tokenList                     []Token
	result                        Init
	componentStart                int
	tokenIndex                    int
	tokenIncrement                int
	groupDepth                    int
	hostnameIPv6BracketDepth      int
	protocolMatchesSpecialScheme  bool
	state                         ctorState
}

func (p *constructorStringParser) rewind() {
	p.tokenIndex = p.componentStart
	p.tokenIncrement = 0
}

func (p *constructorStringParser) getSafeToken(index int) Token {
	if index < len(p.tokenList) {
		return p.tokenList[index]
	}
	return p.tokenList[len(p.tokenList)-1]
}

func (p *constructorStringParser) isNonSpecialPatternChar(index int, value string) bool {
	tok := p.getSafeToken(index)
	if tok.Value != value {
		return false
	}
	return tok.Kind == TokenChar || tok.Kind == TokenEscapedChar || tok.Kind == TokenInvalidChar
}

func (p *constructorStringParser) isHashPrefix() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "#")
}

func (p *constructorStringParser) isProtocolSuffix() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, ":")
}

func (p *constructorStringParser) isSearchPrefix() bool {
	if p.isNonSpecialPatternChar(p.tokenIndex, "?") {
		return true
	}
	if p.tokenList[p.tokenIndex].Value != "?" {
		return false
	}
	if p.tokenIndex == 0 {
		return true
	}
	prev := p.getSafeToken(p.tokenIndex - 1)
	switch prev.Kind {
	case TokenName, TokenRegexp, TokenClose, TokenAsterisk:
		return false
	default:
		return true
	}
}

func (p *constructorStringParser) isPasswordPrefix() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, ":")
}

func (p *constructorStringParser) isPortPrefix() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, ":")
}

func (p *constructorStringParser) isPathnameStart() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "/")
}

func (p *constructorStringParser) isIdentityTerminator() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "@")
}

func (p *constructorStringParser) isGroupOpen() bool {
	return p.tokenList[p.tokenIndex].Kind == TokenOpen
}

func (p *constructorStringParser) isGroupClose() bool {
	return p.tokenList[p.tokenIndex].Kind == TokenClose
}

func (p *constructorStringParser) nextIsAuthoritySlashes() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex+1, "/") && p.isNonSpecialPatternChar(p.tokenIndex+2, "/")
}

func (p *constructorStringParser) isIPv6Open() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "[")
}

func (p *constructorStringParser) isIPv6Close() bool {
	return p.isNonSpecialPatternChar(p.tokenIndex, "]")
}

func (p *constructorStringParser) makeComponentString() string {
	tok := p.tokenList[p.tokenIndex]
	startIdx := p.getSafeToken(p.componentStart).Index
	return p.input[startIdx:tok.Index]
}

func strPtr(s string) *string { return &s }

func (p *constructorStringParser) changeState(newState ctorState, skip int) {
	switch p.state {
	case csProtocol:
		p.result.Protocol = strPtr(p.makeComponentString())
	case csUsername:
		p.result.Username = strPtr(p.makeComponentString())
	case csPassword:
		p.result.Password = strPtr(p.makeComponentString())
	case csHostname:
		p.result.Hostname = strPtr(p.makeComponentString())
	case csPort:
		p.result.Port = strPtr(p.makeComponentString())
	case csPathname:
		p.result.Pathname = strPtr(p.makeComponentString())
	case csSearch:
		p.result.Search = strPtr(p.makeComponentString())
	case csHash:
		p.result.Hash = strPtr(p.makeComponentString())
	}

	if p.state != csInit && newState != csDone {
		if (p.state == csProtocol || p.state == csAuthority || p.state == csUsername || p.state == csPassword) &&
			(newState == csPort || newState == csPathname || newState == csSearch || newState == csHash) &&
			p.result.Hostname == nil {
			p.result.Hostname = strPtr("")
		}
		if (p.state == csProtocol || p.state == csAuthority || p.state == csUsername || p.state == csPassword || p.state == csHostname || p.state == csPort) &&
			(newState == csSearch || newState == csHash) &&
			p.result.Pathname == nil {
			if p.protocolMatchesSpecialScheme {
				p.result.Pathname = strPtr("/")
			} else {
				p.result.Pathname = strPtr("")
			}
		}
		if (p.state == csProtocol || p.state == csAuthority || p.state == csUsername || p.state == csPassword || p.state == csHostname || p.state == csPort || p.state == csPathname) &&
			newState == csHash && p.result.Search == nil {
			p.result.Search = strPtr("")
		}
	}

	p.state = newState
	p.tokenIndex += skip
	p.componentStart = p.tokenIndex
	p.tokenIncrement = 0
}

func (p *constructorStringParser) rewindAndSetState(state ctorState) {
	p.rewind()
	p.state = state
}

func (p *constructorStringParser) computeProtocolMatchesSpecialScheme() error {
	protoStr := p.makeComponentString()
	comp, err := compileComponent(&protoStr, canonicalizeProtocol, DefaultParseOptions())
	if err != nil {
		return err
	}
	if comp.protocolComponentMatchesSpecialScheme() {
		p.protocolMatchesSpecialScheme = true
	}
	return nil
}

func parseConstructorString(input string) (Init, error) {
	tokenList, err := tokenize(input, PolicyLenient)
	if err != nil {
		return Init{}, err
	}
	p := constructorStringParser{
		input:          input,
		tokenList:      tokenList,
		tokenIncrement: 1,
		state:          csInit,
	}
	for p.tokenIndex < len(p.tokenList) {
		p.tokenIncrement = 1
		if p.tokenList[p.tokenIndex].Kind == TokenEnd {
			if p.state == csInit {
				p.rewind()
				if p.isHashPrefix() {
					p.changeState(csHash, 1)
				} else if p.isSearchPrefix() {
					p.changeState(csSearch, 1)
				} else {
					p.changeState(csPathname, 0)
				}
				p.tokenIndex += p.tokenIncrement
				continue
			}
			if p.state == csAuthority {
				p.rewindAndSetState(csHostname)
				p.tokenIndex += p.tokenIncrement
				continue
			}
			p.changeState(csDone, 0)
			break
		}
		if p.isGroupOpen() {
			p.groupDepth++
			p.tokenIndex += p.tokenIncrement
			continue
		}
		if p.groupDepth > 0 {
			if p.isGroupClose() {
				p.groupDepth--
			} else {
				p.tokenIndex += p.tokenIncrement
				continue
			}
		}
		switch p.state {
		case csInit:
			if p.isProtocolSuffix() {
				p.rewindAndSetState(csProtocol)
			}
		case csProtocol:
			if p.isProtocolSuffix() {
				if err := p.computeProtocolMatchesSpecialScheme(); err != nil {
					return Init{}, err
				}
				nextState := csPathname
				skip := 1
				if p.nextIsAuthoritySlashes() {
					nextState = csAuthority
					skip = 3
				} else if p.protocolMatchesSpecialScheme {
					nextState = csAuthority
				}
				p.changeState(nextState, skip)
			}
		case csAuthority:
			if p.isIdentityTerminator() {
				p.rewindAndSetState(csUsername)
			} else if p.isPathnameStart() || p.isSearchPrefix() || p.isHashPrefix() {
				p.rewindAndSetState(csHostname)
			}
		case csUsername:
			if p.isPasswordPrefix() {
				p.changeState(csPassword, 1)
			} else if p.isIdentityTerminator() {
				p.changeState(csHostname, 1)
			}
		case csPassword:
			if p.isIdentityTerminator() {
				p.changeState(csHostname, 1)
			}
		case csHostname:
			if p.isIPv6Open() {
				p.hostnameIPv6BracketDepth++
			} else if p.isIPv6Close() {
				p.hostnameIPv6BracketDepth--
			} else if p.isPortPrefix() && p.hostnameIPv6BracketDepth == 0 {
				p.changeState(csPort, 1)
			} else if p.isPathnameStart() {
				p.changeState(csPathname, 0)
			} else if p.isSearchPrefix() {
				p.changeState(csSearch, 1)
			} else if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		case csPort:
			if p.isPathnameStart() {
				p.changeState(csPathname, 0)
			} else if p.isSearchPrefix() {
				p.changeState(csSearch, 1)
			} else if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		case csPathname:
			if p.isSearchPrefix() {
				p.changeState(csSearch, 1)
			} else if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		case csSearch:
			if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		case csHash:
		}
		p.tokenIndex += p.tokenIncrement
	}
	if p.result.Hostname != nil && p.result.Port == nil {
		p.result.Port = strPtr("")
	}
	return p.result, nil
}
