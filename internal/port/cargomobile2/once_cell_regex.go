// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/once_cell_regex.rs.

package cargomobile2

import (
	"regexp"
	"sync"
)

// LazyRegex wraps a regexp.Regexp compiled once on first use (mirrors regex! /
// regex_multi_line! macros).
type LazyRegex struct {
	once      sync.Once
	pattern   string
	multiLine bool
	re        *regexp.Regexp
}

// NewLazyRegex returns a LazyRegex for pattern.
func NewLazyRegex(pattern string, multiLine bool) *LazyRegex {
	return &LazyRegex{pattern: pattern, multiLine: multiLine}
}

// Get returns the compiled regexp.Regexp, compiling it on first call.
func (l *LazyRegex) Get() *regexp.Regexp {
	l.once.Do(func() {
		pat := l.pattern
		if l.multiLine {
			pat = "(?m)" + pat
		}
		l.re = regexp.MustCompile(pat)
	})
	return l.re
}
