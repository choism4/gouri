// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/mod.rs.

package tauri

import (
	"crypto/rand"
	"encoding/binary"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

type AppManager struct {
	restart     atomic.Pointer[restartRequest]
	hooks       appHooks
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
	preparing   map[string]*viewIdentity
	profileDirs map[string]struct{} // Windows data directories, including closed webviews
	channels    *ipc.ChannelDataIpcQueue
	assetMime   tauriutils.MimeParser
	channelWire ipc.ChannelFormat
	legacyEmit  bool // Tauri 2.0 did not match AnyLabel listeners for targeted emits.
	interceptor ipc.ChannelInterceptorFn
	jobs        mainThreadJobs
}

// newAppManager is AppManager::with_handlers. Each instance has its own
// registries and isolation key, including when generated context is reused.
func newAppManager(ctx *Context, o *applicationOptions) (*AppManager, error) {
	context := *ctx
	ctx = &context
	if ctx.Pattern.Kind == PatternIsolation {
		key, err := GenerateIsolationKey()
		if err != nil {
			return nil, err
		}
		ctx.Pattern.Key = key
	}
	m := &AppManager{
		context: ctx, factory: o.factory, state: o.state,
		windows: map[string]*Window{}, webviews: map[string]*Webview{},
		listeners: event.NewListeners(), channels: ipc.NewChannelDataIpcQueue(),
		assetMime:   tauriutils.MimeParserForVersion(ctx.TauriDependencies["tauri/tauri-utils"]),
		channelWire: channelFormatForVersion(ctx.TauriCrateVersion),
		legacyEmit:  coreBefore(ctx.TauriCrateVersion, 1),
		key:         o.hooks.invokeKey, hooks: o.hooks, protocols: o.hooks.protocols,
		invoke: o.hooks.invoke, interceptor: o.hooks.interceptor,
	}
	m.plugins.entries = o.plugins.entries
	m.Menu.listeners = o.hooks.menu
	m.Tray.listeners = o.hooks.tray
	m.Menu.windows = make(map[string]func(*Window, MenuEvent))
	m.Menu.stash = make(map[string]*Menu)
	m.Tray.handlers = make(map[string]*trayListener)
	return m, nil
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
	return m.tauriProtocolURL(https, mappedScheme)
}

// The document URL gained an explicit root path in 2.13. Keep the
// serialized origin (including IPC and CORS headers) path-free.
func (m *AppManager) tauriProtocolURL(https, mapped bool) (*url.URL, error) {
	base := protocol.Origin("tauri", https, mapped)
	if coreAtLeast13(m.context.TauriCrateVersion) {
		base += "/"
	}
	return url.Parse(base)
}

func (m *AppManager) HasProtocol(scheme string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.protocols[scheme]
	return ok
}

func (m *AppManager) RunInvokeHandler(i ipc.Invoke) bool { return m.invoke != nil && m.invoke(i) }

// HasPlugin reports whether a plugin with the given name is registered in the manager.
func (m *AppManager) HasPlugin(name string) bool {
	for _, p := range m.plugins.snapshot() {
		if m.plugins.registered(p) && p.Name == name {
			return true
		}
	}
	return false
}

func (m *AppManager) ExtendAPI(name string, i ipc.Invoke) bool {
	for _, p := range m.plugins.snapshot() {
		if !m.plugins.registered(p) {
			continue
		}
		if p.Name == name {
			return p.ExtendAPI != nil && p.ExtendAPI(i)
		}
	}
	_ = i.Resolver.Reject("plugin " + name + " not found")
	return true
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
	if v := m.GetWebview(label); v != nil {
		m.closeWebview(v)
	}
}

// closeWebview forgets v, unless that happened already. Another webview that has the label by now
// stays as it is.
func (m *AppManager) closeWebview(v *Webview) {
	label := v.Label()
	m.mu.Lock()
	registered := m.webviews[label] == v
	if registered {
		delete(m.webviews, label)
	}
	m.mu.Unlock()
	if !registered {
		return
	}
	m.listeners.RemoveWebviewListeners(label)
	m.channels.RemoveWebviewEntries(label)
	if d := v.identity.known(); d != nil {
		d.Close()
	}
	v.table.CloseAll()
}

func (m *AppManager) OnWindowClose(label string) {
	if w := m.GetWindow(label); w != nil {
		m.closeWindow(w)
	}
}

// closeWindow forgets w with its menu and its webviews, unless that happened already.
// Another window that has the label by now stays as it is.
func (m *AppManager) closeWindow(w *Window) {
	w.releaseMenu() // before another window can have the label
	m.mu.Lock()
	registered := m.windows[w.Label()] == w
	if registered {
		delete(m.windows, w.Label())
	}
	m.mu.Unlock()
	if !registered {
		return
	}
	// The window listener retains its table through the final Destroyed event.
	for _, v := range m.Webviews() {
		if v.Window() == w {
			m.closeWebview(v)
		}
	}
}

func (m *AppManager) ConfiguredSecurityHeaders() []protocol.Header {
	var out []protocol.Header
	if h := m.context.Config.App.Security.Headers; h != nil {
		for _, v := range h.HeaderEntries() {
			out = append(out, protocol.Header{Name: v[0], Value: v[1]})
		}
	}
	return out
}

func decodeAssetPath(s string) string {
	s = strings.TrimSuffix(s, "/")
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, e := strconv.ParseUint(s[i+1:i+3], 16, 8); e == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	if b.Len() == 0 {
		return "index.html"
	}
	return strings.TrimPrefix(string([]rune(b.String())), "/")
}

func (m *AppManager) GetAsset(path string, https bool) (protocol.TauriAsset, error) {
	path = decodeAssetPath(path)
	assets := m.context.Assets
	if assets != nil {
		for _, candidate := range []string{path, path + ".html", path + "/index.html", "index.html"} {
			key := tauriutils.NewAssetKey(candidate)
			data, ok := assets.Get(key)
			if !ok {
				continue
			}
			out := protocol.TauriAsset{Bytes: slices.Clone(data)}
			if strings.HasSuffix(key.String(), ".html") {
				out.Bytes = []byte(string([]rune(string(out.Bytes))))
				if csp := m.csp(); csp != nil {
					out.Bytes, out.CSPHeader = m.setCSP(out.Bytes, *csp, assets.CspHashes(key), https)
				}
			}
			out.MimeType = m.assetMime.Parse(out.Bytes, path)
			return out, nil
		}
	}
	return protocol.TauriAsset{}, &Error{Kind: ErrKindAssetNotFound, Arg0: path}
}

func replaceWithCallback(original, pattern string, replacement func() string) string {
	var b strings.Builder
	if pattern == "" {
		for _, r := range original {
			b.WriteString(replacement())
			b.WriteRune(r)
		}
		b.WriteString(replacement())
		return b.String()
	}
	for {
		before, after, ok := strings.Cut(original, pattern)
		b.WriteString(before)
		if !ok {
			return b.String()
		}
		b.WriteString(replacement())
		original = after
	}
}

func (m *AppManager) csp() *tauriutils.Csp {
	sec := m.context.Config.App.Security
	if m.context.Dev && sec.DevCsp != nil {
		return sec.DevCsp
	}
	return sec.Csp
}

func (m *AppManager) setCSP(data []byte, csp tauriutils.Csp, hashes []tauriutils.CspHash, https bool) ([]byte, *string) {
	data, directives := m.applyCSP(data, csp, hashes)
	if p := m.context.Pattern; p.Kind == PatternIsolation {
		v := directives["default-src"]
		v.List = slices.Clone(v.List)
		v.Push(FormatRealSchema(p.Schema, https))
		directives["default-src"] = v
	}
	header := tauriutils.Csp{DirectiveMap: directives}.String()
	return data, &header
}

// applyCSP is common to main pages and the isolation iframe. Only an outer
// page needs to add the isolation URL to its default-src list.
func (m *AppManager) applyCSP(data []byte, csp tauriutils.Csp, hashes []tauriutils.CspHash) ([]byte, map[string]tauriutils.CspDirectiveSources) {
	directives := csp.ToDirectiveMap()
	// Tauri 2.13.1 generates one nonce per directive and per response.
	// Earlier versions issue a new value for each occurrence of a token.
	shared := coreAtLeast13Patch1(m.context.TauriCrateVersion)
	for _, pair := range [][2]string{{"script-src", tauriutils.ScriptNonceToken}, {"style-src", tauriutils.StyleNonceToken}} {
		d, token := pair[0], pair[1]
		if !m.context.Config.App.Security.DangerousDisableAssetCspModification.CanModify(d) {
			continue
		}
		var values []string
		var nonce string
		data = []byte(replaceWithCallback(string(data), token, func() string {
			if shared {
				if nonce == "" {
					var raw [16]byte
					rand.Read(raw[:])
					nonce = new(big.Int).SetBytes(raw[:]).String()
					values = append(values, "'nonce-"+nonce+"'")
				}
				return nonce
			}
			var raw [8]byte
			rand.Read(raw[:])
			n := strconv.FormatUint(binary.LittleEndian.Uint64(raw[:]), 10)
			values = append(values, "'nonce-"+n+"'")
			return n
		}))
		for _, h := range hashes {
			if h.Directive() == d {
				values = append(values, h.Hash())
			}
		}
		if len(values) > 0 {
			v := directives[d]
			v.List = slices.Clone(v.List)
			if !v.Contains("'self'") {
				v.Push("'self'")
			}
			v.Extend(values)
			directives[d] = v
		}
	}
	return data, directives
}
