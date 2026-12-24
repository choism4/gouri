// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from wry 0.57.4 src/android/binding.rs. JNI entry points and
// frame ownership are in the Android main package.
package android

import (
	"log/slog"
	"math"
	"slices"
	"strings"

	h "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// Only the opaque per-construction key crosses Kotlin. The application sees
// the logical ID, including after recreation. A key is never a JNI address.
func (p *MainPipe) lookup(key string) *binding {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.proxies {
		if b := r.instance; b != nil && !r.retiring && b.key == key && b.view == r.view {
			return b
		}
	}
	return nil
}

// RequestEnv is borrowed for one WebView interception. Each entry in a
// Java map is read in a nested frame. No Java objects enter the handler.
type RequestEnv interface {
	Call(Ref, string, string, ...Arg) (Value, error)
	Frame(func() error) error
	HeaderBytes(Ref) (string, error)
	Response(ResourceResponse) (Ref, error)
}
type ResourceResponse struct {
	MIME, Encoding *string
	Status         int
	Reason         string
	Headers        map[string]string
	Body           []byte
}

func (p *MainPipe) HandleRequest(e RequestEnv, key string, request Ref, documentStart bool) (Ref, error) {
	b := p.lookup(key)
	if b == nil {
		slog.Warn("wry: request for expired view")
		return 0, nil
	}
	uri, err := e.Call(request, "getUrl", "()Landroid/net/Uri;")
	if err != nil {
		return 0, err
	}
	url, err := e.Call(uri.Object, "toString", "()Ljava/lang/String;")
	if err != nil {
		return 0, err
	}
	method, err := e.Call(request, "getMethod", "()Ljava/lang/String;")
	if err != nil {
		return 0, err
	}
	builder := h.NewRequestBuilder().URI(url.Text).Method(method.Text)
	headers, err := e.Call(request, "getRequestHeaders", "()Ljava/util/Map;")
	if err != nil {
		return 0, err
	}
	entries, err := e.Call(headers.Object, "entrySet", "()Ljava/util/Set;")
	if err != nil {
		return 0, err
	}
	it, err := e.Call(entries.Object, "iterator", "()Ljava/util/Iterator;")
	if err != nil {
		return 0, err
	}
	for {
		more, err := e.Call(it.Object, "hasNext", "()Z")
		if err != nil {
			return 0, err
		}
		if more.Int == 0 {
			break
		}
		err = e.Frame(func() error {
			entry, err := e.Call(it.Object, "next", "()Ljava/lang/Object;")
			if err != nil {
				return err
			}
			read := func(name string) (string, error) {
				item, err := e.Call(entry.Object, name, "()Ljava/lang/Object;")
				if err != nil {
					return "", err
				}
				return e.HeaderBytes(item.Object)
			}
			name, err := read("getKey")
			if err != nil {
				return err
			}
			value, err := read("getValue")
			if err != nil {
				return err
			}
			n, ne := h.ParseHeaderName(name)
			v, ve := h.ParseHeaderValueBytes([]byte(value))
			if ne == nil && ve == nil {
				builder.HeaderValue(n, v)
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	req, err := h.BuildRequest(builder, []byte{})
	if err != nil {
		slog.Warn("wry: malformed resource request")
		return 0, nil
	}
	resp, ok := b.view.request(req, documentStart, InjectScriptsIntoHTML, b)
	if !ok {
		return 0, nil
	}
	response, ok := resourceResponse(resp)
	if !ok {
		return 0, nil
	}
	result, err := e.Response(response)
	if err != nil || p.lookup(key) != b {
		slog.Warn("wry: resource response failed or view expired")
		return 0, err
	}
	return result, nil
}

func resourceResponse(r wry.Response[[]byte]) (ResourceResponse, bool) {
	code := int(r.Status.Uint16())
	if code < 100 || code > 599 || code >= 300 && code <= 399 || int64(len(r.Body)) > math.MaxInt32 {
		slog.Warn("wry: refused resource response", "status", code, "bytes", len(r.Body))
		return ResourceResponse{}, false
	}
	reason, ok := r.Status.CanonicalReason()
	if !ok {
		reason = "OK"
	}
	out := ResourceResponse{Status: code, Reason: reason, Headers: map[string]string{}, Body: r.Body}
	if r.Headers == nil {
		return out, true
	}
	if ct, found := r.Headers.Get(contentType); found {
		value, err := ct.ToStr()
		if err != nil {
			slog.Warn("wry: invalid response Content-Type")
			return ResourceResponse{}, false
		}
		parts := strings.Split(strings.TrimSpace(value), ";")
		mime := strings.TrimSpace(parts[0])
		out.MIME = &mime
		for _, token := range parts[1:] {
			if encoding, yes := strings.CutPrefix(strings.TrimSpace(token), "charset="); yes {
				encoding, _, _ = strings.Cut(encoding, "=")
				out.Encoding = &encoding
				break
			}
		}
	}
	for _, entry := range r.Headers.Iter() {
		name := entry.Name.String()
		if name == "content-type" || name == "content-length" {
			continue
		}
		out.Headers[name], _ = entry.Value.ToStr()
	}
	return out, true
}

func (p *MainPipe) ShouldOverride(key, url string) (block bool) {
	defer func() {
		if recover() != nil {
			block = true
			slog.Error("wry: navigation handler panicked, blocking navigation")
		}
	}()
	b := p.lookup(key)
	return b != nil && b.view.attrs.NavigationHandler != nil && !b.view.attrs.NavigationHandler(url)
}
func (p *MainPipe) OnEval(key string, id int32, result string) bool {
	return p.CompleteEval(key, id, result)
}

// Extract the tuple from a page URL. Never turn a wildcard or userinfo into
// a WebViewCompat rule. Sender strings must also equal this tuple exactly.
func trustedOrigin(raw string) string {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return ""
	}
	authority, _, _ := strings.Cut(rest, "/")
	if i := strings.IndexAny(authority, "?#"); i >= 0 {
		authority = authority[:i]
	}
	if authority == "" || strings.ContainsAny(authority, "@*%\\\r\n\t") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme() != "http" && u.Scheme() != "https") || !u.HasHost() {
		return ""
	}
	return u.Origin().ASCIISerialization()
}

func (v *InnerWebView) senderOrigins() []string {
	var origins []string
	add := func(s string) {
		s = strings.TrimSuffix(s, "/")
		_, authority, ok := strings.Cut(s, "://")
		if !ok || strings.ContainsAny(authority, "/?#") {
			return
		}
		if origin := trustedOrigin(s); origin != "" && !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	for protocol := range v.attrs.CustomProtocols {
		// Register the local root even for HTML or a remote start page.
		add(wry.WorkAroundURIPrefix(v.scheme(), protocol) + "localhost")
		if v.attrs.URL != nil && wry.IsWorkAroundURI(*v.attrs.URL, v.scheme(), protocol) {
			origin := trustedOrigin(*v.attrs.URL)
			if u, err := url.Parse(origin); err == nil && strings.HasSuffix(u.HostStr(), ".localhost") {
				add(origin)
			}
		}
	}
	if asset := v.platform.AssetLoaderDomain; asset != nil {
		add("https://" + *asset)
	}
	for _, origin := range v.platform.IPCOrigins {
		add(origin)
	}
	slices.Sort(origins)
	return origins
}

// IPCOrigin transports exact, validated rules over a single JNI string.
// An HTTP authority cannot contain a literal newline.
func (p *MainPipe) IPCOrigin(key string) string {
	b := p.lookup(key)
	if b == nil || b.view.attrs.IPCHandler == nil {
		return ""
	}
	return strings.Join(b.view.origins, "\n")
}

// CommittedDocument is the provider snapshot captured at delivery. The full
// address includes any fragment that an HTTP request URI cannot carry.
type CommittedDocument struct {
	URL       string
	MainFrame bool
}

func (p *MainPipe) IPC(key, page, body, source string, main bool) bool {
	b := p.lookup(key)
	origin := strings.TrimSuffix(source, "/")
	if b == nil || !main || b.view.attrs.IPCHandler == nil || !slices.Contains(b.view.origins, origin) || trustedOrigin(page) != origin {
		slog.Warn("wry: IPC refused for frame, sender or expired view")
		return false
	}
	req, err := h.BuildRequest(h.NewRequestBuilder().URI(page).Header("origin", origin), body)
	if err != nil {
		slog.Warn("wry: invalid IPC request")
		return false
	}
	req.Extensions.Insert(CommittedDocument{URL: page, MainFrame: main})
	b.view.attrs.IPCHandler(req)
	return true
}
func (p *MainPipe) HandleReceivedTitle(key, title string) {
	if b := p.lookup(key); b != nil && b.view.attrs.DocumentTitleChangedHandler != nil {
		b.view.attrs.DocumentTitleChangedHandler(title)
	}
}
func (p *MainPipe) AssetLoaderDomain(key string) *string {
	if b := p.lookup(key); b != nil {
		return copyValue(b.view.platform.AssetLoaderDomain)
	}
	return nil
}
func (p *MainPipe) PageLoad(key, url string, event wry.PageLoadEvent) {
	if b := p.lookup(key); b != nil && b.view.attrs.OnPageLoadHandler != nil {
		b.view.attrs.OnPageLoadHandler(event, url)
	}
}
func (p *MainPipe) OnPermissionRequestNative(key, resource string) int {
	b := p.lookup(key)
	if b == nil || b.view.attrs.PermissionHandler == nil {
		return 0
	}
	kind := wry.PermissionKindOther
	switch resource {
	case "android.webkit.resource.AUDIO_CAPTURE":
		kind = wry.PermissionKindMicrophone
	case "android.webkit.resource.VIDEO_CAPTURE":
		kind = wry.PermissionKindCamera
	case "android.webkit.resource.PROTECTED_MEDIA_ID":
		kind = wry.PermissionKindMediaKeySystemAccess
	case "android.webkit.resource.MIDI_SYSEX":
		kind = wry.PermissionKindMidi
	}
	switch b.view.attrs.PermissionHandler(kind) {
	case wry.PermissionResponseAllow:
		return 1
	case wry.PermissionResponseDeny:
		return 2
	}
	return 0
}
func (p *MainPipe) OnGeolocationPermissionRequestNative(key string) bool {
	b := p.lookup(key)
	return b != nil && b.view.attrs.PermissionHandler != nil && b.view.attrs.PermissionHandler(wry.PermissionKindGeolocation) == wry.PermissionResponseDeny
}
