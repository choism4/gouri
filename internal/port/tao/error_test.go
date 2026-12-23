// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"errors"
	"strings"
	"testing"
)

func TestNotSupportedError(t *testing.T) {
	err := NewNotSupportedError()
	if got := err.Error(); got != "the requested operation is not supported by Tao" {
		t.Errorf("Error() = %q", got)
	}
	if got := err.DebugString(); got != "NotSupportedError" {
		t.Errorf("DebugString() = %q", got)
	}
}

func TestOsErrorFormattingAndUnwrap(t *testing.T) {
	base := errors.New("access denied")
	err := NewOsError(42, "src/example.rs", base)
	if got, want := err.Error(), "os error at src/example.rs:42: access denied"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, base) {
		t.Error("errors.Is(err, base) = false, want true")
	}

	macroErr := NewOsErrorFromCaller(base)
	if !strings.Contains(macroErr.Error(), "error_test.go:") || !strings.HasSuffix(macroErr.Error(), ": access denied") {
		t.Errorf("NewOsErrorFromCaller() = %q, expected caller location and message", macroErr.Error())
	}
}

func TestExternalErrorVariants(t *testing.T) {
	var ext ExternalError = ExternalErrorNotSupported{Err: NewNotSupportedError()}
	if got := ext.Error(); got != "the requested operation is not supported by Tao" {
		t.Errorf("NotSupported Error() = %q", got)
	}
	var ns NotSupportedError
	if !errors.As(ext, &ns) {
		t.Error("errors.As(NotSupported) failed")
	}

	base := errors.New("boom")
	osErr := NewOsError(7, "a.rs", base)
	ext = ExternalErrorOs{Err: osErr}
	if got, want := ext.Error(), "os error at a.rs:7: boom"; got != want {
		t.Errorf("Os Error() = %q, want %q", got, want)
	}
	if !errors.Is(ext, base) {
		t.Error("errors.Is(ExternalErrorOs, base) = false, want true")
	}
}
