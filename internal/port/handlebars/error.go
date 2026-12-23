// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/error.rs (subset used by mobile templates).

package handlebars

import "fmt"

// RenderErrorKind identifies a RenderError reason.
type RenderErrorKind int

const (
	ErrTemplateError RenderErrorKind = iota
	ErrMissingVariable
	ErrHelperNotFound
	ErrParamNotFoundForIndex
	ErrParamTypeMismatchForName
	ErrInvalidJSONPath
	ErrInvalidJSONIndex
	ErrIO
	ErrUnimplemented
	ErrOther
)

// RenderError mirrors handlebars::RenderError.
type RenderError struct {
	TemplateName string
	LineNo       int
	ColumnNo     int
	Kind         RenderErrorKind
	Message      string
	Cause        error
}

func (e *RenderError) Error() string {
	if e.LineNo > 0 && e.ColumnNo > 0 {
		name := e.TemplateName
		if name == "" {
			name = "Unnamed template"
		}
		return fmt.Sprintf("Error rendering %q line %d, col %d: %s", name, e.LineNo, e.ColumnNo, e.Message)
	}
	return e.Message
}

func (e *RenderError) Unwrap() error {
	return e.Cause
}

func errParamNotFoundForIndex(helper string, idx int) *RenderError {
	return &RenderError{
		Kind:    ErrParamNotFoundForIndex,
		Message: fmt.Sprintf("Helper/Decorator %s param at index %d required but not found", helper, idx),
	}
}

// ErrParamTypeMismatch creates a ParamTypeMismatchForName error.
func ErrParamTypeMismatch(helper, name, expected string) *RenderError {
	return &RenderError{
		Kind:    ErrParamTypeMismatchForName,
		Message: fmt.Sprintf("Helper/Decorator %s param with name %s type mismatch for %s", helper, name, expected),
	}
}

// ErrOtherMessage creates an Other render error with the given message.
func ErrOtherMessage(msg string) *RenderError {
	return &RenderError{
		Kind:    ErrOther,
		Message: msg,
	}
}

func errStrict(path string) *RenderError {
	msg := "Failed to access variable in strict mode None"
	if path != "" {
		msg = fmt.Sprintf("Failed to access variable in strict mode Some(%q)", path)
	}
	return &RenderError{
		Kind:    ErrMissingVariable,
		Message: msg,
	}
}

// TemplateError mirrors handlebars::TemplateError.
type TemplateError struct {
	TemplateName string
	LineNo       int
	ColumnNo     int
	Reason       string
}

func (e *TemplateError) Error() string {
	name := e.TemplateName
	if name == "" {
		name = "Unnamed template"
	}
	if e.LineNo > 0 && e.ColumnNo > 0 {
		return fmt.Sprintf("Template error in %q line %d, col %d: %s", name, e.LineNo, e.ColumnNo, e.Reason)
	}
	return fmt.Sprintf("Template error in %q: %s", name, e.Reason)
}
