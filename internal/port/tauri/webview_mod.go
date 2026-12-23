// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/webview/mod.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

type Webview struct {
	managerRef
	detached rt.DetachedWebview
	window   *Window
	https    bool
}

func (w *Webview) Label() string                                { return w.detached.Label }
func (w *Webview) Dispatcher() rt.WebviewDispatch               { return w.detached.Dispatcher }
func (w *Webview) Window() *Window                              { return w.window }
func (w *Webview) IsRegistered() bool                           { return w.GetWebview(w.Label()) == w }
func (w *Webview) Eval(js string) error                         { return w.Dispatcher().EvalScript(js) }
func (w *Webview) ChannelQueue() *ipc.ChannelDataIpcQueue       { return w.manager().channels }
func (w *Webview) ChannelInterceptor() ipc.ChannelInterceptorFn { return w.manager().interceptor }
func (w *Webview) StateManager() any                            { return w.manager().state }
func (w *Webview) EmitJS(args event.EmitArgs, ids []event.EventId) error {
	return MissingSliceError{"webview/mod.rs emit_js"}
}
func newWebview(w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
	return nil, MissingSliceError{"webview/mod.rs"}
}

var _ ipc.Webview = (*Webview)(nil)
var _ event.WebviewEmitter = (*Webview)(nil)
