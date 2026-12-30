// Package tauriplugin has the official plugins of Tauri, translated to Go. An application adds them one by one, as a
// Tauri application does with tauri::Builder::plugin:
//
//	app, err := runtime.NewApp(
//		runtime.WithIPCPolicy(policy),
//		runtime.WithTauriPlugins(
//			tauriplugin.Dialog(),
//			tauriplugin.Opener(),
//			tauriplugin.WindowState(),
//		),
//	)
//
// A page then calls them with the packages of Tauri, such as @tauri-apps/plugin-dialog, and gets the arguments, answers
// and errors of Tauri. Their settings are in the section "plugins" of gouri.conf.json, with the names of Tauri. What a
// page may do is in the capabilities given to runtime.WithIPCPolicy, with the permissions of Tauri: without a
// permission a command is refused, and a scope that only the router knows does not count for these plugins.
//
// The packages under pkg/plugin have plugins of Gouri for the same tasks, with functions for Go code. An application can
// have both. A command of @tauri-apps goes to the plugin of this package then, and one that comes over window.__GOURI__
// or @gouri-apps to the plugin of Gouri. The options of the plugins of Gouri, for example WithOpenerAllowedSchemes, have
// no effect on the plugins of this package.
//
// The plugins are for macOS, Windows and Linux. On other systems the functions exist and do nothing.
package tauriplugin

import (
	"crypto/tls"
	"io"

	"github.com/choism4/gouri/internal/tauripluginref"
)

// Plugin is a plugin for runtime.WithTauriPlugins.
type Plugin = tauripluginref.Plugin

// OperatingSystem corresponds to the desktop variants of tauri_plugin_os::OsType.
type OperatingSystem string

const (
	OSLinux   OperatingSystem = "linux"
	OSWindows OperatingSystem = "windows"
	OSMacOS   OperatingSystem = "macos"
)

// GuestOnly includes the JS API supplied by a Cargo dependency when the
// Rust app does not register the plugin on this target. Its setup, event
// hooks and commands are not installed. This does not change p itself.
func GuestOnly(p Plugin) Plugin {
	if _, ok := p.Port.(tauripluginref.Guest); !ok && p.Port != nil {
		p.Port = tauripluginref.Guest{Port: p.Port}
	}
	return p
}

// FSOptions describes the Rust plugin build. Watch enables watch and
// watchImmediate. Debounce08 selects the batching used by tauri-plugin-fs
// 2.8 (notify-debouncer-full 0.8). It has no effect on watchImmediate.
type FSOptions struct {
	Watch      bool
	Debounce08 bool
}

// StateFlags says what WindowState saves and restores.
type StateFlags uint32

const (
	StateSize StateFlags = 1 << iota
	StatePosition
	StateMaximized
	StateVisible
	StateDecorations
	StateFullscreen

	StateAll = StateSize | StatePosition | StateMaximized | StateVisible | StateDecorations | StateFullscreen
)

type (
	// AutostartOption is an option of Autostart.
	AutostartOption func(*autostartOptions)
	// GlobalShortcutOption is an option of GlobalShortcut.
	GlobalShortcutOption func(*globalShortcutOptions)
	// HTTPOption is an option of HTTP.
	HTTPOption func(*httpOptions)
	// LocalhostOption is an option of Localhost.
	LocalhostOption func(*localhostOptions)
	// LogOption is an option of Log.
	LogOption func(*logOptions)
	// OpenerOption is an option of Opener.
	OpenerOption func(*openerOptions)
	// PersistedScopeOption is an option of PersistedScope.
	PersistedScopeOption func(*persistedScopeOptions)
	// SingleInstanceOption is an option of SingleInstance.
	SingleInstanceOption func(*singleInstanceOptions)
	// SQLOption is an option of SQL.
	SQLOption func(*sqlOptions)
	// WebSocketOption is an option of WebSocket.
	WebSocketOption func(*webSocketOptions)
	// WindowStateOption is an option of WindowState.
	WindowStateOption func(*windowStateOptions)

	autostartOptions struct {
		Args        []string
		AppName     string
		AppleScript bool
	}
	globalShortcutOptions struct {
		shortcuts []string
		handler   ShortcutHandler
	}
	httpOptions struct {
		DangerousSettings, UnsafeHeaders, NoCookies bool
		Gzip, Deflate                               bool
		Brotli, Zstd                                func(io.Reader) (io.ReadCloser, error)
	}
	localhostOptions struct {
		host      string
		onRequest func(url string, header map[string]string)
	}
	persistedScopeOptions struct{ assets bool }
	openerOptions         struct{ keepLinks bool }
	singleInstanceOptions struct {
		dbusID    string
		deepLinks bool
		semver    bool
	}
	sqlOptions struct {
		drivers    []SQLDriver
		migrations map[string][]SQLMigration
		library    string
	}
	webSocketOptions   struct{ TLS *tls.Config }
	windowStateOptions struct {
		flags    *StateFlags
		filename *string
		denied   []string
		skipped  []string
		filter   func(label string) bool
		mapLabel func(label string) string
	}
)

// AutostartArgs are arguments that the application gets when it starts at login.
func AutostartArgs(args ...string) AutostartOption {
	return func(o *autostartOptions) { o.Args = append(o.Args, args...) }
}

// AutostartName replaces the name of the application in the list of the system. Keep it: an entry with another name is
// not found again.
func AutostartName(name string) AutostartOption {
	return func(o *autostartOptions) { o.AppName = name }
}

// AutostartAppleScript makes a login item on macOS, with the program System Events, in the place of a file in
// ~/Library/LaunchAgents. macOS then asks the person for permission.
func AutostartAppleScript() AutostartOption {
	return func(o *autostartOptions) { o.AppleScript = true }
}

// Shortcuts names shortcuts that the application has from its start, for example "CommandOrControl+Shift+K". The
// application does not start if one of them is not a shortcut or belongs to another program.
func Shortcuts(names ...string) GlobalShortcutOption {
	return func(o *globalShortcutOptions) { o.shortcuts = append(o.shortcuts, names...) }
}

// OnShortcut is called when a shortcut is pressed and when it is released, also for those that a page has registered.
// The name is the one of Tauri, for example shift+control+KeyK.
func OnShortcut(fn func(shortcut string, pressed bool)) GlobalShortcutOption {
	return OnShortcutEvent(shortcutCallback(fn))
}

// ShortcutEvent reports the canonical key combination, its global-hotkey
// identifier and whether it was pressed (true) or released (false).
type ShortcutEvent struct {
	Shortcut string
	ID       uint32
	Pressed  bool
}

// ShortcutHandler runs on the owning app. It may use runtime.AppHandleFor
// to access a window or Manager.Emit to send an event to a page.
type ShortcutHandler func(Manager, ShortcutEvent)

// OnShortcutEvent is the plugin-wide with_handler callback. The handler
// for a specific registration runs first. The last handler option wins.
func OnShortcutEvent(fn ShortcutHandler) GlobalShortcutOption {
	return func(o *globalShortcutOptions) { o.handler = fn }
}

func shortcutCallback(fn func(string, bool)) ShortcutHandler {
	if fn == nil {
		return nil
	}
	return func(_ Manager, e ShortcutEvent) { fn(e.Shortcut, e.Pressed) }
}

// HTTPGzip enables negotiation and decoding of gzip responses.
func HTTPGzip() HTTPOption {
	return func(o *httpOptions) { o.Gzip = true }
}

// HTTPDeflate enables zlib-wrapped deflate responses.
func HTTPDeflate() HTTPOption {
	return func(o *httpOptions) { o.Deflate = true }
}

// HTTPBrotli enables Brotli responses. Pass httpbrotli.Open.
func HTTPBrotli(open func(io.Reader) (io.ReadCloser, error)) HTTPOption {
	return func(o *httpOptions) { o.Brotli = open }
}

// HTTPZstd enables Zstandard responses. Pass httpzstd.Open.
func HTTPZstd(open func(io.Reader) (io.ReadCloser, error)) HTTPOption {
	return func(o *httpOptions) { o.Zstd = open }
}

// HTTPDangerousSettings is the feature dangerous-settings of the Rust crate: a page may take a server whose certificate is
// not valid, with the option danger of fetch.
func HTTPDangerousSettings() HTTPOption {
	return func(o *httpOptions) { o.DangerousSettings = true }
}

// HTTPUnsafeHeaders is the feature unsafe-headers of the Rust crate: a page may set the headers that belong to the browser,
// such as Cookie, Host and Origin.
func HTTPUnsafeHeaders() HTTPOption {
	return func(o *httpOptions) { o.UnsafeHeaders = true }
}

// HTTPNoCookies is the Rust crate without its feature cookies: no request has a cookie, and none is kept.
func HTTPNoCookies() HTTPOption {
	return func(o *httpOptions) { o.NoCookies = true }
}

// OpenLinksOnClick says whether a click on a link with target="_blank", or with Ctrl or Shift, opens it in the program
// of the system. The default is true, as in Tauri.
func OpenLinksOnClick(open bool) OpenerOption {
	return func(o *openerOptions) { o.keepLinks = !open }
}

// DBusID replaces the identifier of the application in the name that SingleInstance takes on the session bus of Linux.
func DBusID(id string) SingleInstanceOption {
	return func(o *singleInstanceOptions) { o.dbusID = id }
}

// SingleInstanceSemver enables the semver feature of tauri-plugin-single-instance.
// The instance name then includes the compatible range of the app version.
func SingleInstanceSemver() SingleInstanceOption {
	return func(o *singleInstanceOptions) { o.semver = true }
}

// ForwardDeepLinks is the feature deep-link of the Rust crate: a URL that the second process was started with goes to the
// plugin DeepLink, before the callback runs. Windows and Linux start a new process for each URL.
func ForwardDeepLinks() SingleInstanceOption {
	return func(o *singleInstanceOptions) { o.deepLinks = true }
}

// WebSocketTLS sets how wss addresses are checked, for example with RootCAs for a server with a certificate of your own.
func WebSocketTLS(config *tls.Config) WebSocketOption {
	return func(o *webSocketOptions) { o.TLS = config }
}

// SaveOnly limits what WindowState saves and restores. The default is StateAll.
func SaveOnly(flags StateFlags) WindowStateOption {
	return func(o *windowStateOptions) { o.flags = &flags }
}

// StateFilename replaces ".window-state.json". Relative paths are resolved
// from the app configuration directory. An explicit empty name is preserved.
func StateFilename(name string) WindowStateOption {
	return func(o *windowStateOptions) { o.filename = &name }
}

// WithoutWindows names windows whose state is neither saved nor restored.
func WithoutWindows(labels ...string) WindowStateOption {
	return func(o *windowStateOptions) { o.denied = append(o.denied, labels...) }
}

// FilterWindows keeps the state of the windows only for which fn returns true.
func FilterWindows(fn func(label string) bool) WindowStateOption {
	return func(o *windowStateOptions) { o.filter = fn }
}

// SkipInitialState names windows that do not get their state when they are made. The page or the application restores it.
func SkipInitialState(labels ...string) WindowStateOption {
	return func(o *windowStateOptions) { o.skipped = append(o.skipped, labels...) }
}

// MapLabel gives windows another name in the file, for example the same one to all windows of a kind.
func MapLabel(fn func(label string) string) WindowStateOption {
	return func(o *windowStateOptions) { o.mapLabel = fn }
}

// LocalhostHost is the name or the address at which the server listens. The default is localhost. With an address of the
// network, other computers get the pages too.
func LocalhostHost(host string) LocalhostOption {
	return func(o *localhostOptions) { o.host = host }
}

// LocalhostOnRequest may change the headers of an answer. url is the path with its query. It is called for one request at
// a time.
func LocalhostOnRequest(fn func(url string, header map[string]string)) LocalhostOption {
	return func(o *localhostOptions) { o.onRequest = fn }
}

// PersistedAssetScope also keeps what the asset protocol may show. It is the feature protocol-asset of the crate.
func PersistedAssetScope() PersistedScopeOption {
	return func(o *persistedScopeOptions) { o.assets = true }
}

func collect[O any, F ~func(*O)](opts []F) O {
	var o O
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}
