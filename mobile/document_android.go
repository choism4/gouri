// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// The application that finds out who may call a command, with the real web view of the emulator.
package main

import (
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"github.com/choism4/gouri/internal/port/tauri"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	runtimewry "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/port/reference/runtime-window/document"
)

func runDocument(b *a.Backend, loop *a.EventLoop) error {
	<-webRegistered
	created := func(c *tauri.Context) { c.AndroidWebviewCreated = func(rt.CreationContext) error { return nil } } // no plugin
	log := func(line string) { logLine("Document", line) }
	_, err := document.Run(runtimewry.Type{System: runtimewry.NativeSystem(b, loop, views)}, created, document.Check(log))
	return err
}
