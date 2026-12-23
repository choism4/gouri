// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/app.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type AppHandle struct {
	managerRef
	core   *AppManager
	handle rt.RuntimeHandle
}
type App struct {
	managerRef
	runtime rt.Runtime
}
type Builder struct{ runtimeType rt.RuntimeType }

func NewBuilder(factory rt.RuntimeType) *Builder     { return &Builder{runtimeType: factory} }
func (b *Builder) Build(ctx *Context) (*App, error)  { return nil, MissingSliceError{"app.rs build"} }
func (h *AppHandle) RuntimeHandle() rt.RuntimeHandle { return h.handle }
func (h *AppHandle) RuntimeType() rt.RuntimeType     { return h.core.factory }
func (h *AppHandle) RunOnMainThread(f func()) error  { return h.handle.RunOnMainThread(f) }
func (h *AppHandle) Plugin(p *Plugin) error          { return MissingSliceError{"app.rs plugin"} }
func (h *AppHandle) Exit(code int32) error           { return MissingSliceError{"app.rs exit"} }
func (h *AppHandle) Restart() error                  { return MissingSliceError{"app.rs restart"} }

type RunEvent struct{ Runtime rt.RunEvent }
type WindowEvent = rt.WindowEvent
type WebviewEvent = rt.WebviewEvent
type InvokeHandler = ipc.InvokeHandler
