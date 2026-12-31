//go:build (darwin && !ios) || windows || (linux && !android)

package publicassets

import (
	"maps"
	"runtime"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/protocol"
)

var _ desktopapp.Serve = Serve

// Serve brings the content of the options of the platform packages into the port.
func Serve(c desktopapp.Content, app desktopadapter.Application) (desktopapp.Served, error) {
	return serve(c, app, runtime.GOOS)
}

func serve(c desktopapp.Content, app desktopadapter.Application, goos string) (desktopapp.Served, error) {
	o := Options{
		DevMode:        c.DevMode,
		Scheme:         primary(c),
		Providers:      maps.Clone(c.Providers),
		Async:          c.Handlers,
		URISchemes:     c.URISchemes,
		RequestContext: c.RequestContext,
	}
	o.Provider = o.Providers[o.Scheme]
	delete(o.Providers, o.Scheme)
	if o.Scheme == "gouri" {
		if c.Binaries != nil {
			o.RouterOptions = append(o.RouterOptions, protocol.WithBinaryRegistry(c.Binaries))
		}
		for _, root := range c.LocalRoots {
			o.RouterOptions = append(o.RouterOptions, protocol.WithLocalFileRoot(root))
		}
		if _, ok := o.Provider.(*protocol.Router); ok && o.RouterOptions != nil {
			o.Provider = struct{ core.AssetProvider }{o.Provider} // its files behind these options
		}
	}
	var served desktopapp.Served
	if goos == "linux" && !app.UseTauriOrigin && (o.AppScheme() || app.Assets != nil) {
		script, err := playMedia(&o, c)
		if err != nil {
			// Media then keeps its address, which WebKitGTK does not play. Everything else works.
			c.Logger.Error("media_loopback_unavailable", "error", err)
		} else if script != "" {
			served.InitScripts = []string{script}
		}
	}
	served.Connect = Connect(o)
	return served, nil
}

// primary is the scheme of the application's own pages: gouri, or else the first one with files.
func primary(c desktopapp.Content) string {
	if c.Providers["gouri"] != nil || c.Handlers["gouri"] != nil || c.Binaries != nil || len(c.LocalRoots) > 0 {
		return "gouri"
	}
	for _, name := range c.Order {
		if c.Providers[name] != nil {
			return name
		}
	}
	return "gouri"
}
