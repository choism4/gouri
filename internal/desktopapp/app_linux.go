//go:build linux && !android

package desktopapp

import (
	"context"
	"os"
	"os/user"
	"path/filepath"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/desktopdialog"
	"github.com/choism4/gouri/pkg/ipc"
)

type platform = desktopadapter.LinuxApp

// SchemeTask is one request for a custom URL scheme. The first answer counts.
type SchemeTask interface {
	URL() string
	Method() string
	Headers() map[string]string
	Body() []byte
	WindowLabel() string
	Respond(statusCode int, headers map[string]string, body []byte) error
	Fail(err error)
	// Raw is 0. It was the WebKitURISchemeRequest, which the runtime keeps to itself.
	Raw() uintptr
}

func (t *schemeTask) Raw() uintptr { return 0 }

// WithBinaryRegistry serves the handlers of binaries at gouri://localhost/binary/<name>.
func WithBinaryRegistry(binaries *ipc.BinaryRegistry) Option {
	return func(a *App) {
		if binaries != nil {
			a.set.binaries = binaries
		}
	}
}

// WithLocalFileRoot lets pages read the files under these directories with the URLs of convertFileSrc.
func WithLocalFileRoot(roots ...string) Option {
	return func(a *App) {
		for _, root := range roots {
			if root != "" {
				a.set.localRoots = append(a.set.localRoots, root)
			}
		}
	}
}

// dataDirectory is where the pages of an application keep their data: where v0.5.0 had it, which asked GLib for the
// directory of the user. With an identifier that is the directory of Tauri, except that Tauri ignores a relative
// XDG_DATA_HOME. Without one Tauri takes the directory that all programs share. WebKit adds the name of the program.
func (a *App) dataDirectory(app desktopadapter.Application) (string, error) {
	base, name := os.Getenv("XDG_DATA_HOME"), app.Config.Identifier
	if name == "" {
		name = filepath.Base(os.Args[0])
	} else if base == "" || filepath.IsAbs(base) {
		return "", nil
	}
	if base == "" {
		home := os.Getenv("HOME")
		if home == "" {
			// Some services start programs without it.
			if u, err := user.Current(); err == nil {
				home = u.HomeDir
			}
		}
		if home == "" {
			return "", nil
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, name), nil
}

func (a *App) factory() (desktopadapter.Factory, error) { return desktopadapter.Factory{}, nil }

// WithIcon sets the icon of every window, from a PNG or an ICO file.
func WithIcon(pngBytes []byte) Option {
	data := append([]byte(nil), pngBytes...)
	return func(a *App) { a.set.icon = data }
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

// OpenDialog lets the user choose files or directories. ok is false if the user did not.
func (a *App) OpenDialog(ctx context.Context, opts desktopdialog.OpenDialogOptions) (paths []string, ok bool, err error) {
	return desktopdialog.Open(ctx, opts)
}

// SaveDialog lets the user choose where to save a file. ok is false if the user did not.
func (a *App) SaveDialog(ctx context.Context, opts desktopdialog.SaveDialogOptions) (path string, ok bool, err error) {
	return desktopdialog.Save(ctx, opts)
}

// XID returns the X11 window, or 0 with Wayland and for a closed window.
func (w *Window) XID() (id uintptr) {
	_ = w.withLabel(func(label string) error {
		id = w.app.WindowXID(label)
		return nil
	})
	return id
}

// WebViewHandle returns the WebKitWebView, or 0 if the window is closed.
func (w *Window) WebViewHandle() uintptr { return w.WebviewHandle() }

// WebViewOffset returns where the page begins below the menu bar, in logical pixels, and the scale factor.
func (w *Window) WebViewOffset() (x, y int, scale float64) {
	_ = w.withLabel(func(label string) error {
		x, y, scale = w.app.WindowWebViewOffset(label)
		return nil
	})
	return x, y, scale
}

// SetIcon sets the icon from rows of red, green, blue and alpha. Nothing at all takes the icon away.
func (w *Window) SetIcon(rgba []byte, width, height int) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowIcon(label, rgba, width, height) })
}

// SetIconBytes sets the icon from a PNG or an ICO file.
func (w *Window) SetIconBytes(data []byte) error {
	return w.withLabel(func(label string) error { return w.app.SetWindowIconBytes(label, data) })
}

// WebKitABI returns the ABI of the WebKitGTK that the runtime uses, which is always 4.1.
func (a *App) WebKitABI() WebKitABI { return WebKitABI41 }
