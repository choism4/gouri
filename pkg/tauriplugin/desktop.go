//go:build (darwin && !ios) || windows || (linux && !android)

package tauriplugin

import (
	"github.com/choism4/gouri/internal/port/fern"
	"github.com/choism4/gouri/internal/port/sqlx"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauripluginautostart"
	"github.com/choism4/gouri/internal/port/tauripluginbiometric"
	"github.com/choism4/gouri/internal/port/tauriplugincli"
	"github.com/choism4/gouri/internal/port/tauripluginclipboardmanager"
	"github.com/choism4/gouri/internal/port/tauriplugindeeplink"
	"github.com/choism4/gouri/internal/port/tauriplugindialog"
	"github.com/choism4/gouri/internal/port/tauripluginfs"
	"github.com/choism4/gouri/internal/port/tauriplugingeolocation"
	"github.com/choism4/gouri/internal/port/tauripluginglobalshortcut"
	"github.com/choism4/gouri/internal/port/tauripluginhaptics"
	"github.com/choism4/gouri/internal/port/tauripluginhttp"
	"github.com/choism4/gouri/internal/port/tauripluginlocalhost"
	"github.com/choism4/gouri/internal/port/tauripluginlog"
	"github.com/choism4/gouri/internal/port/tauripluginnotification"
	"github.com/choism4/gouri/internal/port/tauripluginopener"
	"github.com/choism4/gouri/internal/port/tauripluginos"
	"github.com/choism4/gouri/internal/port/tauripluginpersistedscope"
	"github.com/choism4/gouri/internal/port/tauripluginpositioner"
	"github.com/choism4/gouri/internal/port/tauripluginprocess"
	"github.com/choism4/gouri/internal/port/tauripluginshell"
	"github.com/choism4/gouri/internal/port/tauripluginsingleinstance"
	"github.com/choism4/gouri/internal/port/tauripluginsql"
	"github.com/choism4/gouri/internal/port/tauripluginstore"
	"github.com/choism4/gouri/internal/port/tauripluginupload"
	"github.com/choism4/gouri/internal/port/tauripluginwebsocket"
	"github.com/choism4/gouri/internal/port/tauripluginwindowstate"
)

func plugin(p *tauri.Plugin) Plugin { return Plugin{Name: p.Name, Port: p} }

// Autostart is tauri-plugin-autostart: a page or Go code decides whether the application starts when the person logs in.
func Autostart(opts ...AutostartOption) Plugin {
	return plugin(tauripluginautostart.Builder(collect(opts)).Build())
}

// Biometric implements the desktop status and authentication commands of
// tauri-plugin-biometric 2.5.0. Only macOS supports authentication.
func Biometric() Plugin { return plugin(tauripluginbiometric.Init()) }

// CLI is tauri-plugin-cli: a page, and Go code with CommandLine, get the arguments that the application was started with.
// They are described in plugins.cli of gouri.conf.json, which it needs.
func CLI() Plugin { return plugin(tauriplugincli.Init()) }

// ClipboardManager is tauri-plugin-clipboard-manager: text, HTML, images and secrets on the clipboard of the system.
func ClipboardManager() Plugin { return plugin(tauripluginclipboardmanager.Init()) }

// DeepLink is tauri-plugin-deep-link: the application opens URLs with its own scheme. The schemes are in
// plugins.deep-link.desktop of gouri.conf.json. On Windows and Linux add SingleInstance with ForwardDeepLinks as well.
func DeepLink() Plugin { return plugin(tauriplugindeeplink.Init()) }

// Dialog is tauri-plugin-dialog: file dialogs and messages of the system. It also makes window.alert and window.confirm
// of the pages use them, as in Tauri.
func Dialog() Plugin { return plugin(tauriplugindialog.Init()) }

// FS is tauri-plugin-fs: a page works with the files that the capabilities name, and with those that the person chose in a
// dialog of Dialog or dropped on a window. Its settings are in plugins.fs of gouri.conf.json.
// Retains the original Go default with file watching enabled.
func FS() Plugin { return plugin(tauripluginfs.Init()) }

// FSWithOptions matches the Cargo features and watcher version of the source app.
func FSWithOptions(o FSOptions) Plugin {
	return plugin(tauripluginfs.InitWithOptions(o.Watch, o.Debounce08))
}

// GlobalShortcut is tauri-plugin-global-shortcut: keys that reach the application while another program has the keyboard.
// On Linux they need an X server, as in Tauri. A media key on macOS needs the permission for accessibility.
func GlobalShortcut(opts ...GlobalShortcutOption) Plugin {
	o := collect(opts)
	b := tauripluginglobalshortcut.NewBuilder().WithShortcuts(o.shortcuts...)
	if o.handler != nil {
		b.WithHandler(nativeShortcutHandler(o.handler))
	}
	return plugin(b.Build())
}

func nativeShortcutHandler(fn ShortcutHandler) tauripluginglobalshortcut.Handler {
	if fn == nil {
		return nil
	}
	return func(app *tauri.AppHandle, s tauripluginglobalshortcut.Shortcut, e tauripluginglobalshortcut.Event) {
		fn(app, ShortcutEvent{Shortcut: s.String(), ID: e.ID, Pressed: e.Pressed})
	}
}

// HTTP is tauri-plugin-http: the fetch of @tauri-apps/plugin-http, whose requests come from the application and not from the
// webview, so no server has to allow them with CORS. The capabilities name the addresses. The cookies of the servers are in
// the file .cookies in the cache folder of the application. Its settings are in plugins.http of gouri.conf.json.
func HTTP(opts ...HTTPOption) Plugin {
	return plugin(tauripluginhttp.Init(tauripluginhttp.Features(collect(opts))))
}

// Localhost is tauri-plugin-localhost: a server for the pages of the application, so that a window can open them at
// http://localhost:port instead of the address of the application. Such a window needs a capability with that address
// under remote.urls. Every program on the computer, and every web page that is open in a browser, can ask this server too:
// use it only for a page that needs an address with http.
func Localhost(port uint16, opts ...LocalhostOption) Plugin {
	o := collect(opts)
	return plugin(tauripluginlocalhost.Builder{Port: port, Host: o.host, OnRequest: o.onRequest}.Build())
}

// Log is tauri-plugin-log: what the pages log, and what the application writes with the default logger of log/slog, goes
// to stdout and to a file in the log folder of the application.
func Log(opts ...LogOption) Plugin {
	o := collect(opts)
	format := func(fn func(LogRecord, LogSource) string) fern.Format {
		if fn == nil {
			return nil
		}
		return func(r fern.Record) string {
			return fn(LogRecord{Level: r.Level, Target: r.Target, Message: r.Message}, LogSource(r.Source))
		}
	}
	b := tauripluginlog.NewBuilder()
	if o.targets != nil {
		targets := make([]tauripluginlog.Target, len(*o.targets))
		for i, t := range *o.targets {
			targets[i] = tauripluginlog.Target{Path: t.path, FileName: t.file, Handler: t.handler, Format: format(t.formatter), Kind: map[logKind]tauripluginlog.Kind{
				logStdout: tauripluginlog.Stdout, logStderr: tauripluginlog.Stderr, logFolder: tauripluginlog.Folder,
				logDir: tauripluginlog.LogDir, logWebview: tauripluginlog.Webview, logHandler: tauripluginlog.Handler,
			}[t.kind]}
			for _, f := range t.filters {
				targets[i].Filters = append(targets[i].Filters, f)
			}
		}
		b.Targets(targets...)
	}
	if o.level != nil {
		b.Level(*o.level)
	}
	for _, l := range o.levels {
		b.LevelFor(l.target, l.level)
	}
	for _, f := range o.filters {
		b.Filter(f)
	}
	if o.local != nil {
		b.LocalTime(*o.local)
	}
	if c := o.colors; c != nil {
		b.WithColors(tauripluginlog.Colors{Error: int(c.Error), Warn: int(c.Warn), Info: int(c.Info), Debug: int(c.Debug), Trace: int(c.Trace)})
	}
	if o.formatter != nil {
		b.Format(format(o.formatter))
	}
	if o.keep != nil {
		b.Rotation(max(*o.keep, tauripluginlog.KeepAll))
	}
	if o.maxSize != nil {
		b.MaxFileSize(*o.maxSize)
	}
	if o.skipLogger {
		b.SkipLogger()
	}
	return plugin(b.RotateFirst(o.rotateFirst).Build())
}

// Notification is tauri-plugin-notification. It also gives the pages window.Notification.
func Notification() Plugin { return plugin(tauripluginnotification.Init()) }

// Opener is tauri-plugin-opener: it opens addresses and files with the programs of the system.
func Opener(opts ...OpenerOption) Plugin {
	return plugin(tauripluginopener.NewBuilder().OpenJSLinksOnClick(!collect(opts).keepLinks).Build())
}

// Geolocation implements tauri-plugin-geolocation on desktop. It reports
// prompt for both permissions and a zero position, without reading a device.
func Geolocation() Plugin { return plugin(tauriplugingeolocation.Init()) }

// Haptics implements tauri-plugin-haptics on desktop. Commands validate
// their arguments and complete without activating a device.
func Haptics() Plugin { return plugin(tauripluginhaptics.Init()) }

// OS is tauri-plugin-os: a page can ask for the system, its version, the language and the name of the computer.
func OS() Plugin { return plugin(tauripluginos.Init()) }

// OSPlatform returns the Rust target OS name, including "macos" on Darwin.
func OSPlatform() string { return tauripluginos.Platform() }

// OSType returns tauri_plugin_os::type_() for this desktop.
func OSType() OperatingSystem { return OperatingSystem(tauripluginos.Type()) }

// OSFamily returns "windows" or "unix".
func OSFamily() string { return tauripluginos.Family() }

// OSArch returns the Rust target architecture, such as "aarch64" or "x86_64".
func OSArch() string { return tauripluginos.Arch() }

// OSVersion returns the display form of the OS version used by the JS plugin.
func OSVersion() string { return tauripluginos.Version() }

// OSExeExtension returns "exe" on Windows and an empty string on Unix.
func OSExeExtension() string { return tauripluginos.ExeExtension() }

// OSLocale returns the first preferred language, or nil when unavailable.
func OSLocale() *string { return tauripluginos.Locale() }

// OSHostname returns the computer name to the backend. This does not grant
// the frontend permission to call the OS plugin's hostname command.
func OSHostname() string { return tauripluginos.Hostname() }

// PersistedScope is tauri-plugin-persisted-scope: files and folders that a person has chosen in a dialog or dropped on a
// window stay open to the pages after the next start of the application. Add FS before it.
func PersistedScope(opts ...PersistedScopeOption) Plugin {
	return plugin(tauripluginpersistedscope.Init(collect(opts).assets))
}

// Positioner is tauri-plugin-positioner with its feature tray-icon: a page moves its window to a corner, an edge or the
// center of the screen, or beside the icon in the tray after it gave the events of the icon to handleIconState.
func Positioner() Plugin { return plugin(tauripluginpositioner.Init()) }

// PositionerWithoutTray exposes only the screen positions and move_window.
func PositionerWithoutTray() Plugin { return plugin(tauripluginpositioner.InitWithTrayIcon(false)) }

// Process is tauri-plugin-process: a page can end or restart the application.
func Process() Plugin { return plugin(tauripluginprocess.Init()) }

// Shell is tauri-plugin-shell with strict UTF-8, labeled UTF-8 and raw output.
// Use ShellWithDecoder(shellencoding.Lookup) for other encodings. A page
// can run the programs that the capabilities name.
func Shell() Plugin { return plugin(tauripluginshell.Init()) }

// ShellWithDecoder adds text encodings for the stdout and stderr of commands.
// Migrated projects use ShellWithDecoder(shellencoding.Lookup). A lookup
// returns nil for an unknown encoding. Raw bytes and the strict UTF-8 default
// do not use the lookup.
func ShellWithDecoder(lookup func(string) func([]byte) (string, error)) Plugin {
	return plugin(tauripluginshell.InitWithDecoder(lookup))
}

// SingleInstance is tauri-plugin-single-instance. When the application is started again, the second process gives its
// arguments and folder to started of the first one and ends. As in Tauri, add it before the other plugins. started does
// not run on the main thread, and it does not bring a window forward by itself.
func SingleInstance(started func(args []string, cwd string), opts ...SingleInstanceOption) Plugin {
	if started == nil {
		return SingleInstanceWithApp(nil, opts...)
	}
	return SingleInstanceWithApp(func(_ Manager, args []string, cwd string) { started(args, cwd) }, opts...)
}

// SingleInstanceWithApp passes the running instance to the callback,
// as in tauri_plugin_single_instance::init. Use runtime.AppHandleFor
// to look up the original window, including when it is currently hidden.
// Treat forwarded arguments as input from another process.
func SingleInstanceWithApp(started func(app Manager, args []string, cwd string), opts ...SingleInstanceOption) Plugin {
	b := tauripluginsingleinstance.NewBuilder()
	if started != nil {
		b.Callback(func(app *tauri.AppHandle, args []string, cwd string) { started(app, args, cwd) })
	}
	o := collect(opts)
	if o.dbusID != "" {
		b.DBusID(o.dbusID)
	}
	b.DeepLink = o.deepLinks
	b.Semver = o.semver
	return plugin(b.Build())
}

// SQLDriver selects one database implementation for SQL.
type SQLDriver = sqlx.Driver

// SQLite enables the system SQLite or the library selected with SQLLibrary.
func SQLite() SQLDriver { return SQLDriver{Scheme: "sqlite"} }

// SQL is tauri-plugin-sql for pages and Go code using OpenSQL. The default
// supports SQLite files in the application config directory. SQLDrivers
// selects the exact set of drivers when MySQL or PostgreSQL is enabled.
func SQL(opts ...SQLOption) Plugin {
	o := collect(opts)
	b := &tauripluginsql.Builder{}
	b.Library(o.library)
	b.Drivers(o.drivers...)
	for db, steps := range o.migrations {
		migrations := make([]tauripluginsql.Migration, len(steps))
		for i, step := range steps {
			migrations[i] = tauripluginsql.Migration(step)
		}
		b.AddMigrations(db, migrations)
	}
	return plugin(b.Build())
}

// Store is tauri-plugin-store: a page keeps values in files of the application's data folder.
func Store() Plugin { return plugin(tauripluginstore.NewBuilder().Build()) }

// Upload is tauri-plugin-upload: a page sends a file to a server, or gets one into a file, and hears how far it is.
func Upload() Plugin { return plugin(tauripluginupload.Init()) }

// WebSocket is tauri-plugin-websocket: a page connects to a server with headers of its own, which it cannot do with the
// WebSocket of the webview. The certificates of the system decide whom a wss address may lead to.
func WebSocket(opts ...WebSocketOption) Plugin {
	return plugin(tauripluginwebsocket.Builder(collect(opts)).Build())
}

// WindowState is tauri-plugin-window-state: each window opens where it was, and as large, when the application ended.
func WindowState(opts ...WindowStateOption) Plugin {
	o := collect(opts)
	b := tauripluginwindowstate.NewBuilder().WithDenylist(o.denied)
	if o.filename != nil {
		b.WithFilename(*o.filename)
	}
	if o.flags != nil {
		b.WithStateFlags(tauripluginwindowstate.StateFlags(*o.flags))
	}
	if o.filter != nil {
		b.WithFilter(o.filter)
	}
	if o.mapLabel != nil {
		b.MapLabel(o.mapLabel)
	}
	for _, label := range o.skipped {
		b.SkipInitialState(label)
	}
	return plugin(b.Build())
}
