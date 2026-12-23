// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from toml 1.0.6+spec-1.1.0, src/de/error.rs.

package toml

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Span is a byte range [Start, End) in the original TOML document.
type Span struct {
	Start int
	End   int
}

// Error reports a parse, decode, or encode error with the position format of
// toml::de::Error (src/de/error.rs:116-163).
type Error struct {
	Message string
	Input   string
	HasIn   bool
	Keys    []string
	HasSpan bool
	Span    Span
}

func newParseError(input, message string, start, end int) *Error {
	return &Error{
		Message: message,
		Input:   input,
		HasIn:   true,
		HasSpan: true,
		Span:    Span{Start: start, End: end},
	}
}

func newCustomError(message string, keys ...string) *Error {
	var ks []string
	if len(keys) > 0 {
		ks = append([]string(nil), keys...)
	}
	return &Error{
		Message: message,
		Keys:    ks,
	}
}

func (e *Error) addKey(key string) {
	e.Keys = append([]string{key}, e.Keys...)
}

// LineCol returns the 1-based line and column of Span.Start in Input.
// Returns (0, 0) when the error has no input or span.
func (e *Error) LineCol() (line, col int) {
	if !e.HasIn || !e.HasSpan {
		return 0, 0
	}
	l, c := translatePosition([]byte(e.Input), e.Span.Start)
	return l + 1, c + 1
}

// Error implements the error interface matching toml::de::Error Display.
func (e *Error) Error() string {
	var b strings.Builder
	context := false
	if e.HasIn && e.HasSpan {
		context = true
		line, col := translatePosition([]byte(e.Input), e.Span.Start)
		lineNum := line + 1
		colNum := col + 1
		gutter := len(strconv.Itoa(lineNum))
		lines := strings.Split(e.Input, "\n")
		content := ""
		if line < len(lines) {
			content = lines[line]
		}
		highlightLen := e.Span.End - e.Span.Start
		maxLen := len(content) - col
		if maxLen < 0 {
			maxLen = 0
		}
		if highlightLen > maxLen {
			highlightLen = maxLen
		}
		fmt.Fprintf(&b, "TOML parse error at line %d, column %d\n", lineNum, colNum)
		b.WriteString(strings.Repeat(" ", gutter+1))
		b.WriteString("|\n")
		fmt.Fprintf(&b, "%d | %s\n", lineNum, content)
		b.WriteString(strings.Repeat(" ", gutter+1))
		b.WriteByte('|')
		b.WriteString(strings.Repeat(" ", col+1))
		b.WriteByte('^')
		for i := 1; i < highlightLen; i++ {
			b.WriteByte('^')
		}
		b.WriteByte('\n')
	}
	b.WriteString(e.Message)
	b.WriteByte('\n')
	if !context && len(e.Keys) > 0 {
		fmt.Fprintf(&b, "in `%s`\n", strings.Join(e.Keys, "."))
	}
	return b.String()
}

// translatePosition translates a byte offset into 0-based (line, column)
// matching toml 1.0.6 src/de/error.rs:173-199.
func translatePosition(input []byte, index int) (line, col int) {
	if len(input) == 0 {
		return 0, index
	}
	safeIndex := index
	if safeIndex > len(input)-1 {
		safeIndex = len(input) - 1
	}
	colOffset := index - safeIndex
	index = safeIndex

	lineStart := 0
	if nl := bytes.LastIndexByte(input[:index], '\n'); nl >= 0 {
		lineStart = nl + 1
	}
	line = bytes.Count(input[:lineStart], []byte{'\n'})

	slice := input[lineStart : index+1]
	if utf8.Valid(slice) {
		col = utf8.RuneCount(slice) - 1
	} else {
		col = index - lineStart
	}
	col += colOffset
	return line, col
}
