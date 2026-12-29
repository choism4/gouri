// Package publicassets binds the existing Gouri handlers to the desktop port.
// It sits outside desktopadapter because pkg/protocol imports the platform
// constructors, which may themselves import desktopadapter.
package publicassets

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"mime"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/protocol"
)

type Options struct {
	URISchemes map[string]tauri.AsyncProtocol
	DevMode    bool
	Scheme     string
	Provider   core.AssetProvider
	Handler    desktopadapter.SchemeHandler
	Extra      map[string]desktopadapter.SchemeHandler
	// Providers are those of the other schemes.
	Providers map[string]core.AssetProvider
	// Async has handlers that answer later, by scheme, instead of Handler and Extra.
	Async map[string]desktopadapter.AsyncSchemeHandler
	// Wrap changes the handlers of all schemes, before any window exists.
	Wrap func(app desktopadapter.Application, primary *protocol.Router, handlers map[string]desktopadapter.AsyncSchemeHandler) error
	// RouterOptions configures the default router. To supply an existing
	// router, pass it as Provider instead. Its routes stay intact.
	RouterOptions  []protocol.RouterOption
	Range          protocol.RangeConfig
	Parser         scope.PathParser
	RequestContext func(string) (context.Context, error)
}

func (o Options) primaryScheme() string {
	if name := strings.ToLower(strings.TrimSpace(o.Scheme)); name != "" {
		return name
	}
	return "gouri"
}

// answers says whether the application has a handler of its own for the primary scheme.
func (o Options) answers() bool { return o.Handler != nil || o.Async[o.primaryScheme()] != nil }

func (o Options) hasPrimary() bool {
	return o.answers() || o.Provider != nil || len(o.RouterOptions) > 0
}

// AppScheme supplies Settings.AppScheme before configuration is converted.
// A configured app already selects its first page independently of this flag.
func (o Options) AppScheme() bool {
	if o.primaryScheme() == "gouri" && o.hasPrimary() || o.Async["gouri"] != nil {
		return true
	}
	for name, h := range o.Extra {
		if strings.EqualFold(strings.TrimSpace(name), "gouri") && h != nil {
			return true
		}
	}
	return false
}

// Connect returns a hook for the desktop owner, before Builder.Build.
func Connect(o Options) func(*tauri.Builder, *tauri.Context, desktopadapter.Application) (*tauri.Builder, error) {
	o.Extra, o.Async, o.Providers = maps.Clone(o.Extra), maps.Clone(o.Async), maps.Clone(o.Providers)
	o.RouterOptions = slices.Clone(o.RouterOptions)
	return func(b *tauri.Builder, c *tauri.Context, app desktopadapter.Application) (*tauri.Builder, error) {
		s, primary, err := o.schemes(app)
		if err != nil {
			return nil, err
		}
		if o.Wrap != nil {
			s.Wrap = func(handlers map[string]desktopadapter.AsyncSchemeHandler) error {
				return o.Wrap(app, primary, handlers)
			}
		}
		return s.Connect(b, c, app)
	}
}

type route func(context.Context, string, string, map[string]string, []byte) *protocol.SchemeResponse

func adapt(f route) desktopadapter.SchemeHandler {
	return func(c context.Context, m, u string, h map[string]string, b []byte) (int, map[string]string, []byte) {
		r := f(c, m, u, h, b)
		if r == nil {
			return 500, nil, nil
		}
		return r.StatusCode, r.Headers, r.Data
	}
}

func (o Options) schemes(app desktopadapter.Application) (desktopadapter.Schemes, *protocol.Router, error) {
	s := desktopadapter.Schemes{URISchemes: o.URISchemes, DevMode: o.DevMode, Handlers: map[string]desktopadapter.SchemeHandler{}, Parser: o.Parser, RequestContext: o.RequestContext}
	s.Asset = func(scope interface{ IsAllowed(string) bool }) desktopadapter.SchemeHandler {
		return adapt(protocol.NewAssetHandler(scope).WithRangeConfig(o.Range).Handle)
	}
	name := o.primaryScheme()
	var policy string
	var opts []protocol.RouterOption
	if c := app.Config.App.Security.Csp; c != nil && c.IsPolicy {
		policy = c.Policy
		opts = append(opts, protocol.WithCSP(policy))
	}
	opts = append(opts, protocol.WithRangeConfig(o.Range))
	var configured core.AssetProvider
	if app.Assets != nil && (app.UseTauriOrigin || !(name == "gouri" && o.answers())) {
		configured = configuredFiles{protocol.NewFSAssetProvider(app.Assets, protocol.WithSPAFallback(true))}
		for k := range o.Extra {
			if !app.UseTauriOrigin && strings.EqualFold(strings.TrimSpace(k), "gouri") {
				configured = nil
			}
		}
		if !app.UseTauriOrigin && name != "gouri" && o.Async["gouri"] != nil {
			configured = nil
		}
	}
	p := o.Provider
	if p == nil && name == "gouri" {
		p = configured
	}
	r, existing := p.(*protocol.Router)
	if existing {
		if len(o.RouterOptions) != 0 {
			return s, nil, fmt.Errorf("cannot apply router options to an existing router")
		}
	} else {
		base := append(opts, protocol.WithAssetProvider(p))
		if _, ok := p.(configuredFiles); ok {
			base = append(base, protocol.WithBinaryAssetFallback())
		}
		r = protocol.NewRouter(append(base, o.RouterOptions...)...)
	}
	separate := app.UseTauriOrigin && name != "gouri" && name != "tauri"
	if !app.UseTauriOrigin || separate {
		if o.Handler != nil {
			s.Handlers[name] = o.Handler
		} else if o.answers() {
			// below, with the others
		} else if o.hasPrimary() || (name == "gouri" && configured != nil) {
			if existing {
				s.Handlers[name] = existingRouterHandler(r, policy)
			} else if len(o.RouterOptions) == 0 {
				s.Handlers[name] = routerHandler(r)
			} else {
				s.Handlers[name] = adapt(r.Handle)
			}
		}
		if !app.UseTauriOrigin && name != "gouri" && configured != nil {
			s.Handlers["gouri"] = routerHandler(protocol.NewRouter(append(opts, protocol.WithAssetProvider(configured), protocol.WithBinaryAssetFallback())...))
		}
	}
	static := r.Assets()
	if separate {
		static = configured
	}
	if provider, ok := static.(core.FSAssetProvider); ok {
		s.Static = provider
		if f, ok := provider.(configuredFiles); ok {
			s.Static = exactFS{f.FSAssetProvider}
		} else if f, ok := provider.(*protocol.FSAssetProvider); ok {
			s.Static = exactFS{f}
		}
	} else if o.Provider == nil && r.Assets() == nil {
		if configured != nil {
			s.Static = exactFS{configured.(configuredFiles).FSAssetProvider}
		}
	}
	for k, v := range o.Extra {
		if _, found := s.Handlers[k]; found {
			return s, nil, fmt.Errorf("duplicate URI scheme %q", k)
		}
		s.Handlers[k] = v
	}
	s.Async = map[string]desktopadapter.AsyncSchemeHandler{}
	for k, v := range o.Async {
		if app.UseTauriOrigin && k == name && (name == "gouri" || name == "tauri") {
			continue // as Handler
		}
		s.Async[k] = v
	}
	for k, p := range o.Providers {
		router, ok := p.(*protocol.Router)
		if ok {
			s.Handlers[k] = existingRouterHandler(router, policy)
			continue
		}
		router = protocol.NewRouter(append(slices.Clip(opts), protocol.WithAssetProvider(p))...)
		s.Handlers[k] = routerHandler(router)
	}
	return s, r, nil
}

// The manager has decoded the key already. FSAssetProvider takes a URL
// path, so escape literal percent signs, question marks and fragments.
type exactFS struct{ *protocol.FSAssetProvider }

func (f exactFS) ServeAsset(key string) ([]byte, string, error) {
	return f.FSAssetProvider.ServeAsset((&url.URL{Path: key}).EscapedPath())
}

// configuredFiles applies desktop defaults only to Config.Assets. Explicit
// providers keep complete control of their own MIME and cache metadata.
type configuredFiles struct{ *protocol.FSAssetProvider }

func (f configuredFiles) ServeAsset(name string) ([]byte, string, error) {
	key := (&url.URL{Path: name}).EscapedPath()
	body, typ, err := f.FSAssetProvider.ServeAsset(key)
	if err == nil {
		if info, e := fs.Stat(f.FS(), name); e == nil && info.Mode().IsRegular() {
			ext := path.Ext(name)
			if ext == "" || (strings.HasPrefix(path.Base(name), ".") && mime.TypeByExtension(ext) == "") {
				typ = "application/octet-stream"
			}
		}
	}
	return body, typ, err
}

// The same router may serve applications with different policies.
func existingRouterHandler(r *protocol.Router, policy string) desktopadapter.SchemeHandler {
	if policy == "" {
		return adapt(r.Handle)
	}
	return adapt(func(c context.Context, m, u string, h map[string]string, b []byte) *protocol.SchemeResponse {
		res := r.Handle(c, m, u, h, b)
		if res == nil || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(res.MimeType)), "text/html") {
			return res
		}
		for name := range res.Headers {
			if strings.EqualFold(name, "Content-Security-Policy") {
				return res
			}
		}
		headers := map[string]string{"Content-Security-Policy": policy}
		maps.Copy(headers, res.Headers)
		res.Headers = headers
		return res
	})
}

func routerHandler(r *protocol.Router) desktopadapter.SchemeHandler {
	h := adapt(r.Handle)
	if _, ok := r.Assets().(configuredFiles); !ok {
		return h
	}
	return func(c context.Context, m, u string, fields map[string]string, b []byte) (int, map[string]string, []byte) {
		status, headers, data := h(c, m, u, fields, b)
		// Only the implicit desktop provider uses this header set.
		if status == 404 {
			delete(headers, "Cache-Control")
		}
		if status == 200 || status == 206 {
			delete(headers, "X-Content-Type-Options")
			if status == 206 {
				delete(headers, "Content-Security-Policy")
			}
		}
		return status, headers, data
	}
}
