// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Connects internal/port/glob, internal/port/url, and internal/port/urlpattern
// to the ACL GlobCompiler and URLPatternCompiler interfaces.

package acl

import (
	"github.com/choism4/gouri/internal/port/glob"
	gurl "github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/urlpattern"
)

type realGlobPattern struct {
	pat *glob.Pattern
}

func (p realGlobPattern) AsStr() string { return p.pat.AsStr() }
func (p realGlobPattern) Matches(value string) bool {
	return p.pat.Matches(value)
}

// DefaultGlobCompiler compiles window/webview label globs using internal/port/glob
// (translated from glob 0.3.4).
type DefaultGlobCompiler struct{}

func (DefaultGlobCompiler) CompileGlob(pattern string) (GlobPattern, error) {
	p, err := glob.New(pattern)
	if err != nil {
		return nil, err
	}
	return realGlobPattern{pat: p}, nil
}

type realURLPattern struct {
	pat *urlpattern.URLPattern
	raw string
}

func (p realURLPattern) AsStr() string { return p.raw }
func (p realURLPattern) Test(rawURL string) bool {
	u, err := gurl.Parse(rawURL)
	if err != nil {
		return false
	}
	return p.pat.TestURL(u)
}

// DefaultURLPatternCompiler compiles remote URL patterns using internal/port/urlpattern
// (translated from urlpattern 0.6.0) and parses candidate URLs with internal/port/url
// (translated from url 2.5.9). Patterns using regex constructs that cannot be matched
// identically to Rust regex are refused at compile time (fail-closed).
type DefaultURLPatternCompiler struct{}

func (DefaultURLPatternCompiler) CompileURLPattern(raw string) (URLPatternMatcher, error) {
	pat, err := urlpattern.ParseRemoteURLPattern(raw)
	if err != nil {
		return nil, err
	}
	return realURLPattern{pat: pat, raw: raw}, nil
}
