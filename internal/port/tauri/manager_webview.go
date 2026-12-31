// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri 2.12.7, src/manager/webview.rs.

package tauri

import (
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/dataurl"
	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri/event"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
	"github.com/choism4/gouri/internal/port/tauri/protocol"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/tauriutils/html2"
	"github.com/choism4/gouri/internal/port/url"
)

//go:embed scripts/*.js scripts/global/*.js.gz
var scripts embed.FS

func script(name string, pairs ...string) string {
	data, e := scripts.ReadFile("scripts/" + name + ".js")
	if e != nil {
		panic(e)
	}
	return strings.NewReplacer(pairs...).Replace(string(data))
}

func templateValue(s string) string {
	return ipc.EscapeJSONParse(serdejson.Quote(s), ipc.SerializeOptions{})
}

func mainScript(s string) rt.InitializationScript {
	return rt.InitializationScript{Script: s, ForMainFrameOnly: true}
}

func scriptOS() string {
	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "macos"
	}
	return templateValue(osName)
}

// documentMarker is where the key script gets the prefix of the webview, see ipc.Documents.
const documentMarker = "__GOURI_DOCUMENT_PREFIX__"

func defaultInvokeScript(key string) string {
	return script("ipc-protocol",
		"__RAW_process_ipc_message_fn__", script("process-ipc-message-fn"),
		"__TEMPLATE_os_name__", scriptOS(),
		"__TEMPLATE_fetch_channel_data_command__", templateValue(ipc.FetchChannelDataCommand),
		"__TEMPLATE_invoke_key__", templateValue(key),
	)
}

func (m *AppManager) initializationScripts(p *rt.PendingWebview, window string, documents *ipc.Documents) error {
	a := &p.WebviewAttributes
	osValue := scriptOS()
	scheme := "http"
	if a.UseHTTPSScheme {
		scheme = "https"
	}
	origin := ""
	if m.context.Pattern.Kind == PatternIsolation {
		origin = FormatRealSchema(m.context.Pattern.Schema, a.UseHTTPSScheme)
	}
	pattern, e := RenderPatternScript(PatternObjectFrom(&m.context.Pattern))
	if e != nil {
		return e
	}
	freeze := ""
	if m.context.Config.App.Security.FreezePrototype {
		freeze = script("freeze_prototype")
	}
	init := script("init",
		"__RAW_freeze_prototype__", freeze,
		"__RAW_pattern_script__", pattern,
		"__RAW_ipc_script__", script("ipc", "__TEMPLATE_isolation_origin__", templateValue(origin)),
		"__RAW_core_script__", script("core", "__TEMPLATE_os_name__", osValue, "__TEMPLATE_protocol_scheme__", templateValue(scheme)),
		"__RAW_event_initialization_script__", event.EventInitializationScript(m.listeners.FunctionName(), m.listeners.ListenersObjectName()),
	)
	// Only adapt the built-in invoke script. A replacement belongs to the
	// app, and an appended fragment may contain the same words as the
	// built-in transport. Join the suffix verbatim after adaptation.
	invoke := m.hooks.script
	if !m.hooks.customInvoke {
		invoke = strings.Replace(invoke, documentMarker, documents.Prefix(), 1)
		if host := m.context.DesktopIPC; host != nil && m.context.Pattern.Kind != PatternIsolation {
			invoke, e = host.KeyScript(invoke, a.UseHTTPSScheme)
			if e != nil {
				return e
			}
		}
	}
	keyScript := mainScript(invoke + m.hooks.scriptSuffix)
	keyScript.InvokeKeyScript = true
	out := []rt.InitializationScript{mainScript(marker), keyScript, mainScript(fmt.Sprintf(metadata, serdejson.Quote(window), serdejson.Quote(p.Label))), mainScript(init)}
	out = append(out, m.plugins.scripts()...)
	if origin != "" {
		out = append(out, mainScript(script("isolation", "__TEMPLATE_isolation_src__", templateValue(origin), "__TEMPLATE_style__", templateValue("#__tauri_isolation__ { display: none !important }"))))
	}
	for _, s := range m.context.GlobalScripts {
		out = append(out, mainScript(s))
	}
	if policy := m.context.DocumentPolicy; policy != nil {
		a.InitializationScripts = policy.Scripts(window, p.Label, out, a.InitializationScripts)
	} else {
		a.InitializationScripts = append(out, a.InitializationScripts...)
	}
	return nil
}

const mappedScheme = runtime.GOOS == "windows" || runtime.GOOS == "android"
const mobileOS = runtime.GOOS == "android" || runtime.GOOS == "ios"

func windowOrigin(u *url.URL, https bool) string {
	if u.Scheme() == "data" {
		return "null"
	}
	if mappedScheme && u.Scheme() != "https" && u.Scheme() != "http" {
		return protocol.Origin(u.Scheme(), https, true)
	}
	if !u.HasHost() {
		return "null"
	}
	s := u.Scheme() + "://" + u.HostStr()
	if port, ok := u.Port(); ok {
		s += fmt.Sprintf(":%d", port)
	}
	return s
}

func (m *AppManager) resolveURL(a *rt.WebviewAttributes) (*url.URL, error) {
	base, e := m.AppURL(a.UseHTTPSScheme)
	if e != nil {
		return nil, e
	}
	proxy := mobileOS && m.context.Dev
	if a.URL.Kind == tauriutils.WebviewUrlApp {
		if proxy && isLocalNetworkURL(base) {
			base, _ = m.tauriProtocolURL(false, false)
		}
		if a.URL.Value == "index.html" {
			return base, nil
		}
		return base.Join(a.URL.Value)
	}
	u, e := url.Parse(a.URL.Value)
	if e != nil {
		return nil, e
	}
	if a.URL.Kind == tauriutils.WebviewUrlExternal && proxy && isLocalNetworkURL(u) && windowOrigin(base, false) == windowOrigin(u, false) {
		return m.tauriProtocolURL(false, false)
	}
	return u, nil
}

// prepareDataURL follows manager/webview.rs. The MIME type alone does not
// decide whether a data URL needs the document's content security policy.
func (m *AppManager) prepareDataURL(u *url.URL) error {
	if !m.context.WebviewDataURL {
		return &Error{Kind: ErrKindInvalidWebviewUrl, Arg0: "data URLs are not supported without the `webview-data-url` feature."}
	}
	csp := m.csp()
	if csp == nil {
		return nil
	}
	d, err := dataurl.Process(u.String())
	if err != nil {
		return nil
	}
	b, err := d.Decode()
	if err != nil {
		return &Error{Kind: ErrKindInvalidWebviewUrl, Arg0: err.Error()}
	}
	src := html2.FromUTF8Lossy(b)
	if !strings.Contains(src, "<") || !strings.Contains(src, ">") {
		return nil
	}
	doc, err := html2.ParseDoc(src)
	if err != nil {
		return &Error{Kind: ErrKindInvalidWebviewUrl, Arg0: err.Error()}
	}
	html2.InjectCSP(doc, csp.String())
	u.SetPath("text/html," + string(html2.SerializeDoc(doc)))
	return nil
}

// A pending callback knows its generation before a dispatcher exists.
// Keep only this token, not the native view, in long-lived handlers.
type viewIdentity struct {
	documents *ipc.Documents // nil for a view that was not prepared
	_         byte           // so that two of them never share an address
}

func viewDocuments(v ipc.ProtocolView) *ipc.Documents {
	if w, ok := v.(*Webview); ok {
		return w.identity.known()
	}
	return nil
}

func (id *viewIdentity) known() *ipc.Documents {
	if id == nil {
		return nil
	}
	return id.documents
}

func (m *AppManager) viewLookup(label string, id *viewIdentity) func() *Webview {
	return func() *Webview {
		v := m.GetWebview(label)
		if id == nil || v == nil || v.identity != id {
			return nil
		}
		return v
	}
}

func (m *AppManager) cancelView(label string, id *viewIdentity) {
	m.mu.Lock()
	abandoned := m.preparing[label] == id
	if abandoned {
		delete(m.preparing, label)
	}
	m.mu.Unlock()
	if d := id.known(); abandoned && d != nil {
		d.Close()
	}
}

func (m *AppManager) PrepareWebview(owner Manager, p *rt.PendingWebview, windowLabel string) error {
	return m.prepareWebview(owner, p, windowLabel, new(viewIdentity))
}
func (m *AppManager) prepareWebview(owner Manager, p *rt.PendingWebview, windowLabel string, id *viewIdentity) error {
	if m.GetWebview(p.Label) != nil {
		return &Error{Kind: ErrKindWebviewLabelAlreadyExists, Arg0: p.Label}
	}
	a := &p.WebviewAttributes
	u, e := m.resolveURL(a)
	if e != nil {
		return e
	}
	if u.Scheme() == "data" {
		if err := m.prepareDataURL(u); err != nil {
			return err
		}
	}
	p.URL = u.String()
	if runtime.GOOS == "android" {
		created := m.context.AndroidWebviewCreated
		if created == nil {
			created = androidWebviewCreated
		}
		p.WithOnWebviewCreated(created)
	}
	id.documents = ipc.NewDocuments(p.Label)
	id.documents.WebKitGTK = runtime.GOOS == "linux"
	label, lookup := p.Label, m.viewLookup(p.Label, id)
	id.documents.OnEnd(func() {
		if lookup() != nil {
			m.channels.DropWebviewEntries(label)
		}
	})
	if e = m.initializationScripts(p, windowLabel, id.documents); e != nil {
		return e
	}
	if e = m.prepareBoundProtocols(p, u, id); e != nil {
		return e
	}
	m.prepareBoundHooks(p, id)
	if f := m.hooks.prepare; f != nil {
		f(p, m.viewLookup(p.Label, id))
	}
	p.Extension.Wry058 = coreAtLeast13(m.context.TauriCrateVersion)
	if a.DataDirectory == nil && (runtime.GOOS == "linux" || runtime.GOOS == "windows") {
		dir, e := owner.AppHandle().Path().AppLocalDataDir()
		if e == nil {
			a.DataDirectory = &dir
		} else {
			slog.Error("failed to resolve the app local data directory, the webview falls back to its default data directory", "error", e)
		}
	}
	if d := a.DataDirectory; d != nil {
		if _, e := os.Stat(*d); e != nil {
			if e = os.MkdirAll(*d, 0777); e != nil {
				return e
			}
		}
	}
	if !mobileOS && runtime.GOOS != "windows" && a.ZoomHotkeysEnabled {
		osName := runtime.GOOS
		if osName == "darwin" {
			osName = "macos"
		}
		a.InitializationScripts = append(a.InitializationScripts, mainScript(script("zoom-hotkey", "__TEMPLATE_os_name__", templateValue(osName))))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.preparing == nil {
		m.preparing = make(map[string]*viewIdentity)
	}
	if m.preparing[p.Label] != nil || m.webviews[p.Label] != nil {
		return &Error{Kind: ErrKindWebviewLabelAlreadyExists, Arg0: p.Label}
	}
	if runtime.GOOS == "windows" && a.DataDirectory != nil {
		if m.profileDirs == nil {
			m.profileDirs = make(map[string]struct{})
		}
		m.profileDirs[*a.DataDirectory] = struct{}{}
	}
	m.preparing[p.Label] = id
	return nil
}

func (m *AppManager) prepareHooks(p *rt.PendingWebview) {
	var id *viewIdentity
	if v := m.GetWebview(p.Label); v != nil {
		id = v.identity
	}
	m.prepareBoundHooks(p, id)
}
func (m *AppManager) prepareBoundHooks(p *rt.PendingWebview, id *viewIdentity) {
	lookup := m.viewLookup(p.Label, id)
	nav, page, perm := p.NavigationHandler, p.OnPageLoadHandler, p.PermissionRequestHandler
	p.NavigationHandler = func(u *url.URL) bool {
		if pat := m.context.Pattern; pat.Kind == PatternIsolation && u.Scheme() == pat.Schema && u.HostStr() == IsolationIframeSrcDomain {
			return true
		}
		if nav != nil && !nav(u) {
			return false
		}
		if w := lookup(); w != nil {
			for _, plugin := range m.plugins.snapshot() {
				if !m.plugins.registered(plugin) {
					continue
				}
				if plugin.OnNavigation != nil && !plugin.OnNavigation(w, u) {
					return false
				}
			}
		}
		return true
	}
	p.OnPageLoadHandler = func(u *url.URL, e rt.PageLoadEvent) {
		if d := id.known(); d != nil && e == rt.PageLoadEventStarted {
			d.Commit(u) // the systems report it with the commit
		}
		if w := lookup(); w != nil {
			payload := PageLoadPayload{u, e}
			if f := m.hooks.page; f != nil {
				f(w, payload)
			}
			for _, plugin := range m.plugins.snapshot() {
				if !m.plugins.registered(plugin) {
					continue
				}
				if plugin.OnPageLoad != nil {
					plugin.OnPageLoad(w, payload)
				}
			}
		}
		if page != nil {
			page(u, e)
		}
	}
	if perm != nil || m.hooks.permission != nil {
		p.PermissionRequestHandler = func(kind rt.PermissionKind) rt.PermissionResponse {
			if perm != nil {
				if v := perm(kind); v != rt.PermissionResponseDefault {
					return v
				}
			}
			if w := lookup(); w != nil && m.hooks.permission != nil {
				return m.hooks.permission(w, kind)
			}
			return rt.PermissionResponseDefault
		}
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "ios") && p.OnWebContentProcessTerminateHandler == nil && m.hooks.terminated != nil {
		p.OnWebContentProcessTerminateHandler = func() {
			if w := lookup(); w != nil {
				m.hooks.terminated(w)
			}
		}
	}
}

func protocolRequest(r http.Request[[]byte]) protocol.Request {
	scheme, _ := r.URI.SchemeStr()
	q := protocol.Request{Method: r.Method.String(), URI: r.URI.String(), Scheme: scheme, Path: r.URI.Path(), Body: r.Body}
	if n := r.Headers.Len(); n > 0 {
		q.Headers = make([]protocol.Header, 0, n)
	}
	for name, value := range r.Headers.All() {
		q.Headers = append(q.Headers, protocol.Header{Name: name.String(), Value: value.RawString()})
	}
	return q
}

func runtimeResponse(v protocol.Response) http.Response[[]byte] {
	r := http.NewResponse(v.Body)
	r.Status, _ = http.StatusCodeFromUint16(uint16(v.Status))
	for _, pair := range v.Headers {
		n, e := http.ParseHeaderName(pair.Name)
		x, err := http.ParseHeaderValue(pair.Value)
		if e == nil && err == nil {
			r.Headers.Append(n, x)
		}
	}
	return r
}

func (m *AppManager) prepareProtocols(p *rt.PendingWebview, u *url.URL) error {
	var id *viewIdentity
	if v := m.GetWebview(p.Label); v != nil {
		id = v.identity
	}
	return m.prepareBoundProtocols(p, u, id)
}

func (m *AppManager) prepareBoundProtocols(p *rt.PendingWebview, u *url.URL, id *viewIdentity) error {
	labelForView := p.Label
	lookup := m.viewLookup(labelForView, id)
	m.mu.RLock()
	custom := maps.Clone(m.protocols)
	m.mu.RUnlock()
	for k, v := range custom {
		p.RegisterUriSchemeProtocol(k, v)
	}
	https := p.WebviewAttributes.UseHTTPSScheme
	origin := windowOrigin(u, https)
	if slices.Contains(m.context.Schemes, u.Scheme()) {
		origin = u.Scheme() + "://" + u.HostStr()
	}
	transport := ipc.Protocol{JSONCommands: m.context.JSONCommands, JSONFeatures: m.context.JSONFeatures, Policy: m.context.DocumentPolicy, WebKitGTK: runtime.GOOS == "linux", Authority: m.context.Authority, InvokeKey: m.key, Apple: runtime.GOOS == "darwin" || runtime.GOOS == "ios", Debug: m.context.Dev, Documents: viewDocuments, Lookup: func(label string) ipc.ProtocolView {
		w := lookup()
		if label != labelForView || w == nil {
			return nil
		}
		v, ok := any(w).(ipc.ProtocolView)
		if !ok {
			slog.Error("webview lacks ipc.ProtocolView")
			return nil
		}
		return v
	}}
	if pat := m.context.Pattern; pat.Kind == PatternIsolation {
		provider, ok := pat.Assets.(protocol.IsolationProvider)
		if page, embedded := pat.Assets.(*isolationPage); embedded && page != nil {
			provider, ok = isolationProvider{m, page}, true
		}
		if !ok || pat.CryptoKeys == nil || len(pat.CryptoKeys.AESGCMKey) != 32 {
			return fmt.Errorf("invalid isolation assets or key")
		}
		key := [32]byte(pat.CryptoKeys.AESGCMKey)
		transport.Isolation = &key
		p.RegisterUriSchemeProtocol(pat.Schema, func(_ string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
			reply(runtimeResponse(protocol.GetIsolationResponse(provider, pat.Schema, key, origin, https, mappedScheme, protocolRequest(r))))
		})
	}
	// On Linux the webviews of a context share the handlers of the first one, so this one finds the
	// view when it is asked. The value of the document proves that it is that very view.
	shared := transport
	shared.Lookup = func(label string) ipc.ProtocolView {
		if w := m.GetWebview(label); w != nil {
			return w
		}
		return nil
	}
	tauriMode := false
	if host := m.context.DesktopIPC; host != nil && !m.hooks.customInvoke && m.context.Pattern.Kind != PatternIsolation {
		if t, ok := host.(interface{ UseTauriOrigin() bool }); ok && t.UseTauriOrigin() {
			tauriMode = true
		} else {
			p.RegisterUriSchemeProtocol("gouri", host.Scheme(shared, custom["gouri"]))
		}
	}
	if _, ok := custom["tauri"]; !ok {
		handler := p.WebResourceRequestHandler
		p.WebResourceRequestHandler = nil
		proxy := mobileOS && m.context.Dev
		var provider protocol.TauriAssetProvider = m
		if mobileOS && m.context.Dev {
			server, err := newDevServer(m, origin)
			if err != nil {
				return err
			}
			provider = server
		}
		tauriHandler := func(_ string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
			go func() {
				res := protocol.GetTauriResponse(provider, origin, proxy, nil, protocolRequest(r))
				out := runtimeResponse(res)
				if handler != nil && out.Status.Uint16() != 500 {
					handler(r, &out)
				}
				reply(out)
			}()
		}
		if tauriMode {
			tauriHandler = m.context.DesktopIPC.Scheme(shared, tauriHandler)
		}
		p.RegisterUriSchemeProtocol("tauri", tauriHandler)
	}
	if m.context.Config.App.Security.AssetProtocol.Enable && m.context.AssetProtocol == nil && custom["asset"] == nil {
		return MissingSliceError{"enabled asset protocol"}
	}
	if options := m.context.AssetProtocol; options != nil && custom["asset"] == nil {
		opt := *options
		if opt.Scope == nil || opt.FS == nil || opt.Mime == nil {
			return MissingSliceError{"asset protocol scope, file system or MIME parser"}
		}
		opt.WindowOrigin = origin
		p.RegisterUriSchemeProtocol("asset", func(_ string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
			go func() { reply(runtimeResponse(protocol.GetAssetResponse(protocolRequest(r), opt))) }()
		})
	}
	if _, ok := custom["ipc"]; !ok {
		p.RegisterUriSchemeProtocol("ipc", shared.GetOwned())
	}
	receive := transport.MessageHandler()
	p.IpcHandler = func(d rt.DetachedWebview, r http.Request[string]) {
		if d := id.known(); d != nil {
			sender, _ := http.GetExtension[rt.CommittedSender](r.Extensions)
			if d.Announce(sender, r.Body) {
				return
			}
		}
		receive(d.Label, r)
	}
	return nil
}

func (m *AppManager) AttachWebview(w *Window, d rt.DetachedWebview, https bool) (*Webview, error) {
	if runtime.GOOS == "ios" && m.context.IOSWebviewCreated == nil && m.context.IOS == nil && defaultIOSBridge() == nil {
		return nil, MissingSliceError{"iOS on_webview_created"}
	}
	v, e := newWebview(w, d, https)
	if e != nil {
		return nil, e
	}
	if err := m.publishWebview(v); err != nil {
		v.table.CloseAll()
		return nil, err
	}
	return v, nil
}

func (m *AppManager) publishWebview(w *Webview) error {
	owner := w.Window()
	if owner.isClosed() || m.GetWindow(owner.Label()) != owner {
		return errors.New("window closed before webview attachment")
	}
	w.Dispatcher().OnWebviewEvent(func(e WebviewEvent) {
		if !w.IsRegistered() {
			return
		}
		if v, ok := e.(rt.WebviewEventDragDrop); ok {
			name, data := m.dragPayload(v.Event, false)
			_ = w.EmitFilter("tauri://"+name, data, func(t event.EventTarget) bool {
				return t.Label == w.Label() && (t.Kind == event.TargetWebview || t.Kind == event.TargetWebviewWindow)
			})
		}
		for _, f := range m.hooks.views {
			f(w, e)
		}
	})
	m.mu.Lock()
	if m.windows[owner.Label()] != owner || m.webviews[w.Label()] != nil {
		m.mu.Unlock()
		return errors.New("window or webview changed during attachment")
	}
	if id := m.preparing[w.Label()]; id != nil {
		w.identity = id
		delete(m.preparing, w.Label())
	}
	if host := m.context.DesktopIPC; host != nil {
		w.OnDocumentEnd(func() { host.DocumentEnd(w) })
	}
	m.webviews[w.Label()] = w
	m.mu.Unlock()
	_ = w.Dispatcher().RunOnMainThread(func() {
		for _, p := range m.plugins.snapshot() {
			if !w.IsRegistered() || owner.isClosed() {
				return
			}
			if !m.plugins.registered(p) {
				continue
			}
			if p.WebviewCreated != nil {
				p.WebviewCreated(w)
			}
		}
	})
	if owner.isClosed() || m.GetWindow(owner.Label()) != owner || !w.IsRegistered() {
		m.closeWebview(w)
		return errors.New("window or webview closed in ready hook")
	}
	if runtime.GOOS == "ios" {
		var err error
		if created := m.context.IOSWebviewCreated; created != nil {
			err = w.Dispatcher().WithWebview(created)
		} else {
			err = iosWebviewCreated(w, w.AppHandle().iosBridge())
		}
		if err != nil {
			m.closeWebview(w)
			return err
		}
	}
	_ = w.Emit("tauri://webview-created", map[string]string{"label": w.Label()})
	return nil
}

const marker = `
        Object.defineProperty(window, 'isTauri', {
          value: true,
        });

        if (!window.__TAURI_INTERNALS__) {
          Object.defineProperty(window, '__TAURI_INTERNALS__', {
            value: {
              plugins: {}
            }
          })
        }
      `
const metadata = `
          Object.defineProperty(window.__TAURI_INTERNALS__, 'metadata', {
            value: {
              currentWindow: { label: %s },
              currentWebview: { label: %s }
            }
          })
        `

func (m *AppManager) EvalScriptAll(s string) error {
	for _, w := range m.Webviews() {
		if e := w.Eval(s); e != nil {
			return e
		}
	}
	return nil
}

func isLocalNetworkURL(u *url.URL) bool {
	host, ok := u.Host()
	return ok && (host.Kind == url.HostIPv4 || host.Kind == url.HostIPv6 || host.Kind == url.HostDomain && host.Domain == "localhost")
}

func androidWebviewCreated(ctx rt.CreationContext) error {
	c, err := borrowAndroid(ctx.Env, ctx.Activity, ctx.Webview)
	if err != nil {
		return err
	}
	if c.view == 0 {
		return MissingSliceError{"Android webview at creation"}
	}
	return c.managerCall("onWebViewCreated", "(Landroid/webkit/WebView;)V", pluginArg{Object: c.view})
}

func iosWebviewCreated(w *Webview, bridge IOSBridge) error {
	if bridge == nil {
		return MissingSliceError{"iOS on_webview_created"}
	}
	done := make(chan error, 1)
	if err := w.WithWebview(func(v PlatformWebview) {
		err := bridge.OnWebviewCreated(v.Inner, v.ViewController)
		if err != nil {
			slog.Error("iOS on_webview_created failed", "error", err)
		}
		done <- err
	}); err != nil {
		return err
	}
	// WithWebview may enqueue this callback on the same UI loop. As in
	// Rust, attaching must not wait for that queue to run. A queued native
	// error is reported by the callback, an inline error also reaches the caller.
	select {
	case err := <-done:
		return err
	default:
		return nil
	}
}
