package desktopapp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopowner"
	"github.com/choism4/gouri/pkg/core"
)

type platform = desktopadapter.WindowsApp

// SchemeTask is one request for a custom URL scheme. The first answer counts.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
}

// WithUserDataFolder sets the directory for the profile of WebView2, instead of the one of the application.
func WithUserDataFolder(dir string) Option {
	return func(a *App) { a.set.userData = strings.TrimSpace(dir) }
}

// WithBrowserExecutableFolder sets the directory of a fixed version of the WebView2 runtime.
func WithBrowserExecutableFolder(dir string) Option {
	return func(a *App) { a.set.browser = strings.TrimSpace(dir) }
}

// WithIcon sets the icon of every window, from a PNG or an ICO file.
func WithIcon(data []byte) Option {
	data = append([]byte(nil), data...)
	return func(a *App) { a.set.icon = data }
}

// WithDirectComposition asked for a webview inside DirectComposition. The runtime hosts it in a window, as Tauri does,
// so NewApp returns an error.
func WithDirectComposition(enabled bool) Option {
	return func(a *App) {
		if enabled {
			a.set.err = errors.Join(a.set.err, fmt.Errorf("%w: WithDirectComposition is not supported, WebView2 is hosted in a window", desktopowner.ErrUnavailable))
		}
	}
}

func (a *App) factory() (desktopadapter.Factory, error) {
	if a.set.browser != "" {
		// WebView2 reads it, and it is how Tauri chooses a fixed runtime.
		if err := os.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", a.set.browser); err != nil {
			return desktopadapter.Factory{}, err
		}
	}
	return desktopadapter.Factory{DataDirectory: a.set.userData}, nil
}

// dataDirectory is where the pages of an application keep their data. It is that of v0.5.0, or an update would lose the
// data of its users. An application with app.useTauriOrigin comes from Tauri and has the directory of Tauri. A smoke test
// begins with an empty one and leaves nothing.
func (a *App) dataDirectory(app desktopadapter.Application) (string, error) {
	if a.set.settings.SmokeTest {
		dir, err := os.MkdirTemp("", "gouri-wv2-smoke-*")
		a.scratch = dir
		return dir, err
	}
	if app.UseTauriOrigin {
		return "", nil
	}
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		base = os.TempDir()
	}
	name := app.Config.Identifier
	if name == "" {
		name = strings.TrimSpace(app.Package.Name)
	}
	name = strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(".-_", r) {
			return r
		}
		return '_'
	}, name), "._")
	if name == "" {
		name = "gouri-app"
	}
	return filepath.Join(base, "Gouri", name, "WebView2"), nil
}

// dress runs when the application is built.
func (a *App) dress() {
	if len(a.set.icon) > 0 {
		if err := a.SetAppIcon(a.set.icon); err != nil {
			a.Logger().Error("set_app_icon_failed", "error", err)
		}
	}
}

// DispatchOpenURLs gives URLs to the function of WithOnOpenURLs and to the pages, as "gouri://open-urls".
func (a *App) DispatchOpenURLs(urls []string) { a.openURLs(urls) }

// HandleReopen does what follows when the user opens the running application again.
func (a *App) HandleReopen(hasVisibleWindows bool) bool { return a.reopen(hasVisibleWindows) }

// HWND returns the window, or 0 if it is closed.
func (w *Window) HWND() uintptr { return w.ToplevelHandle() }

// WebViewHWND returns the window of the webview, or 0 if the window is closed.
func (w *Window) WebViewHWND() uintptr { return w.WebviewHandle() }

// AttachChildView puts a child window above or below the page.
func (w *Window) AttachChildView(childHWND uintptr, zOrder core.NativeZOrder) error {
	return w.withLabel(func(label string) error { return w.app.AttachNativeChildView(label, childHWND, zOrder) })
}

// DetachChildView takes the child window out again.
func (w *Window) DetachChildView(childHWND uintptr) error {
	return w.withLabel(func(label string) error { return w.app.DetachNativeChildView(label, childHWND) })
}

// SetBackgroundColor sets the color behind the page. The channels go from 0 to 1.
func (w *Window) SetBackgroundColor(r, g, b, a float64) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowBackgroundColor(label, r, g, b, a) })
}

// SetIcon sets the icon from rows of red, green, blue and alpha. Nothing at all takes the icon away.
func (w *Window) SetIcon(rgba []byte, width, height int) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowIcon(label, rgba, width, height) })
}

// SetIconBytes sets the icon from a PNG or an ICO file.
func (w *Window) SetIconBytes(data []byte) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowIconBytes(label, data) })
}

// CompositionDevice is 0: the runtime does not use DirectComposition.
func (w *Window) CompositionDevice() uintptr { return 0 }

// CompositionRootVisual is 0, see CompositionDevice.
func (w *Window) CompositionRootVisual() uintptr { return 0 }

// CompositionWebViewVisual is 0, see CompositionDevice.
func (w *Window) CompositionWebViewVisual() uintptr { return 0 }

// AttachCompositionVisual returns an error, see CompositionDevice.
func (w *Window) AttachCompositionVisual(visual uintptr, zOrder core.NativeZOrder) error {
	return w.withLabel(func(label string) error { return w.app.AttachCompositionVisual(label, visual, zOrder) })
}

// CommitComposition returns an error, see CompositionDevice.
func (w *Window) CommitComposition() error {
	return w.withLabel(func(label string) error { return w.app.CommitComposition(label) })
}
