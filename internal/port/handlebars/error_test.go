// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/error.rs (test_source_error).

package handlebars

import (
	"errors"
	"testing"
)

func TestSourceError(t *testing.T) {
	cause := errors.New("underlying cause")
	re := &RenderError{
		Kind:    ErrIO,
		Message: cause.Error(),
		Cause:   cause,
	}
	if !errors.Is(re, cause) {
		t.Fatal("RenderError.Unwrap should expose Cause")
	}
}
