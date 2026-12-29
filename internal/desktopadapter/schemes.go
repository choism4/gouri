package desktopadapter

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tauri"
	portproto "github.com/choism4/gouri/internal/port/tauri/protocol"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// SchemeHandler has the signature of runtime.ProtocolHandlerFunc without
// importing the constructors that use this package.
type SchemeHandler func(context.Context, string, string, map[string]string, []byte) (int, map[string]string, []byte)

// AsyncSchemeHandler calls respond once, now or later and from any goroutine. Another call does nothing. The context
// ends with the window. On macOS the value at (*AsyncSchemeHandler)(nil) is the context of the pending
// request, for StopURLSchemeTask. The handler runs on the owner thread.
type AsyncSchemeHandler func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte))

// Later makes a handler that answers when it returns.
func (h SchemeHandler) Later() AsyncSchemeHandler {
	return func(ctx context.Context, method, uri string, headers map[string]string, body []byte, respond func(int, map[string]string, []byte)) {
		respond(h(ctx, method, uri, headers, body))
	}
}

// Schemes is one connection for Options.Connect. Public routing is supplied
// by publicassets so desktopadapter does not import a native runtime.
type Schemes struct {
	URISchemes map[string]tauri.AsyncProtocol
	DevMode    bool
	Handlers   map[string]SchemeHandler
	Async      map[string]AsyncSchemeHandler
	// Wrap changes the handlers of all schemes, before any window exists.
	Wrap   func(handlers map[string]AsyncSchemeHandler) error
	Static core.FSAssetProvider
	Parser scope.PathParser
	Asset  func(interface{ IsAllowed(string) bool }) SchemeHandler
	// RequestContext supplies the live window and committed page, if available.
	// The runtime argument identifies a webview, not necessarily its window.
	RequestContext func(webview string) (context.Context, error)
}

func (s Schemes) Connect(b *tauri.Builder, c *tauri.Context, app Application) (*tauri.Builder, error) {
	next := *c
	if s.Static != nil && s.Static.FS() != nil {
		next.Assets = staticAssets{s.Static, newPagePolicy(app)}
	}
	if err := configureFiles(&next, app, s.Parser); err != nil {
		return nil, err
	}
	later := map[string]bool{} // always on the owner thread
	for raw := range s.Async {
		later[strings.ToLower(strings.TrimSpace(raw))] = true
	}
	handlers, all := map[string]AsyncSchemeHandler{}, maps.Clone(s.Async)
	if all == nil {
		all = map[string]AsyncSchemeHandler{}
	}
	for raw, h := range s.Handlers {
		if all[raw] != nil {
			return nil, fmt.Errorf("duplicate or missing URI handler for %q", raw)
		}
		all[raw] = nil
		if h != nil {
			all[raw] = h.Later()
		}
	}
	for _, raw := range slices.Sorted(maps.Keys(all)) {
		name := strings.ToLower(strings.TrimSpace(raw))
		if err := validateScheme(name, c.Pattern.Schema); err != nil {
			return nil, err
		}
		if handlers[name] != nil || all[raw] == nil {
			return nil, fmt.Errorf("duplicate or missing URI handler for %q", name)
		}
		handlers[name] = all[raw]
	}
	enrich := func(label string, r http.Request[[]byte], base context.Context) (context.Context, error) {
		slot, _ := c.DocumentPolicy.(*policySlot)
		if slot != nil {
			if owner := slot.owner.Load(); owner != nil {
				return owner.schemeRequestContext(base, label, r, slot)
			}
		}
		return standaloneSchemeContext(base, label, r, slot, app), nil
	}
	if next.AssetProtocol != nil && handlers["asset"] == nil && s.URISchemes["asset"] == nil {
		if app.UseTauriOrigin {
			// Use translated tauri 2.12.7 src/protocol/asset.rs verbatim while
			// preserving desktopadapter's assetFiles/fileScope security border
			// (EvalSymlinks + scope.IsAllowed + scopedfile.Open).
			assetOpts := *next.AssetProtocol
			var err error
			b, err = b.PrepareWebviews(func(p *rt.PendingWebview, _ func() *tauri.Webview) {
				p.RegisterUriSchemeProtocol("asset", adaptPortAsset(assetOpts, app, p.WebviewAttributes.UseHTTPSScheme, s.RequestContext, enrich))
			})
			if err != nil {
				return nil, err
			}
		} else if s.Asset != nil {
			h := s.Asset(next.AssetProtocol.Scope)
			if h == nil {
				return nil, fmt.Errorf("missing asset handler")
			}
			handlers["asset"] = h.Later()
		}
	}
	if s.Wrap != nil {
		if err := s.Wrap(handlers); err != nil {
			return nil, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.URISchemes)) {
		if err := validateScheme(name, c.Pattern.Schema); err != nil {
			return nil, err
		}
		if handlers[name] != nil || s.URISchemes[name] == nil {
			return nil, fmt.Errorf("duplicate or missing URI handler for %q", name)
		}
		var err error
		b, err = b.RegisterAsynchronousURISchemeProtocol(name, s.URISchemes[name])
		if err != nil {
			return nil, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(handlers)) {
		var err error
		handler := handlers[name]
		if s.DevMode && !later[name] {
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
	if app.effectiveGOOS() == "windows" && !app.UseTauriOrigin {
		next.Schemes = slices.Sorted(maps.Keys(handlers))
	}
	*c = next
	return b, nil
}

func validateScheme(name, pattern string) error {
	if !validScheme(name) || name == "tauri" || name == "ipc" || name == "http" || name == "https" || name == "file" || name == "data" || name == "about" || strings.EqualFold(name, pattern) {
		return fmt.Errorf("invalid or reserved URI scheme %q", name)
	}
	return nil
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
	return adaptSchemeWithRequest(h.Later(), lookup, nil, schedule)
}

func adaptSchemeWithRequest(
	h AsyncSchemeHandler,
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
		headers, unique := uniqueHeaders(r.Headers)
		if !unique {
			reply(failure(400))
			return
		}
		method, uri, data := r.Method.String(), r.URI.String(), slices.Clone(r.Body)
		pending := ctx
		if onStop, ok := http.GetExtension[func(context.CancelFunc) func() bool](r.Extensions); ok {
			var cancel context.CancelFunc
			pending, cancel = context.WithCancel(ctx)
			ctx = context.WithValue(ctx, (*AsyncSchemeHandler)(nil), pending)
			unregister := onStop(cancel)
			send := reply
			reply = func(out http.Response[[]byte]) {
				unregister()
				cancel()
				send(out)
			}
		}
		var answered sync.Once
		answer := func(out http.Response[[]byte]) { answered.Do(func() { reply(out) }) }
		respond := func(status int, fields map[string]string, body []byte) {
			switch {
			case pending.Err() != nil:
				answer(failure(403))
				return
			case status < 100 || status > 999:
				answer(failure(500))
				return
			}
			b := http.NewResponseBuilder().Status(uint16(status))
			for _, k := range slices.Sorted(maps.Keys(fields)) {
				b.Header(k, fields[k])
			}
			res, err := http.BuildResponse(b, slices.Clone(body))
			if err != nil {
				res = failure(500)
			}
			answer(res)
		}
		run := func() {
			defer func() {
				if recover() != nil {
					answer(failure(500))
				}
			}()
			if pending.Err() != nil {
				answer(failure(403))
				return
			}
			h(ctx, method, uri, headers, data, respond)
		}
		if err := schedule(run); err != nil {
			answer(failure(500))
		}
	}
}

func adaptPortAsset(
	opts portproto.AssetOptions,
	app Application,
	https bool,
	lookup func(string) (context.Context, error),
	enrich func(string, http.Request[[]byte], context.Context) (context.Context, error),
) rt.UriSchemeProtocolHandler {
	opts.WindowOrigin = portproto.Origin("tauri", https, app.effectiveGOOS() == "windows")
	return func(label string, r http.Request[[]byte], reply func(http.Response[[]byte])) {
		var ctx context.Context
		if lookup != nil {
			ctx = requestContext(label, lookup)
			if ctx == nil || ctx.Err() != nil {
				reply(failure(403))
				return
			}
		}
		if enrich != nil {
			var err error
			ctx, err = enrich(label, r, ctx)
			if err != nil || ctx == nil || ctx.Err() != nil {
				reply(failure(403))
				return
			}
		}
		var scheme string
		if sc, ok := r.URI.Scheme(); ok {
			scheme = sc.String()
		}
		q := portproto.Request{
			Method: r.Method.String(),
			URI:    r.URI.String(),
			Scheme: scheme,
			Path:   r.URI.Path(),
			Body:   slices.Clone(r.Body),
		}
		if n := r.Headers.Len(); n > 0 {
			q.Headers = make([]portproto.Header, 0, n)
		}
		for name, value := range r.Headers.All() {
			q.Headers = append(q.Headers, portproto.Header{
				Name:  name.String(),
				Value: value.RawString(),
			})
		}
		go func() {
			out := failure(500)
			defer func() { _ = recover(); reply(out) }()
			if ctx != nil && ctx.Err() != nil {
				out = failure(403)
				return
			}
			resp := portproto.GetAssetResponse(q, opts)
			if ctx != nil && ctx.Err() != nil {
				out = failure(403)
				return
			}
			if resp.Status < 100 || resp.Status > 999 {
				return
			}
			b := http.NewResponseBuilder().Status(uint16(resp.Status))
			for _, h := range resp.Headers {
				b.Header(h.Name, h.Value)
			}
			if built, err := http.BuildResponse(b, slices.Clone(resp.Body)); err == nil {
				out = built
			}
		}()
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
