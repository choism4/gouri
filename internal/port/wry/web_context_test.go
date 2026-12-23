// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Tests written for the Go translation of src/web_context.rs; upstream has none.

package wry

import (
	"errors"
	"testing"
)

type fakeWebContextImpl struct {
	calls []bool
}

func (f *fakeWebContextImpl) SetAllowsAutomation(flag bool) {
	f.calls = append(f.calls, flag)
}

func TestWebContextLifecycle(t *testing.T) {
	def := DefaultWebContext()
	if def.DataDirectory() != nil {
		t.Fatalf("DefaultWebContext().DataDirectory() = %v, want nil", *def.DataDirectory())
	}

	dir := "/data/webview"
	impl := &fakeWebContextImpl{}
	ctx := NewWebContextWithImpl(&dir, impl)
	dir = "/mutated"
	gotDir := ctx.DataDirectory()
	if gotDir == nil || *gotDir != "/data/webview" {
		t.Fatalf("DataDirectory() = %v, want /data/webview", gotDir)
	}
	*gotDir = "/mutated-again"
	if *ctx.DataDirectory() != "/data/webview" {
		t.Fatalf("mutating returned DataDirectory altered internal state")
	}
	if ctx.OS() != impl {
		t.Fatalf("OS() did not return injected impl")
	}

	ctx.SetAllowsAutomation(true)
	ctx.SetAllowsAutomation(false)
	if len(impl.calls) != 2 || !impl.calls[0] || impl.calls[1] {
		t.Fatalf("SetAllowsAutomation calls = %v, want [true false]", impl.calls)
	}

	eph := NewEphemeralWebContext(impl)
	if eph.DataDirectory() != nil {
		t.Fatalf("NewEphemeralWebContext().DataDirectory() != nil")
	}
}

func TestWebContextCustomProtocols(t *testing.T) {
	ctx := NewWebContext(nil)
	if ctx.IsCustomProtocolRegistered("app") {
		t.Fatal("expected app not registered initially")
	}
	if err := ctx.RegisterCustomProtocol("app"); err != nil {
		t.Fatalf("first RegisterCustomProtocol failed: %v", err)
	}
	if !ctx.IsCustomProtocolRegistered("app") {
		t.Fatal("expected app to be registered")
	}
	err := ctx.RegisterCustomProtocol("app")
	var dup ContextDuplicateCustomProtocolError
	if !errors.As(err, &dup) || dup.Name != "app" {
		t.Fatalf("duplicate RegisterCustomProtocol err = %T %v, want ContextDuplicateCustomProtocolError{app}", err, err)
	}
}

func TestWebContextNilSafety(t *testing.T) {
	var ctx *WebContext
	if ctx.DataDirectory() != nil {
		t.Fatal("expected nil DataDirectory")
	}
	if ctx.OS() != nil {
		t.Fatal("expected nil OS")
	}
	if ctx.IsCustomProtocolRegistered("x") {
		t.Fatal("expected false for nil WebContext")
	}
	ctx.SetAllowsAutomation(true)
}
