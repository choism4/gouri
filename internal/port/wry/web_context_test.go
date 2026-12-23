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
	ephemeral bool
	dir       *string
	calls     []bool
}

func (f *fakeWebContextImpl) SetAllowsAutomation(flag bool) {
	f.calls = append(f.calls, flag)
}

type fakeWebContextFactory struct {
	newCalls       int
	ephemeralCalls int
	lastNew        *fakeWebContextImpl
	lastEphemeral  *fakeWebContextImpl
}

func (f *fakeWebContextFactory) New(dataDirectory *string) WebContextImpl {
	f.newCalls++
	// Store the exact pointer passed in (no clone) so removing the production
	// copy in NewWebContextWithFactory causes the mutation check to fail.
	impl := &fakeWebContextImpl{ephemeral: false, dir: dataDirectory}
	f.lastNew = impl
	return impl
}

func (f *fakeWebContextFactory) NewEphemeral() WebContextImpl {
	f.ephemeralCalls++
	impl := &fakeWebContextImpl{ephemeral: true}
	f.lastEphemeral = impl
	return impl
}

func TestWebContextLifecycle(t *testing.T) {
	prev := currentWebContextFactory()
	t.Cleanup(func() { SetWebContextFactory(prev) })

	factory := &fakeWebContextFactory{}
	SetWebContextFactory(factory)

	def := DefaultWebContext()
	if def.DataDirectory() != nil || factory.newCalls != 1 || factory.ephemeralCalls != 0 {
		t.Fatalf("DefaultWebContext() unexpected state: dir=%v new=%d eph=%d",
			def.DataDirectory(), factory.newCalls, factory.ephemeralCalls)
	}

	dir := "/data/webview"
	ctx := NewWebContext(&dir)
	dir = "/mutated"
	gotDir := ctx.DataDirectory()
	if gotDir == nil || *gotDir != "/data/webview" {
		t.Fatalf("DataDirectory() = %v, want /data/webview", gotDir)
	}
	*gotDir = "/mutated-again"
	if *ctx.DataDirectory() != "/data/webview" {
		t.Fatal("mutating returned DataDirectory altered internal state")
	}
	if factory.lastNew == nil || factory.lastNew.dir == nil || *factory.lastNew.dir != "/data/webview" {
		t.Fatalf("factory.New did not receive copied data directory: %+v", factory.lastNew)
	}
	// Mutating the factory's received pointer must not alter ctx.DataDirectory() (kills shared factory dir pointer mutation).
	*factory.lastNew.dir = "/factory-mutated"
	if *ctx.DataDirectory() != "/data/webview" {
		t.Fatal("mutating factory directory pointer altered WebContext internal state")
	}
	if ctx.OS() != factory.lastNew {
		t.Fatal("OS() did not return factory-created impl")
	}

	ctx.SetAllowsAutomation(true)
	ctx.SetAllowsAutomation(false)
	if len(factory.lastNew.calls) != 2 || !factory.lastNew.calls[0] || factory.lastNew.calls[1] {
		t.Fatalf("SetAllowsAutomation calls = %v, want [true false]", factory.lastNew.calls)
	}

	eph := NewEphemeralWebContext()
	if eph.DataDirectory() != nil {
		t.Fatal("NewEphemeralWebContext().DataDirectory() != nil")
	}
	if factory.ephemeralCalls != 1 || eph.OS() != factory.lastEphemeral || !factory.lastEphemeral.ephemeral {
		t.Fatalf("expected NewEphemeralWebContext to use factory.NewEphemeral: calls=%d os=%#v",
			factory.ephemeralCalls, eph.OS())
	}

	// Explicit nil factory falls back to no-op safely.
	SetWebContextFactory(nil)
	noopCtx := NewWebContextWithFactory(nil, nil)
	noopEph := NewEphemeralWebContextWithFactory(nil)
	noopCtx.SetAllowsAutomation(true)
	noopEph.SetAllowsAutomation(true)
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
