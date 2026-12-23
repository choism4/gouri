// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/lib.rs and src/quirks.rs.

package urlpattern

import (
	"strings"

	gurl "github.com/choism4/gouri/internal/port/url"
)

// Options mirrors urlpattern::UrlPatternOptions.
type Options struct {
	RegexSyntax RegexSyntax
	IgnoreCase  bool
}

// Init mirrors urlpattern::UrlPatternInit.
type Init struct {
	Protocol *string `json:"protocol,omitempty"`
	Username *string `json:"username,omitempty"`
	Password *string `json:"password,omitempty"`
	Hostname *string `json:"hostname,omitempty"`
	Port     *string `json:"port,omitempty"`
	Pathname *string `json:"pathname,omitempty"`
	Search   *string `json:"search,omitempty"`
	Hash     *string `json:"hash,omitempty"`
	BaseURL  *gurl.URL
}

// ParseConstructorString mirrors UrlPatternInit::parse_constructor_string.
func ParseConstructorString(pattern string, baseURL *gurl.URL) (Init, error) {
	init, err := parseConstructorString(pattern)
	if err != nil {
		return Init{}, err
	}
	if baseURL == nil && init.Protocol == nil {
		return Init{}, errBaseURLRequired()
	}
	init.BaseURL = baseURL
	return init, nil
}

func (init Init) process(kind processType, proto, user, pass, host, port, path, search, hash *string) (Init, error) {
	res := Init{
		Protocol: proto,
		Username: user,
		Password: pass,
		Hostname: host,
		Port:     port,
		Pathname: path,
		Search:   search,
		Hash:     hash,
	}
	if base := init.BaseURL; base != nil {
		if init.Protocol == nil {
			res.Protocol = strPtr(processBaseURL(base.Scheme(), kind))
		}
		if kind != processPattern && init.Protocol == nil && init.Hostname == nil && init.Port == nil && init.Username == nil {
			res.Username = strPtr(processBaseURL(base.Username(), kind))
		}
		if kind != processPattern && init.Protocol == nil && init.Hostname == nil && init.Port == nil && init.Username == nil && init.Password == nil {
			res.Password = strPtr(processBaseURL(base.QuirksPassword(), kind))
		}
		if init.Protocol == nil && init.Hostname == nil {
			res.Hostname = strPtr(processBaseURL(base.HostStr(), kind))
		}
		if init.Protocol == nil && init.Hostname == nil && init.Port == nil {
			res.Port = strPtr(processBaseURL(base.QuirksPort(), kind))
		}
		if init.Protocol == nil && init.Hostname == nil && init.Port == nil && init.Pathname == nil {
			res.Pathname = strPtr(processBaseURL(base.QuirksPathname(), kind))
		}
		if init.Protocol == nil && init.Hostname == nil && init.Port == nil && init.Pathname == nil && init.Search == nil {
			q, _ := base.Query()
			res.Search = strPtr(processBaseURL(q, kind))
		}
		if init.Protocol == nil && init.Hostname == nil && init.Port == nil && init.Pathname == nil && init.Search == nil && init.Hash == nil {
			f, _ := base.Fragment()
			res.Hash = strPtr(processBaseURL(f, kind))
		}
	}
	var err error
	if init.Protocol != nil {
		v, err := processProtocolInit(*init.Protocol, kind)
		if err != nil {
			return Init{}, err
		}
		res.Protocol = &v
	}
	if init.Username != nil {
		v, err := processUsernameInit(*init.Username, kind)
		if err != nil {
			return Init{}, err
		}
		res.Username = &v
	}
	if init.Password != nil {
		v, err := processPasswordInit(*init.Password, kind)
		if err != nil {
			return Init{}, err
		}
		res.Password = &v
	}
	if init.Hostname != nil {
		v, err := processHostnameInit(*init.Hostname, kind)
		if err != nil {
			return Init{}, err
		}
		res.Hostname = &v
	}
	if init.Port != nil {
		v, err := processPortInit(*init.Port, res.Protocol, kind)
		if err != nil {
			return Init{}, err
		}
		res.Port = &v
	}
	if init.Pathname != nil {
		cur := *init.Pathname
		if base := init.BaseURL; base != nil {
			if !base.CannotBeABase() && !isAbsolutePathname(cur, kind) {
				bp := base.QuirksPathname()
				if idx := strings.LastIndexByte(bp, '/'); idx >= 0 {
					cur = bp[:idx+1] + cur
				}
			}
		}
		v, err := processPathnameInit(cur, res.Protocol, kind)
		if err != nil {
			return Init{}, err
		}
		res.Pathname = &v
	}
	if init.Search != nil {
		v, err := processSearchInit(*init.Search, kind)
		if err != nil {
			return Init{}, err
		}
		res.Search = &v
	}
	if init.Hash != nil {
		v, err := processHashInit(*init.Hash, kind)
		if err != nil {
			return Init{}, err
		}
		res.Hash = &v
	}
	_ = err
	return res, nil
}

func isAbsolutePathname(input string, kind processType) bool {
	if len(input) == 0 {
		return false
	}
	if strings.HasPrefix(input, "/") {
		return true
	}
	if kind == processURL {
		return false
	}
	if len(input) < 2 {
		return false
	}
	return strings.HasPrefix(input, "\\/") || strings.HasPrefix(input, "{/")
}

func hostnamePatternIsIPv6Address(input string) bool {
	if len(input) < 2 {
		return false
	}
	return strings.HasPrefix(input, "[") || strings.HasPrefix(input, "{[") || strings.HasPrefix(input, "\\[")
}

// URLPattern mirrors urlpattern::UrlPattern.
type URLPattern struct {
	Protocol Component
	Username Component
	Password Component
	Hostname Component
	Port     Component
	Pathname Component
	Search   Component
	Hash     Component
}

// ComponentResult mirrors urlpattern::UrlPatternComponentResult.
type ComponentResult struct {
	Input  string
	Groups map[string]*string
}

// Result mirrors urlpattern::UrlPatternResult.
type Result struct {
	Protocol ComponentResult
	Username ComponentResult
	Password ComponentResult
	Hostname ComponentResult
	Port     ComponentResult
	Pathname ComponentResult
	Search   ComponentResult
	Hash     ComponentResult
}

// Parse compiles an Init into a URLPattern.
func Parse(init Init, opts Options) (*URLPattern, error) {
	processed, err := init.process(processPattern, nil, nil, nil, nil, nil, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	if processed.Protocol != nil && isSpecialScheme(*processed.Protocol) {
		if def, ok := specialSchemeDefaultPort(*processed.Protocol); ok && processed.Port != nil && *processed.Port == def {
			processed.Port = strPtr("")
		}
	}

	compileOne := func(in *string, cb func(string) (string, error), po ParseOptions) (Component, error) {
		c, err := compileComponent(in, cb, po)
		if err != nil {
			return Component{}, err
		}
		return c.optionallyTransposeRegexError(true)
	}

	baseOpts := DefaultParseOptions()
	baseOpts.RegexSyntax = opts.RegexSyntax
	protocol, err := compileOne(processed.Protocol, canonicalizeProtocol, baseOpts)
	if err != nil {
		return nil, err
	}

	hostOpts := HostnameParseOptions()
	hostOpts.RegexSyntax = opts.RegexSyntax
	var hostname Component
	if processed.Hostname != nil && hostnamePatternIsIPv6Address(*processed.Hostname) {
		hostname, err = compileOne(processed.Hostname, canonicalizeIPv6Hostname, hostOpts)
	} else {
		hostname, err = compileOne(processed.Hostname, canonicalizeHostname, hostOpts)
	}
	if err != nil {
		return nil, err
	}

	ciOpts := DefaultParseOptions()
	ciOpts.IgnoreCase = opts.IgnoreCase
	ciOpts.RegexSyntax = opts.RegexSyntax

	protoIsEmpty := processed.Protocol != nil && *processed.Protocol == ""
	hasLeadingSlash := processed.Pathname != nil && strings.HasPrefix(*processed.Pathname, "/")
	isNonOpaque := protoIsEmpty || protocol.protocolComponentMatchesSpecialScheme() || hasLeadingSlash
	var pathname Component
	if isNonOpaque {
		pathOpts := PathnameParseOptions()
		pathOpts.IgnoreCase = opts.IgnoreCase
		pathOpts.RegexSyntax = opts.RegexSyntax
		pathname, err = compileOne(processed.Pathname, canonicalizePathname, pathOpts)
	} else {
		pathname, err = compileOne(processed.Pathname, canonicalizeOpaquePathname, ciOpts)
	}
	if err != nil {
		return nil, err
	}

	username, err := compileOne(processed.Username, canonicalizeUsername, baseOpts)
	if err != nil {
		return nil, err
	}
	password, err := compileOne(processed.Password, canonicalizePassword, baseOpts)
	if err != nil {
		return nil, err
	}
	port, err := compileOne(processed.Port, func(p string) (string, error) { return canonicalizePort(p, nil) }, baseOpts)
	if err != nil {
		return nil, err
	}
	search, err := compileOne(processed.Search, canonicalizeSearch, ciOpts)
	if err != nil {
		return nil, err
	}
	hash, err := compileOne(processed.Hash, canonicalizeHash, ciOpts)
	if err != nil {
		return nil, err
	}

	return &URLPattern{
		Protocol: protocol,
		Username: username,
		Password: password,
		Hostname: hostname,
		Port:     port,
		Pathname: pathname,
		Search:   search,
		Hash:     hash,
	}, nil
}

// ParseRemoteURLPattern mirrors tauri-utils 2.10.4 RemoteUrlPattern::from_str.
func ParseRemoteURLPattern(s string) (*URLPattern, error) {
	init, err := ParseConstructorString(s, nil)
	if err != nil {
		return nil, err
	}
	if init.Search == nil || *init.Search == "" {
		init.Search = strPtr("*")
	}
	if init.Hash == nil || *init.Hash == "" {
		init.Hash = strPtr("*")
	}
	if init.Pathname == nil || *init.Pathname == "" || *init.Pathname == "/" {
		init.Pathname = strPtr("*")
	}
	return Parse(init, Options{})
}

type matchInput struct {
	protocol, username, password, hostname, port, pathname, search, hash string
}

func parseMatchInputURL(u *gurl.URL) matchInput {
	q, _ := u.Query()
	f, _ := u.Fragment()
	return matchInput{
		protocol: u.Scheme(),
		username: u.Username(),
		password: u.QuirksPassword(),
		hostname: u.HostStr(),
		port:     u.QuirksPort(),
		pathname: u.QuirksPathname(),
		search:   q,
		hash:     f,
	}
}

func parseMatchInputInit(init Init) (matchInput, bool) {
	empty := ""
	res, err := init.process(processURL, strPtr(empty), strPtr(empty), strPtr(empty), strPtr(empty), strPtr(empty), strPtr(empty), strPtr(empty), strPtr(empty))
	if err != nil {
		return matchInput{}, false
	}
	return matchInput{
		protocol: *res.Protocol,
		username: *res.Username,
		password: *res.Password,
		hostname: *res.Hostname,
		port:     *res.Port,
		pathname: *res.Pathname,
		search:   *res.Search,
		hash:     *res.Hash,
	}, true
}

func (p *URLPattern) execInput(in matchInput) *Result {
	pr, ok1 := p.Protocol.Matcher.Matches(in.protocol)
	ur, ok2 := p.Username.Matcher.Matches(in.username)
	pwr, ok3 := p.Password.Matcher.Matches(in.password)
	hr, ok4 := p.Hostname.Matcher.Matches(in.hostname)
	por, ok5 := p.Port.Matcher.Matches(in.port)
	par, ok6 := p.Pathname.Matcher.Matches(in.pathname)
	sr, ok7 := p.Search.Matcher.Matches(in.search)
	har, ok8 := p.Hash.Matcher.Matches(in.hash)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 || !ok8 {
		return nil
	}
	return &Result{
		Protocol: p.Protocol.createMatchResult(in.protocol, pr),
		Username: p.Username.createMatchResult(in.username, ur),
		Password: p.Password.createMatchResult(in.password, pwr),
		Hostname: p.Hostname.createMatchResult(in.hostname, hr),
		Port:     p.Port.createMatchResult(in.port, por),
		Pathname: p.Pathname.createMatchResult(in.pathname, par),
		Search:   p.Search.createMatchResult(in.search, sr),
		Hash:     p.Hash.createMatchResult(in.hash, har),
	}
}

// TestURL tests whether u matches p.
func (p *URLPattern) TestURL(u *gurl.URL) bool {
	return p.ExecURL(u) != nil
}

// ExecURL executes p against u and returns capture results or nil.
func (p *URLPattern) ExecURL(u *gurl.URL) *Result {
	if u == nil {
		return nil
	}
	return p.execInput(parseMatchInputURL(u))
}

// TestInit tests whether an Init match input matches p.
func (p *URLPattern) TestInit(init Init) bool {
	return p.ExecInit(init) != nil
}

// ExecInit executes p against an Init match input and returns capture results or nil.
func (p *URLPattern) ExecInit(init Init) *Result {
	in, ok := parseMatchInputInit(init)
	if !ok {
		return nil
	}
	return p.execInput(in)
}
