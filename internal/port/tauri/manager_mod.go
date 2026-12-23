// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/mod.rs.

package tauri

import (
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"maps"
	"sync"
)

type AppManager struct {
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
