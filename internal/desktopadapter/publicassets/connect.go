// Package publicassets binds the existing Gouri handlers to the desktop port.
// It sits outside desktopadapter because pkg/protocol imports the platform
// constructors, which may themselves import desktopadapter.
package publicassets

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/scope"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/protocol"
)

type Options struct {
	Scheme   string
	Provider core.AssetProvider
	Handler  desktopadapter.SchemeHandler
	Extra    map[string]desktopadapter.SchemeHandler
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

func (o Options) hasPrimary() bool {
	return o.Handler != nil || o.Provider != nil || len(o.RouterOptions) > 0
}

// AppScheme supplies Settings.AppScheme before configuration is converted.
// A configured app already selects its first page independently of this flag.
func (o Options) AppScheme() bool {
	if o.primaryScheme() == "gouri" && o.hasPrimary() {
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
	o.Extra = maps.Clone(o.Extra)
	o.RouterOptions = slices.Clone(o.RouterOptions)
	return func(b *tauri.Builder, c *tauri.Context, app desktopadapter.Application) (*tauri.Builder, error) {
		s, err := o.schemes(app)
		if err != nil {
			return nil, err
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

func (o Options) schemes(app desktopadapter.Application) (desktopadapter.Schemes, error) {
	s := desktopadapter.Schemes{Handlers: map[string]desktopadapter.SchemeHandler{}, Parser: o.Parser, RequestContext: o.RequestContext}
	s.Asset = func(scope interface{ IsAllowed(string) bool }) desktopadapter.SchemeHandler {
		return adapt(protocol.NewAssetHandler(scope).WithRangeConfig(o.Range).Handle)
	}
	name := o.primaryScheme()
	var opts []protocol.RouterOption
	if c := app.Config.App.Security.Csp; c != nil && c.IsPolicy {
		opts = append(opts, protocol.WithCSP(c.Policy))
	}
	opts = append(opts, protocol.WithRangeConfig(o.Range))
	var configured core.AssetProvider
	if app.Assets != nil {
		configured = protocol.NewFSAssetProvider(app.Assets)
	}
	p := o.Provider
	if p == nil && name == "gouri" {
		p = configured
	}
	r, existing := p.(*protocol.Router)
	if existing {
		if len(o.RouterOptions) != 0 {
			return s, fmt.Errorf("cannot apply router options to an existing router")
		}
	} else {
		base := append(opts, protocol.WithAssetProvider(p))
		r = protocol.NewRouter(append(base, o.RouterOptions...)...)
	}
	if o.Handler != nil {
		s.Handlers[name] = o.Handler
	} else if o.hasPrimary() || (name == "gouri" && configured != nil) {
		s.Handlers[name] = adapt(r.Handle)
	}
	if name != "gouri" && configured != nil {
		s.Handlers["gouri"] = adapt(protocol.NewRouter(append(opts, protocol.WithAssetProvider(configured))...).Handle)
	}
	if provider, ok := r.Assets().(core.FSAssetProvider); ok {
		s.Static = provider
		if f, ok := provider.(*protocol.FSAssetProvider); ok {
			s.Static = exactFS{f}
		}
	} else if o.Provider == nil && r.Assets() == nil {
		if configured != nil {
			s.Static = exactFS{configured.(*protocol.FSAssetProvider)}
		}
	}
	for k, v := range o.Extra {
		if _, found := s.Handlers[k]; found {
			return s, fmt.Errorf("duplicate URI scheme %q", k)
		}
		s.Handlers[k] = v
	}
	return s, nil
}

// The manager has decoded the key already. FSAssetProvider takes a URL
// path, so escape literal percent signs, question marks and fragments.
type exactFS struct{ *protocol.FSAssetProvider }

func (f exactFS) ServeAsset(key string) ([]byte, string, error) {
	return f.FSAssetProvider.ServeAsset((&url.URL{Path: key}).EscapedPath())
}
