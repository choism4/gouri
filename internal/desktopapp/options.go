//go:build (darwin && !ios) || windows || (linux && !android)

package desktopapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/tauripluginref"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

// RouterFunc takes a raw IPC message of a page and returns the JavaScript that answers it.
type RouterFunc func(ctx context.Context, raw []byte) (evalJS string, err error)

// WithContextAssets applies after the packaged files have been attached to
// the native context and before any plugin, window or asset request.
func WithContextAssets(install func(*tauri.Context) error) Option {
	return func(a *App) { a.set.contextAssets = install }
}

// WithState adds a Builder.manage call before plugin setup and startup.
func WithState[T any](value T) Option {
	return func(a *App) {
		a.set.states = append(a.set.states, func(b *tauri.Builder) (*tauri.Builder, error) {
			return tauri.BuilderManage(b, value)
		})
	}
}

// WithURISchemeProtocol keeps native handlers independent of the primary
// content provider and the single-value SchemeHandler interface.
func WithURISchemeProtocol(name string, fn tauri.AsyncProtocol) Option {
	return func(a *App) {
		if a.set.uriSchemes == nil {
			a.set.uriSchemes = make(map[string]tauri.AsyncProtocol)
		}
		a.set.uriSchemes[name] = fn
	}
}

// WithRunEvent sets the callback passed to the native event loop.
func WithRunEvent(fn tauri.RunCallback) Option {
	return func(a *App) { a.set.runEvent = fn }
}

// WithSetup runs fn once on the owner thread after the configured windows
// and assets are ready and before the Ready event.
func WithSetup(fn func(core.App) error) Option {
	return func(a *App) {
		a.set.setup = nil
		if fn != nil {
			a.set.setup = func() error { return fn(a) }
		}
	}
}

// WithLogger sets the logger. The default writes JSON to stderr.
func WithLogger(l *slog.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.set.logger = l
		}
	}
}

// WithInitScript adds a script that runs at the start of every document, before the page's own.
func WithInitScript(js string) Option {
	return func(a *App) {
		if js != "" {
			a.set.initScripts = append(a.set.initScripts, js)
		}
	}
}

// WithRouter sets the function that answers the commands of the pages, instead of the handlers of Bind.
func WithRouter(fn func(ctx context.Context, raw []byte) (evalJS string, err error)) Option {
	return func(a *App) { a.set.router = fn }
}

// WithMainThreadCommands names commands that run on the main thread, one after the other in the order in which the pages
// call them, as a command of Tauri that is not async. The windows stand still meanwhile. Every other command runs on a
// goroutine of its own, also those of WithRouter, WithDirectIPCHandler and WithRawIPCHandler.
func WithMainThreadCommands(names ...string) Option {
	return func(a *App) {
		if a.set.mainThread == nil {
			a.set.mainThread = map[string]bool{}
			a.set.exactMain = map[string]bool{}
		}
		for _, name := range names {
			a.set.mainThread[ipc.CanonicalCommand(name)] = true
			a.set.exactMain[name] = true
		}
	}
}

func (s *settings) async(name string, exact bool) bool {
	if exact {
		return !s.exactMain[name]
	}
	return !s.mainThread[name]
}

// WithTauriRequestCommands identifies the generated request bindings.
func WithTauriRequestCommands(names ...string) Option {
	return func(a *App) { a.set.requests = append(a.set.requests, names...) }
}

// WithDirectIPCHandler is WithRouter without the envelope of JSON.
func WithDirectIPCHandler(fn ipc.DirectIPCHandler) Option {
	return func(a *App) { a.set.direct = fn }
}

// WithRawIPCHandler is WithDirectIPCHandler for a handler that takes and returns bytes.
func WithRawIPCHandler(fn ipc.RawIPCHandler) Option {
	return func(a *App) { a.set.direct = ipc.NewDirectIPCHandlerFromRaw(fn) }
}

// WithAssetProvider serves the files of provider at a URL scheme, for example "gouri".
func WithAssetProvider(name string, provider core.AssetProvider) Option {
	return func(a *App) {
		if name != "" && provider != nil {
			a.register(name, scheme{provider: provider})
		}
	}
}

// WithSchemeHandler sets the handler of a URL scheme.
func WithSchemeHandler(name string, handler SchemeHandler) Option {
	return func(a *App) { a.RegisterSchemeHandler(name, handler) }
}

// WithSmokeTest makes Run return an error if the application does not quit before the timeout, which is ten seconds if
// it is not positive. The development server is not used then.
func WithSmokeTest(timeout time.Duration) Option {
	return func(a *App) {
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		a.set.settings.SmokeTest, a.set.smoke.SmokeTimeout = true, timeout
	}
}

// WithDevMode opens the server of build.devUrl instead of the files of the application.
func WithDevMode(enabled bool) Option {
	return func(a *App) { a.set.settings.DevMode = enabled }
}

// WithMenu sets the menu bar, see App.SetMenu. Without it an application has the menu bar that Tauri gives it: a
// standard one on macOS and none elsewhere.
func WithMenu(items []core.MenuItem) Option {
	return func(a *App) { a.menuItems = desktopadapter.CloneMenuItems(items) }
}

// WithMenuHandler sets the function that gets the ID of a clicked menu item. It does not run on the main thread.
func WithMenuHandler(fn func(id string)) Option {
	return func(a *App) { a.menuHandler = fn }
}

// WithUserAgent sets the user agent of windows without WindowOptions.UserAgent.
func WithUserAgent(userAgent string) Option {
	return func(a *App) { a.set.settings.UserAgent = userAgent }
}

// WithDataDirectory sets the directory in which the pages keep their data, instead of the one of the application. WebKit
// on macOS has no such directory.
func WithDataDirectory(dir string) Option {
	return func(a *App) {
		if !filepath.IsAbs(dir) {
			a.set.err = errors.Join(a.set.err, fmt.Errorf("the data directory %q is not an absolute path", dir))
			return
		}
		a.set.dataDirectory = dir
	}
}

// WithLocalOrigins names servers whose pages belong to the application besides its gouri:// protocol, for example a
// local HTTP server that delivers the user interface. Each origin is exact, such as "http://127.0.0.1:8080".
func WithLocalOrigins(origins ...string) Option {
	return func(a *App) {
		for _, raw := range origins {
			origin, err := ipc.ExactOrigin(raw)
			if err != nil {
				a.set.fail(err)
				continue
			}
			a.set.origins = append(a.set.origins, origin)
		}
	}
}

// WithCapabilityRouter publishes updated application policies to the router
// created for this app by the migration tool.
func WithCapabilityRouter(router *ipc.Router) Option {
	return func(a *App) { a.set.capabilityRouter = router }
}

// WithIPCPolicy sets what the pages of each window and origin may do.
func WithIPCPolicy(policy *ipc.IPCPolicy) Option {
	return func(a *App) { a.policy = policy.Clone() }
}

// WithTauriPlugins adds plugins of pkg/tauriplugin.
func WithTauriPlugins(plugins ...tauripluginref.Plugin) Option {
	return func(a *App) {
		for _, p := range plugins {
			guest, only := p.Port.(tauripluginref.Guest)
			if only {
				p.Port = guest.Port
			}
			port, ok := p.Port.(*tauri.Plugin)
			if !ok || port == nil {
				a.set.fail(fmt.Errorf("runtime: %q is not a plugin of pkg/tauriplugin", p.Name))
				continue
			}
			// A guest API is compiled once even when a later option
			// registers the backend. Most scripts define a read-only property.
			if port.GlobalAPI != "" && !slices.Contains(a.set.globalAPIs, port.GlobalAPI) {
				a.set.globalAPIs = append(a.set.globalAPIs, port.GlobalAPI)
			}
			if only {
				a.set.guestOnly = append(a.set.guestOnly, port.Name)
			} else {
				a.set.plugins = append(a.set.plugins, port)
			}
		}
	}
}

// WithOnWindowEvent adds a handler after the manager has emitted the
// page event. Use the window supplied by the dispatcher, even for Destroyed.
func WithOnWindowEvent(fn func(*tauri.Window, tauri.WindowEvent)) Option {
	return func(a *App) {
		if fn != nil {
			a.hooks.Change(func(c *desktopadapter.Callbacks) { c.WindowEvents = append(c.WindowEvents, fn) })
		}
	}
}

// WithOnPermissionRequest sets the application fallback for browser permissions.
func WithOnPermissionRequest(fn desktopadapter.PermissionRequestHandler) Option {
	return func(a *App) { a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnPermissionRequest = fn }) }
}

// WithChannelInterceptor installs the app's outgoing channel handler.
func WithChannelInterceptor(fn desktopadapter.ChannelInterceptor) Option {
	return func(a *App) { a.hooks.Change(func(c *desktopadapter.Callbacks) { c.ChannelInterceptor = fn }) }
}

// WithOnWebviewProcessTerminate sets the macOS callback for an individual webview.
func WithOnWebviewProcessTerminate(fn func(*tauri.Webview)) Option {
	return func(a *App) {
		a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnWebviewProcessTerminate = fn })
	}
}

// WithOnWebviewPageLoad sets the Tauri application-level load callback.
func WithOnWebviewPageLoad(fn func(*tauri.Webview, core.PageLoadEvent)) Option {
	return func(a *App) {
		a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnWebviewPageLoad = fn })
	}
}

// WithOnWebviewEvent registers a native handler for all webviews.
func WithOnWebviewEvent(fn func(*tauri.Webview, tauri.WebviewEvent)) Option {
	return func(a *App) {
		if fn != nil {
			a.hooks.Change(func(c *desktopadapter.Callbacks) { c.WebviewEvents = append(c.WebviewEvents, fn) })
		}
	}
}

// WithOnWindowCloseRequested sets the function that decides whether a window may close when the user asks for it.
func WithOnWindowCloseRequested(fn func(label string) bool) Option {
	return func(a *App) { a.SetOnWindowCloseRequested(fn) }
}

// SetOnWindowCloseRequested is WithOnWindowCloseRequested at any time.
func (a *App) SetOnWindowCloseRequested(fn func(label string) bool) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnCloseRequested = fn })
}

// WithOnExitRequested sets the function that decides whether the application may end when the user asks for it: with
// the Quit entry of a menu, and on macOS also with Command-Q, the Dock and a logout. There AppKit ends the process after
// a yes, and Run does not return, so what has to happen at the end belongs into this function or into a listener of
// tauri://destroyed.
func WithOnExitRequested(fn func() bool) Option {
	return func(a *App) { a.SetOnExitRequested(fn) }
}

// SetOnExitRequested is WithOnExitRequested at any time.
func (a *App) SetOnExitRequested(fn func() bool) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnExitRequested = fn })
}

// WithOnReopen sets the function that runs when the user opens the running application again, on macOS with a click on
// its icon in the Dock. If it returns false the system does nothing more.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) Option {
	return func(a *App) { a.SetOnReopen(fn) }
}

// SetOnReopen is WithOnReopen at any time.
func (a *App) SetOnReopen(fn func(hasVisibleWindows bool) bool) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnReopen = fn })
}

// WithOnOpenURLs sets the function that gets the URLs and files that the system opens with the application.
func WithOnOpenURLs(fn func(urls []string)) Option {
	return func(a *App) { a.SetOnOpenURLs(fn) }
}

// SetOnOpenURLs is WithOnOpenURLs at any time.
func (a *App) SetOnOpenURLs(fn func(urls []string)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnOpenURLs = fn })
}

// WithOnNavigation sets the function that decides about each navigation of a page.
func WithOnNavigation(fn core.NavigationHandler) Option {
	return func(a *App) { a.SetOnNavigation(fn) }
}

// SetOnNavigation is WithOnNavigation at any time.
func (a *App) SetOnNavigation(fn core.NavigationHandler) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnNavigation = fn })
}

// WithOnPageLoad sets the function that hears of the start and the end of each page load.
func WithOnPageLoad(fn core.PageLoadHandler) Option {
	return func(a *App) { a.SetOnPageLoad(fn) }
}

// SetOnPageLoad is WithOnPageLoad at any time.
func (a *App) SetOnPageLoad(fn core.PageLoadHandler) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnPageLoad = fn })
}

// WithOnDownload sets the function that decides about downloads and hears of their end.
func WithOnDownload(fn core.DownloadHandler) Option {
	return func(a *App) { a.SetOnDownload(fn) }
}

// SetOnDownload is WithOnDownload for the windows that are made after it. If the application had a function when a
// window was made, that window finds the new one.
func (a *App) SetOnDownload(fn core.DownloadHandler) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnDownload = fn })
}

// WithOnWindowFocusChanged sets the function that hears when a window gets or loses the focus.
func WithOnWindowFocusChanged(fn func(label string, focused bool)) Option {
	return func(a *App) { a.SetOnWindowFocusChanged(fn) }
}

// SetOnWindowFocusChanged is WithOnWindowFocusChanged at any time.
func (a *App) SetOnWindowFocusChanged(fn func(label string, focused bool)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnFocused = fn })
}

// WithOnWindowResized sets the function that gets the new size of a window's content.
func WithOnWindowResized(fn func(label string, width, height int)) Option {
	return func(a *App) { a.SetOnWindowResized(fn) }
}

// SetOnWindowResized is WithOnWindowResized at any time.
func (a *App) SetOnWindowResized(fn func(label string, width, height int)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnResized = fn })
}

// WithOnWindowMoved reports a window's new outer position in physical pixels.
func WithOnWindowMoved(fn func(label string, x, y int)) Option {
	return func(a *App) { a.SetOnWindowMoved(fn) }
}

// SetOnWindowMoved is WithOnWindowMoved at any time.
func (a *App) SetOnWindowMoved(fn func(label string, x, y int)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnMoved = fn })
}

// WithOnWindowDestroyed sets the function that hears once of the end of each window.
func WithOnWindowDestroyed(fn func(label string)) Option {
	return func(a *App) { a.SetOnWindowDestroyed(fn) }
}

// SetOnWindowDestroyed is WithOnWindowDestroyed at any time.
func (a *App) SetOnWindowDestroyed(fn func(label string)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnDestroyed = fn })
}

// WithOnWindowLiveResize sets the function that hears when the user begins and ends to resize a window.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) Option {
	return func(a *App) { a.SetOnWindowLiveResize(fn) }
}

// SetOnWindowLiveResize is WithOnWindowLiveResize at any time.
func (a *App) SetOnWindowLiveResize(fn func(label string, resizing bool)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnLiveResize = fn })
}

// WithOnWindowDPIChanged sets the function that gets the new scale factor of a window.
func WithOnWindowDPIChanged(fn func(label string, scaleFactor float64)) Option {
	return func(a *App) { a.SetOnWindowDPIChanged(fn) }
}

// SetOnWindowDPIChanged is WithOnWindowDPIChanged at any time.
func (a *App) SetOnWindowDPIChanged(fn func(label string, scaleFactor float64)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnDPIChanged = fn })
}

// WithOnWebContentProcessTerminate sets the function that hears when the process of a page crashed.
func WithOnWebContentProcessTerminate(fn func(label string)) Option {
	return func(a *App) { a.SetOnWebContentProcessTerminate(fn) }
}

// SetOnWebContentProcessTerminate is WithOnWebContentProcessTerminate for the windows that are made after it.
func (a *App) SetOnWebContentProcessTerminate(fn func(label string)) {
	a.hooks.Change(func(c *desktopadapter.Callbacks) { c.OnWebContentProcessTerminate = fn })
}

// WithWindowLifecycleHooks sets those callbacks of hooks that are not nil.
func WithWindowLifecycleHooks(hooks core.WindowLifecycleHooks) Option {
	return func(a *App) { a.SetWindowLifecycleHooks(hooks) }
}

// SetWindowLifecycleHooks replaces those callbacks that are not nil in hooks.
func (a *App) SetWindowLifecycleHooks(hooks core.WindowLifecycleHooks) {
	a.hooks.SetWindowLifecycleHooks(hooks)
}

// SmokeTestOptionsFromEnv returns WithSmokeTest if the program has the argument --smoke-test or GOURI_SMOKE_TEST is
// 1, true, yes or on. GOURI_SMOKE_TIMEOUT is the timeout, for example "30s".
func SmokeTestOptionsFromEnv() []Option {
	enabled := truthy(os.Getenv("GOURI_SMOKE_TEST")) || slices.ContainsFunc(os.Args[1:], func(arg string) bool {
		value, ok := strings.CutPrefix(arg, "--smoke-test=")
		return arg == "--smoke-test" || ok && truthy(value)
	})
	if !enabled {
		return nil
	}
	timeout, _ := time.ParseDuration(strings.TrimSpace(os.Getenv("GOURI_SMOKE_TIMEOUT")))
	return []Option{WithSmokeTest(timeout)}
}

func truthy(v string) bool {
	return slices.Contains([]string{"1", "true", "yes", "on"}, strings.ToLower(strings.TrimSpace(v)))
}
