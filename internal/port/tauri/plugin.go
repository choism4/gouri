// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/plugin.rs.

package tauri

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
)

type PageLoadPayload struct {
	URL   *url.URL
	Event rt.PageLoadEvent
}

type Plugin struct {
	protocols            map[string]func(*AppHandle) rt.UriSchemeProtocolHandler
	Name                 string
	Initialize           func(*AppHandle, json.RawMessage) error
	InitializationScript *rt.InitializationScript
	// InitializationScriptForVersion selects the source crate's script for
	// this registration. Builders copy the script before running setup.
	InitializationScriptForVersion func(string) string
	WindowCreated                  func(*Window)
	WebviewCreated                 func(*Webview)
	OnNavigation                   func(*Webview, *url.URL) bool
	OnPageLoad                     func(*Webview, PageLoadPayload)
	OnEvent                        func(*AppHandle, RunEvent)
	ExtendAPI                      InvokeHandler
	OnDrop                         func(*AppHandle)
	// GlobalAPI is the api-iife.js of the plugin. It adds the plugin to window.__TAURI__ for app.withGlobalTauri. In Tauri
	// the build script of the plugin names the file, and generate_context! puts it into the application.
	GlobalAPI string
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

// A callback can remove another plugin in the snapshot. Compare identity
// as a new plugin may already have taken the same name.
func (s *pluginStore) registered(p *Plugin) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.entries, p)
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
	if script := p.InitializationScriptForVersion; script != nil && p.InitializationScript != nil {
		p.InitializationScript.Script = script(h.PluginVersion(p.Name))
	}
	if setup := p.Initialize; setup != nil {
		p.Initialize = nil
		config, e := serdejson.Marshal(h.Config().Plugins[p.Name])
		if e == nil {
			e = setup(h, json.RawMessage(config))
		}
		if e != nil {
			return &Error{Kind: ErrKindPluginInitialization, Arg0: p.Name, Arg1: e.Error(), Cause: e}
		}
	}
	h.core.mu.Lock()
	for scheme, handler := range p.protocols {
		h.core.protocols[scheme] = handler(h)
	}
	h.core.mu.Unlock()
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

func (m *AppManager) eventPlugin() (*Plugin, error) {
	return &Plugin{Name: "event", InitializationScript: &rt.InitializationScript{Script: event.PluginInitScript(m.listeners), ForMainFrameOnly: true}, ExtendAPI: func(i ipc.Invoke) bool {
		cmd := i.Message.Command()
		switch cmd {
		case "listen", "unlisten", "emit", "emit_to":
		default:
			return false
		}
		// Upstream tauri 2.12.7 src/event/plugin.rs declares listen, unlisten,
		// emit, and emit_to as async fn, which tauri-macros dispatches via
		// respond_async_serialized instead of synchronously on WebMessageReceived.
		i.Resolver.RespondAsyncSerialized(func() (ipc.InvokeResponseBody, *ipc.InvokeError) {
			item := ipc.CommandItem{Name: cmd, Message: &i.Message}
			arg := func(key string, dst any) *ipc.InvokeError {
				item.Key = key
				return ipc.CommandArgFromJSON(item, dst)
			}
			var n event.EventName
			var target event.EventTarget
			// Command arguments are visited in Rust declaration order.
			if cmd == "emit_to" {
				if err := arg("target", &target); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
			}
			if err := arg("event", &n); err != nil {
				return ipc.InvokeResponseBody{}, err
			}
			if cmd == "listen" {
				if err := arg("target", &target); err != nil {
					return ipc.InvokeResponseBody{}, err
				}
			}
			var e error
			var value any
			if cmd == "listen" || cmd == "unlisten" {
				w, ok := i.Message.Webview().(event.PluginWebview)
				if !ok {
					failed := ipc.InvokeErrorFromError(MissingSliceError{"webview event listeners"})
					return ipc.InvokeResponseBody{}, &failed
				}
				var id uint32
				if cmd == "listen" {
					if err := arg("handler", &id); err != nil {
						return ipc.InvokeResponseBody{}, err
					}
					value, e = event.PluginListen(w, n, target, event.CallbackFn(id))
				} else {
					if err := arg("eventId", &id); err != nil {
						return ipc.InvokeResponseBody{}, err
					}
					e = event.PluginUnlisten(w, n, id)
				}
			} else {
				item.Key = "payload"
				payload, ok, err := item.DeserializeOption()
				if !ok {
					payload = json.RawMessage("null")
				}
				if err != nil {
					failed := ipc.InvokeErrorFromError(err)
					return ipc.InvokeResponseBody{}, &failed
				}
				w, ok := i.Message.Webview().(*Webview)
				if !ok {
					failed := ipc.InvokeErrorFromError(MissingSliceError{"webview/mod.rs"})
					return ipc.InvokeResponseBody{}, &failed
				}
				if cmd == "emit" {
					e = w.app.Emit(string(n), payload)
				} else {
					e = w.app.EmitTo(target, string(n), payload)
				}
			}
			if e != nil {
				failed := ipc.InvokeErrorFromError(e)
				return ipc.InvokeResponseBody{}, &failed
			}
			body, err := ipc.MarshalIpcResponse(value)
			if err != nil {
				failed := ipc.InvokeErrorFromError(err)
				return ipc.InvokeResponseBody{}, &failed
			}
			return body, nil
		})
		return true
	}}, nil
}

// PluginBuilder consumes one owner at every setter. Plugin itself also models a
// handwritten implementation of the trait, which need not use the builder.
type PluginBuilder struct{ owner *atomic.Pointer[Plugin] }

func NewPluginBuilder(name string) *PluginBuilder {
	return ownPlugin(&Plugin{
		Name:           name,
		ExtendAPI:      func(ipc.Invoke) bool { return false },
		OnNavigation:   func(*Webview, *url.URL) bool { return true },
		OnPageLoad:     func(*Webview, PageLoadPayload) {},
		WindowCreated:  func(*Window) {},
		WebviewCreated: func(*Webview) {},
		OnEvent:        func(*AppHandle, RunEvent) {},
		protocols:      map[string]func(*AppHandle) rt.UriSchemeProtocolHandler{},
	})
}
func ownPlugin(p *Plugin) *PluginBuilder {
	b := &PluginBuilder{new(atomic.Pointer[Plugin])}
	b.owner.Store(p)
	return b
}

func (b *PluginBuilder) with(f func(*Plugin)) (*PluginBuilder, error) {
	p := b.owner.Swap(nil)
	if p == nil {
		return nil, errMoved
	}
	f(p)
	return ownPlugin(p), nil
}

func (b *PluginBuilder) TryBuild() (*Plugin, error) {
	p := b.owner.Swap(nil)
	if p == nil {
		return nil, errMoved
	}
	if p.Name == "core" || p.Name == "tauri" {
		return nil, fmt.Errorf("plugin uses reserved name: %s", p.Name)
	}
	return p, nil
}

func (b *PluginBuilder) Build() *Plugin {
	p, e := b.TryBuild()
	if e != nil {
		panic(e)
	}
	return p
}

func (b *PluginBuilder) JSInitScript(script string) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { v := mainScript(script); p.InitializationScript = &v })
}

func (b *PluginBuilder) JSInitScriptOnAllFrames(script string) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.InitializationScript = &rt.InitializationScript{Script: script} })
}

func (b *PluginBuilder) RegisterURISchemeProtocol(name string, f rt.UriSchemeProtocolHandler) (*PluginBuilder, error) {
	return b.registerProtocol(name, func(*AppHandle) rt.UriSchemeProtocolHandler { return f })
}

// RegisterAsynchronousURISchemeProtocol binds the protocol to the app
// that initializes this plugin, after its setup succeeds.
func (b *PluginBuilder) RegisterAsynchronousURISchemeProtocol(name string, f AsyncProtocol) (*PluginBuilder, error) {
	return b.registerProtocol(name, f.bind)
}

func (b *PluginBuilder) registerProtocol(name string, f func(*AppHandle) rt.UriSchemeProtocolHandler) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) {
		if p.protocols == nil {
			p.protocols = map[string]func(*AppHandle) rt.UriSchemeProtocolHandler{}
		}
		p.protocols[name] = f
	})
}

type PermissionState uint8

const (
	PermissionPrompt PermissionState = iota
	PermissionGranted
	PermissionDenied
	PermissionPromptWithRationale
)

func (p PermissionState) String() string {
	return [...]string{"prompt", "granted", "denied", "prompt-with-rationale"}[p]
}

func (p PermissionState) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }
func (p *PermissionState) UnmarshalJSON(data []byte) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	return p.UnmarshalTauriValue(ipc.JSONValue{Value: v})
}

func (p *PermissionState) UnmarshalTauriValue(value ipc.JSONValue) error {
	var s string
	if e := ipc.DecodeValue(value.Value, &s); e != nil {
		return e
	}
	for v := PermissionPrompt; v <= PermissionPromptWithRationale; v++ {
		if strings.ToLower(s) == v.String() {
			*p = v
			return nil
		}
	}
	return fmt.Errorf("unknown permission state '%s'", s)
}

func (b *PluginBuilder) Setup(f func(*AppHandle, json.RawMessage) error) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.Initialize = f })
}

func (b *PluginBuilder) OnNavigation(f func(*Webview, *url.URL) bool) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.OnNavigation = f })
}

func (b *PluginBuilder) OnPageLoad(f func(*Webview, PageLoadPayload)) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.OnPageLoad = f })
}

func (b *PluginBuilder) OnWindowReady(f func(*Window)) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.WindowCreated = f })
}

func (b *PluginBuilder) OnWebviewReady(f func(*Webview)) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.WebviewCreated = f })
}

func (b *PluginBuilder) OnEvent(f func(*AppHandle, RunEvent)) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.OnEvent = f })
}

func (b *PluginBuilder) OnDrop(f func(*AppHandle)) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.OnDrop = f })
}

func (b *PluginBuilder) InvokeHandler(f InvokeHandler) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) { p.ExtendAPI = f })
}

func copyPlugin(p *Plugin) Plugin {
	value := *p
	if script := p.InitializationScript; script != nil {
		v := *script
		value.InitializationScript = &v
	}
	return value
}

// PluginHandle is copied by value. The application remains shared.
type PluginHandle struct {
	name   string
	handle *AppHandle
}

func (p PluginHandle) App() *AppHandle     { return p.handle }
func (p PluginHandle) Clone() PluginHandle { return p }

type PluginAPI[C any] struct {
	PluginHandle
	config C
	raw    json.RawMessage
}

func (p *PluginAPI[C]) Config() *C { return &p.config }
func PluginScope[T any](p PluginHandle, decode ipc.ScopeObject[T]) (ipc.ScopeValue[T], error) {
	authority := p.handle.core.context.Authority
	if authority == nil {
		return ipc.ScopeValue[T]{}, MissingSliceError{"runtime authority"}
	}
	scope, e := ipc.ResolveGlobalScope(authority, &p.name, decode)
	return scope.ScopeValue, e
}

func PluginSetup[C any](b *PluginBuilder, setup func(*AppHandle, *PluginAPI[C]) error) (*PluginBuilder, error) {
	return b.with(func(p *Plugin) {
		name := p.Name
		p.Initialize = func(h *AppHandle, raw json.RawMessage) error {
			api := &PluginAPI[C]{PluginHandle: PluginHandle{name, h}, raw: raw}
			if err := ipc.NewInvokeResponseBodyJSON(string(raw)).DeserializeInto(&api.config); err != nil {
				return fmt.Errorf("Error deserializing 'plugins.%s' within your Tauri configuration: %w", name, err)
			}
			return setup(h, api)
		}
	})
}
