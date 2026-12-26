// Copyright (c) 2015-2022 Kevin B. Knapp and Clap Contributors
// SPDX-License-Identifier: MIT OR Apache-2.0
//
// Translated from clap_builder 4.6.10 (src/builder/styled_str.rs, src/util/escape.rs, src/output/textwrap/core.rs,
// src/parser/features/suggestions.rs), anstream 1.0.0 (src/adapter/strip.rs), anstyle-parse 1.0.0
// (src/state/codegen.rs) and strsim 0.11.1 (jaro).

package clap

import (
	"slices"
	"strings"
	"unicode"

	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Clap writes its texts with colours and takes them out at the end. That also takes out what the person or the
// configuration wrote, and decides where a line ends, so the colours are here too.
func heading(s string) string { return "\x1b[1m\x1b[4m" + s + "\x1b[0m" }
func literal(s string) string { return "\x1b[1m" + s + "\x1b[0m" }
func valid(s string) string   { return "\x1b[32m" + s + "\x1b[0m" }
func invalid(s string) string { return "\x1b[33m" + s + "\x1b[0m" }

func trimEnd(s string) string { return strings.TrimRightFunc(s, unicode.IsSpace) }

// escape is Escape: a text with a space, or none, in quotes.
func escape(s string) string {
	if s == "" || strings.ContainsFunc(s, unicode.IsSpace) {
		return ipc.DebugString(s)
	}
	return s
}

// displayWidth counts the characters of a text without colours, except those from a control character to an m.
func displayWidth(s string) int {
	width, control := 0, false
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			control = true
		} else if control && r == 'm' {
			control = false
			continue
		}
		if !control {
			width++
		}
	}
	return width
}

// strip is strip_str: the text without the sequences for a terminal.
func strip(s string) string {
	var b strings.Builder
	st := ground
	for i := 0; i < len(s); {
		next, printable := st.change(s[i])
		if !printable {
			st = next
			i++
			continue
		}
		// The text goes on until a byte that neither is printable nor continues a character.
		start := i
		for i++; i < len(s); i++ {
			if _, printable := ground.change(s[i]); !printable && (s[i] < 0x80 || s[i] > 0xbf) {
				break
			}
		}
		b.WriteString(s[start:i])
		st = ground
	}
	return b.String()
}

type state int

const (
	ground state = iota
	escapeSeen
	escapeIntermediate
	csiEntry
	csiParam
	csiIntermediate
	csiIgnore
	dcsEntry
	dcsParam
	dcsIntermediate
	dcsIgnore
	dcsPassthrough
	sosPmApcString
	oscString
)

// change is state_change with is_printable_bytes.
func (st state) change(b byte) (state, bool) {
	in := func(low, high byte) bool { return low <= b && b <= high }
	space := b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
	switch b {
	case 0x18, 0x1a:
		return ground, false
	case 0x1b:
		return escapeSeen, false
	}
	switch st {
	case ground:
		return ground, in(0x20, 0x7e) || in(0xc2, 0xf4) || space
	case sosPmApcString, dcsIgnore, dcsPassthrough:
		if b == 0x9c {
			return ground, false
		}
		return st, false
	case oscString:
		if b == 0x07 {
			return ground, false
		}
		return st, false
	}
	if b < 0x20 {
		return st, space && st < dcsEntry
	}
	if b >= 0x7f {
		return st, false
	}
	switch st {
	case escapeSeen:
		switch {
		case b <= 0x2f:
			return escapeIntermediate, false
		case b == '[':
			return csiEntry, false
		case b == ']':
			return oscString, false
		case b == 'P':
			return dcsEntry, false
		case b == 'X', b == '^', b == '_':
			return sosPmApcString, false
		}
		return ground, false
	case escapeIntermediate:
		if b <= 0x2f {
			return st, false
		}
		return ground, false
	case csiEntry, csiParam:
		switch {
		case b <= 0x2f:
			return csiIntermediate, false
		case b <= 0x3b:
			return csiParam, false
		case b <= 0x3f && st == csiEntry:
			return csiParam, false
		case b <= 0x3f:
			return csiIgnore, false
		}
		return ground, false
	case csiIntermediate:
		switch {
		case b <= 0x2f:
			return st, false
		case b <= 0x3f:
			return csiIgnore, false
		}
		return ground, false
	case csiIgnore:
		if b <= 0x3f {
			return st, false
		}
		return ground, false
	case dcsEntry, dcsParam:
		switch {
		case b <= 0x2f:
			return dcsIntermediate, false
		case b <= 0x3b:
			return dcsParam, false
		case b <= 0x3f && st == dcsEntry:
			return dcsParam, false
		case b <= 0x3f:
			return dcsIgnore, false
		}
		return dcsPassthrough, false
	default: // dcsIntermediate
		switch {
		case b <= 0x2f:
			return st, false
		case b <= 0x3f:
			return dcsIgnore, false
		}
		return dcsPassthrough, false
	}
}

// didYouMean is did_you_mean: the names that are close to s, the closest last.
func didYouMean(s string, names []string) []string {
	type candidate struct {
		confidence float64
		name       string
	}
	var found []candidate
	for _, name := range names {
		if confidence := jaro(s, name); confidence > 0.7 {
			i := slices.IndexFunc(found, func(c candidate) bool { return c.confidence > confidence })
			if i < 0 {
				i = len(found)
			}
			found = slices.Insert(found, i, candidate{confidence, name})
		}
	}
	all := make([]string, len(found))
	for i, c := range found {
		all[i] = c.name
	}
	return all
}

func jaro(s, t string) float64 {
	a, b := []rune(s), []rune(t)
	if len(a) == 0 && len(b) == 0 {
		return 1
	} else if len(a) == 0 || len(b) == 0 {
		return 0
	}
	reach := max(max(len(a), len(b))/2-1, 0)
	inA, inB := make([]bool, len(a)), make([]bool, len(b))
	matches := 0
	for i := range a {
		for j := max(i-reach, 0); j < min(len(b), i+reach+1); j++ {
			if a[i] == b[j] && !inB[j] {
				inA[i], inB[j] = true, true
				matches++
				break
			}
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions, j := 0, 0
	for i := range a {
		if !inA[i] {
			continue
		}
		for !inB[j] {
			j++
		}
		if a[i] != b[j] {
			transpositions++
		}
		j++
	}
	transpositions /= 2
	m := float64(matches)
	return (float64(m/float64(len(a))) + float64(m/float64(len(b))) + float64(float64(matches-transpositions)/m)) / 3
}
