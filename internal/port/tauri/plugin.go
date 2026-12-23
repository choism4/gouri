// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/plugin.rs.

package tauri

import (
	"encoding/json"
	"github.com/choism4/gouri/internal/port/serdejson"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
	"slices"
	"sync"
)

type PageLoadPayload struct {
	URL   *url.URL
	Event rt.PageLoadEvent
}
type Plugin struct {
	Name                 string
	Initialize           func(*AppHandle, json.RawMessage) error
	InitializationScript *rt.InitializationScript
	WindowCreated        func(*Window)
	WebviewCreated       func(*Webview)
	OnNavigation         func(*Webview, *url.URL) bool
	OnPageLoad           func(*Webview, PageLoadPayload)
	OnEvent              func(*AppHandle, RunEvent)
	ExtendAPI            InvokeHandler
	OnDrop               func(*AppHandle)
}

type pluginStore struct {
	mu      sync.Mutex
	entries []*Plugin
}

func (s *pluginStore) snapshot() []*Plugin {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}
func (s *pluginStore) replace(name string, p *Plugin) *Plugin {
	s.mu.Lock()
	defer s.mu.Unlock()
	var old *Plugin
	for i, x := range s.entries {
		if x.Name == name {
			old = x
			s.entries = slices.Delete(s.entries, i, i+1)
			break
		}
	}
	if p != nil {
		s.entries = append(s.entries, p)
	}
	return old
}
func (s *pluginStore) scripts() []rt.InitializationScript {
	var out []rt.InitializationScript
	for _, p := range s.snapshot() {
		if v := p.InitializationScript; v != nil {
			c := *v
			c.Script = "(function () { " + c.Script + " })();"
			out = append(out, c)
		}
	}
	return out
}
func (p *Plugin) initialize(h *AppHandle) error {
	if p.Initialize == nil {
		return nil
	}
	setup := p.Initialize
	p.Initialize = nil
	config, e := serdejson.Marshal(h.Config().Plugins[p.Name])
	if e == nil {
		e = setup(h, json.RawMessage(config))
	}
	if e != nil {
		return &Error{Kind: ErrKindPluginInitialization, Arg0: p.Name, Arg1: e.Error(), Cause: e}
	}
	return nil
}
func (p *Plugin) drop(h *AppHandle) {
	if p != nil && p.OnDrop != nil {
		p.OnDrop(h)
	}
}
func (h *AppHandle) RemovePlugin(name string) bool {
	p := h.core.plugins.replace(name, nil)
	p.drop(h)
	return p != nil
}
