// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/mod.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"maps"
	"runtime"
	"sync"
)

type AppManager struct {
	plugins     pluginStore
	key         string
	protocols   map[string]rt.UriSchemeProtocolHandler
	invoke      InvokeHandler
	Menu        MenuManager
	Tray        TrayManager
	mu          sync.RWMutex
	context     *Context
	factory     rt.RuntimeType
	state       *StateManager
	listeners   *event.Listeners
	windows     map[string]*Window
	webviews    map[string]*Webview
	channels    *ipc.ChannelDataIpcQueue
	interceptor ipc.ChannelInterceptorFn
}

func (m *AppManager) GetWindow(label string) *Window {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.windows[label]
}
func (m *AppManager) GetWebview(label string) *Webview {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.webviews[label]
}
func (m *AppManager) Windows() map[string]*Window {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return maps.Clone(m.windows)
}
func (m *AppManager) Webviews() map[string]*Webview {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return maps.Clone(m.webviews)
}

func (m *AppManager) InvokeKey() string { return m.key }
func (h *AppHandle) InvokeKey() string  { return h.core.key }
func (m *AppManager) AppURL(https bool) (*url.URL, error) {
	b := m.context.Config.Build
	if m.context.Dev && b.DevURL != nil {
		return url.Parse(*b.DevURL)
	}
	if d := b.FrontendDist; !m.context.Dev && d != nil && d.Kind == tauriutils.FrontendDistURL {
		return url.Parse(d.URL)
	}
	return url.Parse(protocol.Origin("tauri", https, runtime.GOOS == "windows" || runtime.GOOS == "android"))
}
func (m *AppManager) HasProtocol(scheme string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.protocols[scheme]
	return ok
}
func (m *AppManager) RunInvokeHandler(i ipc.Invoke) bool { return m.invoke != nil && m.invoke(i) }
func (m *AppManager) ExtendAPI(name string, i ipc.Invoke) bool {
	for _, p := range m.plugins.snapshot() {
		if p.Name == name {
			return p.ExtendAPI != nil && p.ExtendAPI(i)
		}
	}
	return false
}
func (m *AppManager) emit(args event.EmitArgs, filter func(event.EventTarget) bool) error {
	var views []event.WebviewEmitter
	for _, w := range m.Webviews() {
		views = append(views, w)
	}
	if e := m.listeners.EmitJSFilter(views, args, filter); e != nil {
		return e
	}
	return m.listeners.EmitFilter(args, filter)
}
func (m *AppManager) OnWebviewClose(label string) {
	m.mu.Lock()
	delete(m.webviews, label)
	m.mu.Unlock()
	m.listeners.RemoveWebviewListeners(label)
	m.channels.RemoveWebviewEntries(label)
}
func (m *AppManager) OnWindowClose(label string) {
	m.mu.Lock()
	w := m.windows[label]
	delete(m.windows, label)
	m.mu.Unlock()
	if w == nil {
		return
	}
	for k, v := range m.Webviews() {
		if v.Window() == w {
			m.OnWebviewClose(k)
		}
	}
}
