package desktopadapter

import (
	"context"
	"fmt"
	"maps"
	stdhttp "net/http"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// SchemeHandler has the signature of runtime.ProtocolHandlerFunc without
// importing the constructors that use this package.
type SchemeHandler func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte)

// Schemes is one connection for Options.Connect. Public routing is supplied
// by publicassets so desktopadapter does not import a native runtime.
type Schemes struct {
	DevMode  bool
	Handlers map[string]SchemeHandler
	Static   core.FSAssetProvider
	Parser   scope.PathParser
	Asset    func(interface{ IsAllowed(string) bool }) SchemeHandler
	// RequestContext supplies the live window and committed page, if available.
	// The runtime argument identifies a webview, not necessarily its window.
	RequestContext func(webview string) (context.Context, error)
}

func (s Schemes) Connect(b *tauri.Builder, c *tauri.Context, app Application) (*tauri.Builder, error) {
	next := *c
	if s.Static != nil && s.Static.FS() != nil {
		next.Assets = staticAssets{s.Static}
	}
	if err := configureFiles(&next, app, s.Parser); err != nil {
		return nil, err
	}
	handlers := map[string]SchemeHandler{}
	for _, raw := range slices.Sorted(maps.Keys(s.Handlers)) {
		name := strings.ToLower(strings.TrimSpace(raw))
		if !validScheme(name) || name == "tauri" || name == "ipc" || name == "http" || name == "https" || name == "file" || name == "data" || name == "about" || strings.EqualFold(name, c.Pattern.Schema) {
			return nil, fmt.Errorf("invalid or reserved URI scheme %q", raw)
		}
		if handlers[name] != nil || s.Handlers[raw] == nil {
			return nil, fmt.Errorf("duplicate or missing URI handler for %q", name)
		}
		handlers[name] = s.Handlers[raw]
	}
	if next.AssetProtocol != nil && s.Asset != nil && handlers["asset"] == nil {
		handlers["asset"] = s.Asset(next.AssetProtocol.Scope)
		if handlers["asset"] == nil {
			return nil, fmt.Errorf("missing asset handler")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(handlers)) {
		var err error
		handler := handlers[name]
		enrich := func(label string, r http.Request[[]byte], base context.Context) (context.Context, error) {
			slot, _ := c.DocumentPolicy.(*policySlot)
			if slot != nil {
				if owner := slot.owner.Load(); owner != nil {
					return owner.schemeRequestContext(base, label, r, slot)
				}
			}
			return standaloneSchemeContext(base, label, r, slot, app), nil
		}
		if s.DevMode {
			b, err = b.RegisterURISchemeProtocol(name, adaptSchemeWithRequest(handler, s.RequestContext, enrich, func(f func()) error { go f(); return nil }))
		} else {
			b, err = b.RegisterAsynchronousURISchemeProtocol(name, func(owner tauri.URISchemeContext, r http.Request[[]byte], reply tauri.URISchemeResponder) {
				dispatch := adaptSchemeWithRequest(handler, s.RequestContext, enrich, owner.AppHandle().RunOnMainThread)
				dispatch(owner.WebviewLabel(), r, func(res http.Response[[]byte]) { _ = reply.Respond(res) })
			})
		}
		if err != nil {
			return nil, err
		}
	}
	*c = next
	return b, nil
}

func validScheme(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c >= 'a' && c <= 'z' {
			continue
		}
		if i == 0 || !(c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// AdaptScheme binds the view identity before handing work to a goroutine.
// A failed handler still completes the native request exactly once.
func AdaptScheme(h SchemeHandler, lookup func(string) (context.Context, error)) rt.UriSchemeProtocolHandler {
	return adaptScheme(h, lookup, func(f func()) error { go f(); return nil })
}

// Bind before scheduling, and check again when the owner receives the task.
func adaptScheme(h SchemeHandler, lookup func(string) (context.Context, error), schedule func(func()) error) rt.UriSchemeProtocolHandler {
	return adaptSchemeWithRequest(h, lookup, nil, schedule)
}

func adaptSchemeWithRequest(
	h SchemeHandler,
	lookup func(string) (context.Context, error),
	enrich func(string, http.Request[[]byte], context.Context) (context.Context, error),
	schedule func(func()) error,
) rt.UriSchemeProtocolHandler {
	return func(label string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
		var ctx context.Context
		if lookup != nil {
			ctx = requestContext(label, lookup)
			if ctx == nil || ctx.Err() != nil {
				reply(failure(403))
				return
			}
		} else if enrich == nil {
			ctx = requestContext(label, nil)
		}
		if enrich != nil {
			var err error
			ctx, err = enrich(label, r, ctx)
			if err != nil || ctx == nil || ctx.Err() != nil {
				reply(failure(403))
				return
			}
		}
		headers := map[string]string{}
		for _, v := range r.Headers.Iter() {
			name := stdhttp.CanonicalHeaderKey(v.Name.String())
			if _, exists := headers[name]; exists {
				reply(failure(400))
				return
			}
			headers[name] = string(v.Value.Bytes())
		}
		method, uri, data := r.Method.String(), r.URI.String(), slices.Clone(r.Body)
		run := func() {
			out := failure(500)
			defer func() { _ = recover(); reply(out) }()
			if ctx.Err() != nil {
				out = failure(403)
				return
			}
			status, fields, body := h(ctx, method, uri, headers, data)
			if ctx.Err() != nil {
				out = failure(403)
				return
			}
			if status < 100 || status > 999 {
				return
			}
			b := http.NewResponseBuilder().Status(uint16(status))
			for _, k := range slices.Sorted(maps.Keys(fields)) {
				b.Header(k, fields[k])
			}
			if res, err := http.BuildResponse(b, slices.Clone(body)); err == nil {
				out = res
			}
		}
		if err := schedule(run); err != nil {
			reply(failure(500))
		}
	}
}

func failure(status uint16) http.Response[[]byte] {
	r := http.NewResponse([]byte(nil))
	r.Status, _ = http.StatusCodeFromUint16(status)
	return r
}

func requestContext(label string, lookup func(string) (context.Context, error)) context.Context {
	if lookup == nil {
		if label != "" {
			return ipc.WithWindowLabel(context.Background(), label)
		}
		return context.Background()
	}
	defer func() { _ = recover() }()
	ctx, err := lookup(label)
	if err != nil {
		return nil
	}
	return ctx
}
