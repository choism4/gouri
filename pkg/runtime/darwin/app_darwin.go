//go:build darwin && !ios

package darwin

import (
	"context"
	"github.com/choism4/gouri/internal/desktopadapter/publicassets"
	"github.com/choism4/gouri/internal/desktopapp"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	pureobjc "github.com/ebitengine/purego/objc"
	"log/slog"
	"time"
)

type (
	// App is one desktop application. A process can have one.
	App = desktopapp.App
	// Window is a window with its webview.
	Window = desktopapp.Window
	// Option configures an App in NewApp.
	Option = desktopapp.Option
	// RouterFunc takes a raw IPC message of a page and returns the JavaScript that answers it.
	RouterFunc = desktopapp.RouterFunc
	// SchemeTask is one request for a custom URL scheme.
	SchemeTask = desktopapp.SchemeTask
	// SchemeHandler answers the requests for a custom URL scheme.
	SchemeHandler = desktopapp.SchemeHandler
	// SchemeHandlerFunc is a SchemeHandler that does not care about a stop.
	SchemeHandlerFunc = desktopapp.SchemeHandlerFunc
	// ActivationPolicy says how the application appears in the Dock and the menu bar.
	ActivationPolicy = desktopapp.ActivationPolicy
)

const (
	// ActivationPolicyRegular is an ordinary application.
	ActivationPolicyRegular = desktopapp.ActivationPolicyRegular
	// ActivationPolicyAccessory has windows but neither a Dock icon nor a menu bar.
	ActivationPolicyAccessory = desktopapp.ActivationPolicyAccessory
	// ActivationPolicyProhibited has no user interface.
	ActivationPolicyProhibited = desktopapp.ActivationPolicyProhibited
)

// These are the types of pkg/core.
type (
	NavigationType    = core.NavigationType
	NavigationRequest = core.NavigationRequest
	NavigationHandler = core.NavigationHandler
	PageLoadEventType = core.PageLoadEventType
	PageLoadEvent     = core.PageLoadEvent
	PageLoadHandler   = core.PageLoadHandler
	DownloadKind      = core.DownloadKind
	DownloadEvent     = core.DownloadEvent
	DownloadDecision  = core.DownloadDecision
	DownloadHandler   = core.DownloadHandler
)

const (
	NavigationLinkClicked   = core.NavigationLinkClicked
	NavigationFormSubmitted = core.NavigationFormSubmitted
	NavigationBackForward   = core.NavigationBackForward
	NavigationReload        = core.NavigationReload
	NavigationFormResubmit  = core.NavigationFormResubmit
	NavigationOther         = core.NavigationOther

	PageLoadStarted  = core.PageLoadStarted
	PageLoadFinished = core.PageLoadFinished
	PageLoadFailed   = core.PageLoadFailed

	DownloadRequested = core.DownloadRequested
	DownloadFinished  = core.DownloadFinished
)

type (
	// DragDropPosition is a place in the window, in physical pixels.
	DragDropPosition struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	// DragDropPayload is what a page gets with tauri://drag-enter and tauri://drag-drop.
	DragDropPayload struct {
		Paths    []string         `json:"paths"`
		Position DragDropPosition `json:"position"`
	}
	// DragOverPayload is what a page gets with tauri://drag-over.
	DragOverPayload struct {
		Position DragDropPosition `json:"position"`
	}
)

// ErrWindowClosed is returned by the methods of a closed window.
var ErrWindowClosed = desktopapp.ErrWindowClosed

// NewApp makes the application. The first CreateWindow or Run starts the native part, on the main goroutine.
func NewApp(opts ...Option) (*App, error) { return desktopapp.New(publicassets.Serve, opts...) }

// WithSetup runs fn after configured windows and assets are ready,
// before the Ready event. A returned error stops startup.
func WithSetup(fn func(core.App) error) Option {
	return desktopapp.WithSetup(fn)
}

// WithLogger sets the logger. The default writes JSON to stderr.
func WithLogger(l *slog.Logger) Option {
	return desktopapp.WithLogger(l)
}

// WithInitScript adds a script that runs at the start of every document, before the page's own.
func WithInitScript(js string) Option {
	return desktopapp.WithInitScript(js)
}

// WithRouter sets the function that answers the commands of the pages, instead of the handlers of Bind.
func WithRouter(fn func(ctx context.Context, raw []byte) (evalJS string, err error)) Option {
	return desktopapp.WithRouter(fn)
}

// WithMainThreadCommands names commands that run on the main thread, one after the other in the order in which the pages
// call them, as a command of Tauri that is not async. The windows stand still meanwhile. Every other command runs on a
// goroutine of its own.
func WithMainThreadCommands(names ...string) Option {
	return desktopapp.WithMainThreadCommands(names...)
}

// WithDirectIPCHandler is WithRouter without the envelope of JSON.
func WithDirectIPCHandler(fn ipc.DirectIPCHandler) Option {
	return desktopapp.WithDirectIPCHandler(fn)
}

// WithRawIPCHandler is WithDirectIPCHandler for a handler that takes and returns bytes.
func WithRawIPCHandler(fn ipc.RawIPCHandler) Option {
	return desktopapp.WithRawIPCHandler(fn)
}

// WithAssetProvider serves the files of provider at a URL scheme, for example "gouri".
func WithAssetProvider(name string, provider core.AssetProvider) Option {
	return desktopapp.WithAssetProvider(name, provider)
}

// WithSchemeHandler sets the handler of a URL scheme.
func WithSchemeHandler(name string, handler SchemeHandler) Option {
	return desktopapp.WithSchemeHandler(name, handler)
}

// WithSmokeTest makes Run return an error if the application does not quit before the timeout, which is ten seconds if
// it is not positive. The development server is not used then.
func WithSmokeTest(timeout time.Duration) Option {
	return desktopapp.WithSmokeTest(timeout)
}

// WithDevMode opens the server of build.devUrl instead of the files of the application.
func WithDevMode(enabled bool) Option {
	return desktopapp.WithDevMode(enabled)
}

// WithMenu sets the menu bar, see App.SetMenu. Without it an application has the menu bar that Tauri gives it: a
// standard one on macOS and none elsewhere.
func WithMenu(items []core.MenuItem) Option {
	return desktopapp.WithMenu(items)
}

// WithMenuHandler sets the function that gets the ID of a clicked menu item. It does not run on the main thread.
func WithMenuHandler(fn func(id string)) Option {
	return desktopapp.WithMenuHandler(fn)
}

// WithUserAgent sets the user agent of windows without WindowOptions.UserAgent.
func WithUserAgent(userAgent string) Option {
	return desktopapp.WithUserAgent(userAgent)
}

// WithLocalOrigins names servers whose pages belong to the application besides its gouri:// protocol, for example a
// local HTTP server that delivers the user interface. Each origin is exact, such as "http://127.0.0.1:8080".
func WithLocalOrigins(origins ...string) Option {
	return desktopapp.WithLocalOrigins(origins...)
}

// WithIPCPolicy sets what the pages of each window and origin may do.
func WithIPCPolicy(policy *ipc.IPCPolicy) Option {
	return desktopapp.WithIPCPolicy(policy)
}

// WithOnWindowCloseRequested sets the function that decides whether a window may close when the user asks for it.
func WithOnWindowCloseRequested(fn func(label string) bool) Option {
	return desktopapp.WithOnWindowCloseRequested(fn)
}

// WithOnExitRequested sets the function that decides whether the application may end when the user asks for it.
func WithOnExitRequested(fn func() bool) Option {
	return desktopapp.WithOnExitRequested(fn)
}

// WithOnReopen sets the function that runs when the user opens the running application again, on macOS with a click on
// its icon in the Dock. If it returns false the system does nothing more.
func WithOnReopen(fn func(hasVisibleWindows bool) bool) Option {
	return desktopapp.WithOnReopen(fn)
}

// WithOnOpenURLs sets the function that gets the URLs and files that the system opens with the application.
func WithOnOpenURLs(fn func(urls []string)) Option {
	return desktopapp.WithOnOpenURLs(fn)
}

// WithOnNavigation sets the function that decides about each navigation of a page.
func WithOnNavigation(fn core.NavigationHandler) Option {
	return desktopapp.WithOnNavigation(fn)
}

// WithOnPageLoad sets the function that hears of the start and the end of each page load.
func WithOnPageLoad(fn core.PageLoadHandler) Option {
	return desktopapp.WithOnPageLoad(fn)
}

// WithOnDownload sets the function that decides about downloads and hears of their end.
func WithOnDownload(fn core.DownloadHandler) Option {
	return desktopapp.WithOnDownload(fn)
}

// WithOnWindowFocusChanged sets the function that hears when a window gets or loses the focus.
func WithOnWindowFocusChanged(fn func(label string, focused bool)) Option {
	return desktopapp.WithOnWindowFocusChanged(fn)
}

// WithOnWindowResized sets the function that gets the new size of a window's content.
func WithOnWindowResized(fn func(label string, width, height int)) Option {
	return desktopapp.WithOnWindowResized(fn)
}

// WithOnWindowMoved reports a window's new outer position in physical pixels.
func WithOnWindowMoved(fn func(label string, x, y int)) Option {
	return desktopapp.WithOnWindowMoved(fn)
}

// WithOnWindowDestroyed sets the function that hears once of the end of each window.
func WithOnWindowDestroyed(fn func(label string)) Option {
	return desktopapp.WithOnWindowDestroyed(fn)
}

// WithOnWindowLiveResize sets the function that hears when the user begins and ends to resize a window.
func WithOnWindowLiveResize(fn func(label string, resizing bool)) Option {
	return desktopapp.WithOnWindowLiveResize(fn)
}

// WithOnWindowDPIChanged sets the function that gets the new scale factor of a window.
func WithOnWindowDPIChanged(fn func(label string, scaleFactor float64)) Option {
	return desktopapp.WithOnWindowDPIChanged(fn)
}

// WithOnWebContentProcessTerminate sets the function that hears when the process of a page crashed.
func WithOnWebContentProcessTerminate(fn func(label string)) Option {
	return desktopapp.WithOnWebContentProcessTerminate(fn)
}

// WithWindowLifecycleHooks sets those callbacks of hooks that are not nil.
func WithWindowLifecycleHooks(hooks core.WindowLifecycleHooks) Option {
	return desktopapp.WithWindowLifecycleHooks(hooks)
}

// SmokeTestOptionsFromEnv returns WithSmokeTest if the program has the argument --smoke-test or GOURI_SMOKE_TEST is
// 1, true, yes or on. GOURI_SMOKE_TIMEOUT is the timeout, for example "30s".
func SmokeTestOptionsFromEnv() []Option {
	return desktopapp.SmokeTestOptionsFromEnv()
}

// SchemeTaskContext returns the context of a request: it ends with the window, and it knows the page that asked, for
// ipc.CheckAppResource and the functions like it.
func SchemeTaskContext(task SchemeTask) context.Context {
	return desktopapp.SchemeTaskContext(task)
}

// WithActivationPolicy sets the policy that the application starts with.
func WithActivationPolicy(policy ActivationPolicy) Option {
	return desktopapp.WithActivationPolicy(policy)
}

// WithHighRefreshRate lets pages draw as often as the display refreshes, where WebKit has a switch for that. It limits
// them to about 60 times a second.
func WithHighRefreshRate(enabled bool) Option {
	return desktopapp.WithHighRefreshRate(enabled)
}

// WithIcon sets the icon in the Dock, from a PNG or any other image that NSImage reads. It is of use for a program
// without a bundle, as with go run.
func WithIcon(pngBytes []byte) Option {
	return desktopapp.WithIcon(pngBytes)
}

// WithObjCSchemeHandler sets an Objective-C object with the protocol WKURLSchemeHandler as the handler of a URL scheme.
func WithObjCSchemeHandler(name string, handlerID pureobjc.ID) Option {
	return desktopapp.WithObjCSchemeHandler(name, handlerID)
}
