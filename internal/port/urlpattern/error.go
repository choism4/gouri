// Copyright 2018-2021 the Deno authors. All rights reserved. MIT license.
//
// Translated from urlpattern 0.6.0, src/error.rs.

package urlpattern

import "fmt"

// ErrorKind classifies a urlpattern error.
type ErrorKind uint8

const (
	ErrBaseURLRequired ErrorKind = iota
	ErrBaseURLWithInit
	ErrTokenizer
	ErrParser
	ErrURL
	ErrRegExp
	ErrInvalidUTF8
	ErrUnsupportedRegExp
)

// Error matches urlpattern 0.6.0 Error Display strings.
type Error struct {
	Kind ErrorKind
	Msg  string
	Pos  int
	Err  error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrBaseURLRequired:
		return "a relative input without a base URL is not valid"
	case ErrBaseURLWithInit:
		return "specifying both an init object, and a separate base URL is not valid"
	case ErrTokenizer:
		return fmt.Sprintf("tokenizer error: %s (at char %d)", e.Msg, e.Pos)
	case ErrParser:
		return fmt.Sprintf("parser error: %s", e.Msg)
	case ErrURL:
		if e.Err != nil {
			return e.Err.Error()
		}
		return e.Msg
	case ErrRegExp:
		return "regexp error"
	case ErrInvalidUTF8:
		return "invalid UTF-8"
	case ErrUnsupportedRegExp:
		return fmt.Sprintf("unsupported regexp construct: %s", e.Msg)
	default:
		return e.Msg
	}
}

func errBaseURLRequired() *Error { return &Error{Kind: ErrBaseURLRequired} }
func errBaseURLWithInit() *Error { return &Error{Kind: ErrBaseURLWithInit} }
func errURL(err error) *Error    { return &Error{Kind: ErrURL, Err: err} }
func errRegExp() *Error          { return &Error{Kind: ErrRegExp} }
func errInvalidUTF8() *Error     { return &Error{Kind: ErrInvalidUTF8} }
func errTokenizer(msg string, pos int) *Error {
	return &Error{Kind: ErrTokenizer, Msg: msg, Pos: pos}
}
func errParserExpected(expected, found TokenType, val string) *Error {
	return &Error{
		Kind: ErrParser,
		Msg:  fmt.Sprintf("expected token %s, found '%s' of type %s", expected, val, found),
	}
}
func errParserDuplicateName(name string) *Error {
	return &Error{
		Kind: ErrParser,
		Msg:  fmt.Sprintf("pattern contains duplicate name %s", name),
	}
}
