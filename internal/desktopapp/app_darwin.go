//go:build darwin && !ios

package desktopapp

import (
	"fmt"

	pureobjc "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry/wkwebview"
	"github.com/choism4/gouri/pkg/core"
)

type platform = desktopadapter.DarwinApp

// SchemeTask is one request for a custom URL scheme. The first answer counts.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
	// Raw is 0. It was the WKURLSchemeTask, which the runtime keeps to itself.
	Raw() pureobjc.ID
}

func (t *schemeTask) Raw() pureobjc.ID { return 0 }

// ActivationPolicy says how the application appears in the Dock and the menu bar.
type ActivationPolicy uintptr

const (
	// ActivationPolicyRegular is an ordinary application.
	ActivationPolicyRegular ActivationPolicy = 0
	// ActivationPolicyAccessory has windows but neither a Dock icon nor a menu bar.
	ActivationPolicyAccessory ActivationPolicy = 1
	// ActivationPolicyProhibited has no user interface.
	ActivationPolicyProhibited ActivationPolicy = 2
)

// WithActivationPolicy sets the policy that the application starts with.
func WithActivationPolicy(policy ActivationPolicy) Option {
	v := int(policy)
	return func(a *App) { a.set.activation = &v }
}

// ActivationPolicy returns the current policy.
func (a *App) ActivationPolicy() ActivationPolicy {
	return ActivationPolicy(a.platform.ActivationPolicy())
}

// SetActivationPolicy changes the policy and reports whether the application has it now.
func (a *App) SetActivationPolicy(policy ActivationPolicy) bool {
	return a.platform.SetActivationPolicy(int(policy))
}

// WithHighRefreshRate lets pages draw as often as the display refreshes, where WebKit has a switch for that. It limits
// them to about 60 times a second.
func WithHighRefreshRate(enabled bool) Option {
	return func(a *App) { a.set.highRefreshRate = enabled }
}

// WithIcon sets the icon in the Dock, from a PNG or any other image that NSImage reads. It is of use for a program
// without a bundle, as with go run.
func WithIcon(pngBytes []byte) Option {
	data := append([]byte(nil), pngBytes...)
	return func(a *App) { a.set.icon = data }
}

// WithObjCSchemeHandler sets an Objective-C object with the protocol WKURLSchemeHandler as the handler of a URL scheme.
func WithObjCSchemeHandler(name string, handlerID pureobjc.ID) Option {
	return func(a *App) { a.RegisterObjCSchemeHandler(name, handlerID) }
}

// RegisterObjCSchemeHandler is WithObjCSchemeHandler. Call it before the first CreateWindow and before Run.
func (a *App) RegisterObjCSchemeHandler(name string, handlerID pureobjc.ID) {
	if name != "" && handlerID != 0 {
		a.register(name, scheme{native: uintptr(handlerID)})
	}
}

// dress runs when the application is built.
func (a *App) dress() {
	if a.set.activation != nil {
		a.platform.SetActivationPolicy(*a.set.activation)
	}
	if len(a.set.icon) > 0 {
		if err := a.SetAppIcon(a.set.icon); err != nil {
			a.Logger().Error("set_app_icon_failed", "error", err)
		}
	}
}

func (a *App) dataDirectory(desktopadapter.Application) (string, error) { return "", nil }

func (a *App) factory() (desktopadapter.Factory, error) {
	f := desktopadapter.Factory{Prepare: a.addObjCSchemes}
	if a.set.highRefreshRate {
		f.Made = func(view tauri.PlatformWebview) {
			if handles, ok := view.Inner.(interface {
				MacOSWebviewHandles() (webview, manager, window uintptr)
			}); ok {
				webview, _, _ := handles.MacOSWebviewHandles()
				liftFrameLimit(pureobjc.ID(webview))
			}
		}
	}
	return f, nil
}

// addObjCSchemes gives the window a configuration with the handlers of the application. wry leaves those alone.
func (a *App) addObjCSchemes(app *tauri.AppHandle, b *tauri.WebviewWindowBuilder) (*tauri.WebviewWindowBuilder, error) {
	a.mu.Lock()
	native := map[string]uintptr{}
	for name, s := range a.schemes {
		if s.native != 0 {
			native[name] = s.native
		}
	}
	a.mu.Unlock()
	if len(native) == 0 {
		return b, nil
	}
	config := pureobjc.ID(objc.Class("WKWebViewConfiguration")).Send(objc.Sel("new"))
	var err error
	objc.AutoreleasePool(func() {
		for name, handler := range native {
			if e := objc.Try(config, "setURLSchemeHandler:forURLScheme:", pureobjc.ID(handler), objc.NSString(name)); e != nil {
				err = fmt.Errorf("cannot register URL scheme %q: %w", name, e)
				return
			}
		}
	})
	if err != nil {
		objc.Release(config)
		return nil, err
	}
	owned := wkwebview.NewOwned(wkwebview.ID(config))
	return b.WithWebviewConfiguration(tauriruntime.NewNativeRef(owned, app.RuntimeHandle().ReleaseOnMainThread, owned.Release)), nil
}

func liftFrameLimit(webview pureobjc.ID) {
	if webview == 0 {
		return
	}
	preferences := webview.Send(objc.Sel("configuration")).Send(objc.Sel("preferences"))
	class := pureobjc.ID(objc.Class("WKPreferences"))
	list, set := objc.Sel("_features"), objc.Sel("_setEnabled:forFeature:")
	if preferences == 0 || class == 0 || !objc.RespondsToSelector(class, list) || !objc.RespondsToSelector(preferences, set) {
		return
	}
	features := class.Send(list)
	if features == 0 {
		return
	}
	for i := range objc.SendUintptr(features, objc.Sel("count")) {
		feature := features.Send(objc.Sel("objectAtIndex:"), i)
		if feature != 0 && objc.RespondsToSelector(feature, objc.Sel("key")) &&
			objc.GoString(feature.Send(objc.Sel("key"))) == "PreferPageRenderingUpdatesNear60FPSEnabled" {
			preferences.Send(set, false, feature)
			return
		}
	}
}

// NSView returns the content view of the window, or 0 if it is closed.
func (w *Window) NSView() uintptr { return w.NativeHandle() }

// NSWindow returns the NSWindow, or 0 if the window is closed.
func (w *Window) NSWindow() uintptr { return w.ToplevelHandle() }

// WKWebView returns the WKWebView, or 0 if the window is closed.
func (w *Window) WKWebView() uintptr { return w.WebviewHandle() }

// AttachChildView adds an NSView to the content of the window, above or below the page.
func (w *Window) AttachChildView(childNSView uintptr, zOrder core.NativeZOrder) error {
	return w.withLabel(func(label string) error { return w.app.AttachNativeChildView(label, childNSView, zOrder) })
}

// DetachChildView takes the view out again.
func (w *Window) DetachChildView(childNSView uintptr) error {
	return w.withLabel(func(label string) error { return w.app.DetachNativeChildView(label, childNSView) })
}

// SetZoom sets the zoom of the page. 1 is its own size.
func (w *Window) SetZoom(factor float64) error {
	return w.withLabel(func(label string) error { return w.app.SetWebviewZoom(label, factor) })
}

// SetBackgroundColor sets the color behind the page. The channels go from 0 to 1.
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowBackgroundColor(label, r, g, b, a) })
}

// SetTitleBarStyle takes "visible", "transparent" or "overlay".
func (w *Window) SetTitleBarStyle(style string) error {
	return w.app.platform.SetTitleBarStyle(w.nativeWindow, style)
}

// SetTrafficLightPosition places the buttons of the title bar, in logical pixels.
func (w *Window) SetTrafficLightPosition(x, y float64) error {
	return w.app.platform.SetTrafficLightPosition(w.nativeWindow, x, y)
}
