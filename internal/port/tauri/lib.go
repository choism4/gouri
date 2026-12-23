// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/lib.rs.

package tauri

import (
	"fmt"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/resources"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type MissingSliceError struct{ Slice string }

func (e MissingSliceError) Error() string {
	return fmt.Sprintf("tauri: %s is not implemented", e.Slice)
}

type Context struct {
	Config        tauriutils.Config
	PackageInfo   tauriutils.PackageInfo
	ConfigParent  *string
	Authority     *ipc.RuntimeAuthority
	Pattern       Pattern
	Dev           bool
	DefaultIcon   *rt.Icon
	GlobalScripts []string
	SetupAssets   func(*App) error
}
type Manager interface {
	manager() *AppManager
	AppHandle() *AppHandle
	ResourcesTable() *resources.ResourceTable
	Config() *tauriutils.Config
	GetWindow(string) *Window
	GetWebview(string) *Webview
	Windows() map[string]*Window
	Webviews() map[string]*Webview
}
type Listener interface {
	Listen(string, func(event.Event)) (event.EventId, error)
	Once(string, func(event.Event)) (event.EventId, error)
	Unlisten(event.EventId)
}
type Emitter interface {
	Emit(string, any) error
	EmitTo(event.EventTarget, string, any) error
	EmitFilter(string, any, func(event.EventTarget) bool) error
}
type managerRef struct {
	app    *AppHandle
	table  *resources.ResourceTable
	target event.EventTarget
}

func (r managerRef) manager() *AppManager                     { return r.app.core }
func (r managerRef) AppHandle() *AppHandle                    { return r.app }
func (r managerRef) ResourcesTable() *resources.ResourceTable { return r.table }
func (r managerRef) Config() *tauriutils.Config               { return &r.manager().context.Config }
func (r managerRef) GetWindow(label string) *Window           { return r.manager().GetWindow(label) }
func (r managerRef) GetWebview(label string) *Webview         { return r.manager().GetWebview(label) }
func (r managerRef) Windows() map[string]*Window              { return r.manager().Windows() }
func (r managerRef) Webviews() map[string]*Webview            { return r.manager().Webviews() }
func Manage[T any](m Manager, value T) bool                   { return SetState(m.manager().state, value) }
func TryState[T any](m Manager) (State[T], bool)              { return TryGetState[T](m.manager().state) }
func ManagedState[T any](m Manager) State[T]                  { return GetState[T](m.manager().state) }
func (r managerRef) Listen(name string, cb func(event.Event)) (event.EventId, error) {
	n, e := event.NewEventName(name)
	if e != nil {
		return 0, e
	}
	return r.manager().listeners.Listen(n, r.target, cb), nil
}
func (r managerRef) Once(name string, cb func(event.Event)) (event.EventId, error) {
	n, e := event.NewEventName(name)
	if e != nil {
		return 0, e
	}
	return r.manager().listeners.Once(n, r.target, cb), nil
}
func (r managerRef) Unlisten(id event.EventId)           { r.manager().listeners.Unlisten(id) }
func (r managerRef) Emit(name string, payload any) error { return r.EmitFilter(name, payload, nil) }
func (r managerRef) EmitTo(target event.EventTarget, name string, payload any) error {
	if target.Kind == event.TargetAny {
		return r.Emit(name, payload)
	}
	return r.EmitFilter(name, payload, func(c event.EventTarget) bool {
		if target.Kind == event.TargetApp || c.Kind == event.TargetApp || c.Kind == event.TargetAny {
			return target == c
		}
		return target.Label == c.Label && (target.Kind == event.TargetAnyLabel || c.Kind == event.TargetAnyLabel || target.Kind == c.Kind)
	})
}
func (r managerRef) EmitFilter(name string, payload any, filter func(event.EventTarget) bool) error {
	n, err := event.NewEventName(name)
	if err != nil {
		return err
	}
	args, err := event.NewEmitArgs(n, payload)
	if err != nil {
		return err
	}
	return r.manager().emit(args, filter)
}

var (
	_ Manager  = (*App)(nil)
	_ Manager  = (*AppHandle)(nil)
	_ Manager  = (*Window)(nil)
	_ Manager  = (*Webview)(nil)
	_ Manager  = (*WebviewWindow)(nil)
	_ Listener = (*AppHandle)(nil)
	_ Emitter  = (*AppHandle)(nil)
)
