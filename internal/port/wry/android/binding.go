// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from wry 0.57.4 src/android/binding.rs. JNI entry points and
// frame ownership are in the Android main package.
package android

import (
	"math"
	"strings"

	h "github.com/choism4/gouri/internal/port/http"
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
		return 0, err
	}
	return result, nil
}

func resourceResponse(r wry.Response[[]byte]) (ResourceResponse, bool) {
	code := int(r.Status.Uint16())
	if code < 100 || code > 599 || code >= 300 && code <= 399 || int64(len(r.Body)) > math.MaxInt32 {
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

func (p *MainPipe) ShouldOverride(key, url string) bool {
	b := p.lookup(key)
	return b != nil && b.view.attrs.NavigationHandler != nil && !b.view.attrs.NavigationHandler(url)
}
func (p *MainPipe) OnEval(key string, id int32, result string) bool {
	return p.CompleteEval(key, id, result)
}

// Only explicitly registered custom schemes and the configured asset loader
// establish a trusted origin. Never learn trust from a navigation or message.
func trustedOrigin(raw string) string {
	u, err := h.ParseURI(raw)
	if err != nil {
		return ""
	}
	s, _ := u.SchemeStr()
	a, ok := u.Authority()
	if !ok || (s != "https" && s != "http") || strings.ContainsAny(a.String(), "@*%\\") {
		return ""
	}
	return s + "://" + a.String()
}
func (p *MainPipe) IPCOrigin(key string) string {
	b := p.lookup(key)
	if b == nil || b.view.attrs.IPCHandler == nil {
		return ""
	}
	return b.view.origin
}
func (p *MainPipe) IPC(key, url, body, source string, main bool) bool {
	b := p.lookup(key)
	if b == nil || !main || b.view.origin == "" || strings.TrimSuffix(source, "/") != b.view.origin || trustedOrigin(url) != b.view.origin {
		return false
	}
	ipc := b.view.attrs.IPCHandler
	if ipc == nil {
		return false
	}
	req, err := h.BuildRequest(h.NewRequestBuilder().URI(url), body)
	if err != nil {
		return false
	}
	ipc(req)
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
