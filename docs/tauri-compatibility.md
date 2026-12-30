# Tauri v2 API Compatibility

To keep the original desktop frontend, run `gouri migrate` on the Tauri
project, port the command bodies to Go and use the generated entry point.
The desktop bridge handles the original `@tauri-apps/api` calls. The
translated plugins listed below use their original npm packages too.
`--no-compat` skips extraction of the optional `@gouri-apps/tauri-compat`
package. Its [export list](../js/@gouri-apps/tauri-compat/conformance/)
applies when you select that package through build aliases.

Run `gouri version` to check the CLI build and any separate runtime selection
for new projects. A Go module install at a particular revision uses that
revision in a new `go.mod`. For source builds without a downloaded module
version, the generator pins a compatible published revision. Pass
`--gouri-replace /path/to/gouri` to use a local checkout. Migration keeps
an existing `go.mod`. Use `go version -m /path/to/executable` to check the
dependency that reached the binary, including any replacement.

The [command reference app](../pkg/migrate/testdata/invoke/README.md)
runs the same page and configuration with Tauri and the generated backend.
It records resolved values, rejected promises, binary response types and
channel messages. Each observation describes one input on that page.
Check the same behaviors in your own app, including platform-specific
events, permission errors and window state after a restart.

## Status key

| Status | Meaning |
|---|---|
| Implemented | Built-in gouri equivalent exists and is exercised by migrated apps/tests |
| Partial | Built-in equivalent exists; parity depth not yet fully audited |
| Not yet | No built-in equivalent; migration will warn and you must replace or stub it |

## Core API (`@tauri-apps/api`)

| Tauri v2 area | gouri status | Notes |
|---|---|---|
| `core.invoke` (commands) | Implemented | Go bindings generated from Rust `#[tauri::command]` signatures by `gouri migrate`; IPC router with per-window/per-origin capability policy (`DisableIPC`, `IPCPolicy`) |
| `core.Channel` | Implemented | Generated bindings support direct channels and nested `JavaScriptChannelId` callbacks, including imported and re-exported types. |
| `core.Resource` | Implemented | [Go resource tables](../pkg/runtime/resources.go) share the native [close command](../internal/port/tauri/resources/plugin.go). The command checks the invoking webview, its window and the app in order. Plugin-specific teardown still depends on the plugin. |
| `event` (emit/listen, emitTo) | Implemented | Cross-window `event.emit()` / `emitTo()` broadcast |
| `window` / `webviewWindow` | Partial | Declarative `WindowOptions` (vibrancy, decorations, theme, always-on-top, transparency, user agent, …), `onCloseRequested` preventDefault, drag-drop events; audit remaining window APIs per OS |
| `webview` | Partial | `OnNavigation`, `OnPageLoad`, `OnDownload`, per-window user agent on all 3 OSes; audit zoom/find/print etc. |
| `app` | Partial | The [app plugin](../internal/port/tauri/app_plugin.go) handles metadata, the default icon, theme, show and hide, exit, dock visibility, bundle type, multiple-window support, data stores and profile identifiers. Results depend on the platform, bundle and capabilities. |
| `menu` / `tray` | Partial | Native menus, submenus and predefined items. Tray support includes native and template images, right-click behavior and showing the menu. Native behavior still needs comparison on each OS. |
| `path` | Partial | The built-in plugin includes sidecar resolution via `resolveExternalBin`. Empty segments in `join` follow the source version before and after 2.6. An empty string passed to `normalize` returns `""` before 2.12 and `"."` from 2.12 onward. |
| `image` | Partial | The native Tauri bridge supports image resources, RGBA, size and Cargo-selected file and byte decoders. The optional JS compatibility package has its own export list. |
| `dpi` | Partial | Logical/physical size & position types; audit scale-factor behavior per OS |

With `app.withGlobalTauri`, the `tauri` version in `Cargo.lock` selects
the original global script. The [bundle tests](../internal/port/tauri/bundle_global_test.go)
check all 58 stable releases from 2.0.0 through 2.13.1 against the upstream
JavaScript bytes. Without a recorded version the default is 2.12.7.
For example, a 2.10.3 page sees no `app.supportsMultipleWindows` method.
The selected script controls the JavaScript API. Native behavior still
requires separate tests. The 2.13 menu parser includes the eleven new
predefined items and the errors for unsupported names.
The [2.13.1 comparison](../pkg/migrate/testdata/core13/README.md) records
Linux WebKitGTK responses for the new core commands and menu items.
It does not establish how UI elements look or behave on other desktops.
Profile enumeration and removal require explicit permissions. Linux
validates the input and has no profiles to enumerate. On Windows and
Apple platforms profile storage and removal follow the native backend.

The locked core version also selects the [channel protocol](../internal/port/tauri/ipc/channel.go)
used by generated commands and plugins. Through 2.4 every message went
through the queue with an `id` and closing a channel sent no end marker.
In 2.5.0 short binary messages arrived as number arrays. From 2.5.1 they
arrive as `ArrayBuffer`s. An old guest that expects `id` can still stall on
a newer Tauri core. Preserve the application's matching frontend lockfile.

The [event manager](../internal/port/tauri/lib.go) uses the locked Tauri
version for `emitTo`. In 2.0, a string label as the destination reaches
listeners for windows, webviews and webview windows with that label. A
listener registered with a string label (`AnyLabel`) receives broadcasts,
but starts receiving targeted events only in 2.1. A listener registered
for `Any` receives both throughout.

For a Go desktop backend, `gourirt.EmitTo` accepts a running app,
a menu or tray app handle and a menu callback's window. A string targets a
label. Even `"*"` and `""` are literal labels. To reach every listener, use
`gourirt.EventTarget{Kind: gourirt.TargetAny}`.

```go
// Deliver to matching labels across window and webview types.
if err := gourirt.EmitTo(app, "editor", "changed", value); err != nil {
    return err
}

// Select just the WebviewWindow target and its matching wildcard listeners.
to := gourirt.EventTarget{Kind: gourirt.TargetWebviewWindow, Label: "editor"}
return gourirt.EmitTo(app, to, "selection", selection)
```

Use `gourirt.EventsFor(handle)` for native subscriptions. In `setup`,
migration keeps `listen`, `listen_any`, `once` and `once_any` on the
app, window, webview or webview window that registered them. A callback
can change a captured window's title, visibility or other supported flags
and send a reply. An `if let Some(w) = handle.get_webview_window("editor")`
inside the callback looks up the window on each delivery. This also works
for `get_window` and `get_webview`. A closed window and a new one with the
same label need not have the same listeners.

`event.Payload()` is JSON text. For example, an incoming string arrives with
its surrounding quotes. `events.Emit("out", event.Payload())` sends that
text as a string. `events.EmitStr("out", event.Payload())` forwards the
original JSON value. At startup, migration also keeps `emit_str` and
`emit_str_to` calls with literal JSON strings in their original order.
Keep an unsupported callback together when porting it
manually, including its registration and any `Unlisten` calls.

Use `EmitFilter` or `EmitStrFilter` to select subscriptions by their
registered target. A listener registered with `listen_any` or with the
default JS `Any` target receives the event even if the predicate returns
false. For example, this predicate selects `WebviewWindow` listeners
without selecting `Window` or `Webview` listeners with the same label.

```go
return events.EmitFilter("progress", percent, func(t gourirt.EventTarget) bool {
    return t.Kind == gourirt.TargetWebviewWindow && t.Label == "editor"
})
```

Startup code and native listeners can migrate `emit_filter` and
`emit_str_filter` with boolean predicates, comparisons to a fixed
`EventTarget`, and simple `matches!` or `match` expressions that test
target kinds and labels. A computed label or unsupported arm leaves
the setup for a manual port.

Menu, tray, window, download and lifecycle callbacks use the same
listener registry as the JS API. They can use the same filters and send
literal JSON. Migration recognizes `emit_to` with a static label or a
Tauri `EventTarget` constructor. Page and title observers can send the
observed URL or document title to specific targets. An unresolved
target leaves the callback
for a manual port.

The [window commands](../internal/port/tauri/window_plugin.go) include
`workArea` in monitor information starting with Tauri 2.6. Placement uses
the `tauri-runtime-wry` release recorded in `Cargo.lock`. Before 2.6,
Linux and macOS centered new windows on the full screen. Linux releases
2.6.0 through 2.9.2 used the unscaled GDK work area even on HiDPI displays.
Starting with 2.9.3 they convert it to physical pixels before centering
or applying `preventOverflow`. On macOS, 2.6 used the visible frame origin,
2.7 through 2.10 used the monitor's Y coordinate and 2.11 added the top
inset of the visible frame.

The [image command](../internal/port/tauri/image_plugin.go) `image|rgba`
returns a JSON array through 2.11 and an `ArrayBuffer` from 2.12. The
official `Image.rgba()` method wraps both responses in a `Uint8Array`.
The wire type matters when a page invokes the command directly.

## Official plugins (`@tauri-apps/plugin-*`)

Twenty-seven official plugins also exist as translations of Tauri's own Rust code,
in `pkg/tauriplugin` (macOS, Windows, Linux): autostart, biometric, cli, clipboard-manager, deep-link, dialog, fs,
geolocation, global-shortcut, haptics, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell,
single-instance, sql, store, updater, upload, websocket and window-state. An application adds them the way a Tauri application does with `Builder::plugin`:

```go
gourirt.WithTauriPlugins(
	tauriplugin.SingleInstance(func(args []string, cwd string) { /* show the window */ }),
	tauriplugin.WindowState(),
	tauriplugin.Dialog(),
	tauriplugin.Opener(),
)
```

Migration reads direct plugin versions from `Cargo.lock`. These versions
also select native command behavior for callers using the original npm
packages. For example, the following choices affect existing applications.

| Plugin | Behavior selected by the recorded version |
| --- | --- |
| [Clipboard manager](../internal/port/tauripluginclipboardmanager/lib.go) | In 2.0.0 and 2.0.1, `readImage()` exposes PNG bytes through `rgba()`. From 2.0.2 it exposes the actual pixels. |
| [Log](../internal/port/tauripluginlog/lib.go) | A supplied location is the target through 2.0.2. It gains the prefix `webview:` in 2.0.3 and `webview::` in 2.9.2. |
| [Notification](../internal/port/tauripluginnotification/commands.go) | Desktop delivery starts forwarding sound in 2.3.1. Action callbacks start in 2.6. The three chronometer fields are only validated and included in event data from 2.8. |
| [Opener](../internal/port/tauripluginopener/commands.go) | The reveal command accepts `path` before 2.5 and `paths` from 2.5. The click listener skips same-origin links through 2.5.0 and honors `<base target>` from 2.7.3. |
| [Updater](../internal/port/tauripluginupdater/commands.go) | Before 2.7 an empty check returns metadata with `available: false`. From 2.7 it returns `null`. Through 2.7.0 checks and downloads set their own `Accept` header. From 2.7.1 they keep a supplied value. Versions 2.8 through 2.11 read `allowDowngrades` from the check request. From 2.12 the setting belongs to the plugin configuration. |
| [HTTP](../internal/port/tauripluginhttp/lib.go) | Through 2.3 the guest receives a complete response. Versions 2.4.0 through 2.5.4 use channels with different end markers. From 2.5.5 the guest pulls chunks. In 2.10 cancellation can interrupt a pending body read. |
| [Upload](../internal/port/tauripluginupload/lib.go) | Progress adds `transferSpeed` in 2.1 and `progressTotal` in 2.2. Upload `total` counts bytes read so far through 2.3.0. Newer versions report the file length. |
| [Shell](../internal/port/tauripluginshell/commands.go) | `processGroup` joins the command options in 2.5. Earlier versions ignore it. `kill` becomes asynchronous in 2.5 and `open` in 2.0.2. |
| [SQL](../internal/port/tauripluginsql/lib.go) | Versions before 2.6 ignore load options, including `autoCreate`. |
| [Window state](../internal/port/tauripluginwindowstate/lib.go) | Saving and restoring require `flags` before 2.4. From 2.5.1 the monitor check uses the pre-maximize position and macOS stores the restorable content size. |

The [legacy PNG encoder](../internal/port/arboard/legacy_png.go) follows
`image` 0.25.10 and `png` 0.18.1. Other encoder versions may choose
different compression. Automatic log locations can include WebKit's
script number and line, which depend on how scripts were injected.

Cargo features `gzip`, `deflate`, `brotli` and `zstd` enable response
decoding in the HTTP plugin. Migration also follows features added by
the app or local Cargo paths to the same `reqwest` dependency. Check
features added inside registry or Git dependencies separately.
Migration imports the optional
[httpbrotli](../pkg/tauriplugin/httpbrotli) and
[httpzstd](../pkg/tauriplugin/httpzstd) decoders only for enabled codecs.
The request keeps an explicit `Accept-Encoding`, including `identity` for
a range request. Decoding removes `Content-Encoding` and `Content-Length`.
The `reqwest` version in `Cargo.lock` selects the header order and the
decoded read size. Versions 0.12.15 through 0.12.24 read up to 8 KiB
and leave zero-length responses alone. Starting in 0.12.25 the client
uses tower-http, which reads up to 4 KiB and checks only the first
`Content-Encoding` field. A short read leaves the remaining capacity
for the next read. For example, a 1 KiB fragment in a 4 KiB buffer
leaves up to 3 KiB for the next call.

Streaming gzip and deflate can deliver bytes from the middle of a block
while waiting for the next packet. Zstandard can also deliver part of a
raw block at the beginning of a frame. A compressed Zstandard block or
a raw block after a compressed one can require more input. Packet timing
and the last bytes delivered before a decoding error can still vary.
Always check for read errors, including after receiving data.

The HTTP plugin reads the percent-encoded `client-config` header starting
in 2.9. Invalid options report a line number and byte column in the
decoded JSON. Earlier versions receive a buffered `clientConfig` argument.

The HTTP, WebSocket, upload and updater plugins use the `http` crate
version from their own dependency chain in `Cargo.lock`. For text input,
1.0 through 1.5 allow UTF-8 in a header value. Version 1.6 and later
accept visible ASCII and tabs. The latter rule also applies when the
version is unknown. For example, `tauri-plugin-http` 2.8.2 sends the
`é` in `café` as two UTF-8 bytes with `http` 1.4.1 and rejects it with
`http` 1.6.0. Since 2.8.3, the plugin sends it as one byte with either
version because a browser `ByteString` represents raw bytes. Values
outside that range still go through the text parser on direct calls.

Direct HTTP/1 streams keep the server's chunk boundaries when the transport
can observe them. Socket timing can split a chunk further. A direct HTTP/1.0
response with `Transfer-Encoding` fails before following a redirect or
saving cookies. For `HEAD`, `204` and `304` the field is metadata and the
response has no body. TLS, proxies and custom dialers use the Go transport's
decoded reads and header handling. Exact progress timing and packet sizes
can vary between runs.

A migrated Tauri 2 project uses the original plugin command spelling for
permission checks, scopes, `removeUnusedCommands` and main-thread dispatch.
Some older notification scripts call
`listChannels` or `registerListener`. Their snake_case permissions alone
do not grant these names. Native Gouri policies retain the usual aliases.

With `app.withGlobalTauri` the [plugin scripts](../internal/tauriguest/README.md)
cover 390 releases of 24 official plugins. For example, the global
`clipboardManager.writeSecret` function appears with 2.5.0 and is absent
with 2.3.2. An ambiguous or missing version uses the built-in API. On WebKit,
private `__TAURI_PLUGIN_*` bindings on `window` can enumerate in a different
order with multiple plugins. The plugin properties of `window.__TAURI__`
are registered in Cargo order.

Pages can also use the original npm packages, such as `@tauri-apps/plugin-dialog`.
Permissions and scopes come from the capabilities, and settings from `plugins`
in `gouri.conf.json`, both with Tauri's names. The plugins of
`pkg/plugin` in the table below stay as they are: they answer calls that come
over `@gouri-apps/*` or `window.__GOURI__`. A plugin registered through
`WithTauriPlugins` handles only its compiled commands on the Tauri bridge.

**Application-defined Tauri plugins**

For an inlined plugin, keep the original `tauri_build::InlinedPlugin`
permissions, capabilities, settings and JS calls. For a `tauri::plugin::Builder`
with a static name and `generate_handler!` list, `gouri migrate` writes
bindings in `MigratedPlugins`. It follows direct startup registrations,
immutable locals, `plugin_boxed(Box::new(…))` and no-argument factories
returning the builder chain. The last builder registration of a name wins.
When a complete `setup` callback registers a plugin on the app handle,
the Go setup calls `RegisterPlugin` at the same point. Existing windows
retain their original initialization scripts. Subsequent windows receive
the new script as well. For a single direct installation of an official
plugin, the compiled guest API remains available on all windows. Setup
registers the native plugin in order with window creation, using the
options and drivers selected for the target.

For a statically named `app.handle().remove_plugin("reader")` with an
ignored result, the Go setup removes the plugin before creating the next
window. It can recreate the plugin from the same factory or replace a simple
inline plugin with a different initialization script. Previously loaded
documents keep their scripts. Port conditional registrations, distinct
command implementations under the same name and unknown hooks manually.

A plugin's `setup(|app, api| …)` runs when that plugin initializes.
Migration keeps supported state registration, event subscriptions,
emissions and updates to existing windows in that callback. A later
`setup` replaces the previous one. The generated code reads configuration
at registration time. For example, a typed `PluginApi` can provide a
window title and a resizable flag through `api.config()` or a leading
`let cfg = api.config();` binding. Migration also recognizes
`app.manage(api.config().clone())` with a known settings record.
Check the migration report for callbacks that require a manual port.

Use `PluginBuilder.Setup` to receive raw JSON.
For typed configuration, `gourirt.PluginSetup` decodes `plugins.<name>`
before calling the hook. Use `gourirt.PluginUnit` for Rust's default `()`.
An absent section decodes as `null`. Invalid settings fail registration.

```go
type Settings struct {
    Title string `json:"title"`
    Limit uint8  `json:"limit"`
}
reader := gourirt.NewPluginBuilder("reader")
gourirt.PluginSetup(reader, func(app gourirt.AppHandle, api *gourirt.PluginAPI[Settings]) error {
    settings := *api.Config()
    gourirt.Manage(app, settings)
    return nil
})
```

`api.App()` returns the same application handle. For plugin-wide access
rules use `gourirt.PluginScope[Rule](api)` with a named type per plugin.
Apply the returned rules to resources in the handler. For command-specific
rules use `tauricmd.CommandScopeFromContext` during invocation.

Initialization scripts, including local `include_str!` files, keep their
order even on plugins without commands. For `on_window_ready`,
`on_webview_ready`, `on_page_load` and `on_navigation`, the generator
can translate simple native calls and URL conditions. A plugin's `on_event`
can also handle the same supported `RunEvent` branches as the app. It runs
before the app callback. A translated `on_drop` can look up a window and
update it when the plugin is removed or replaced. A callback it
cannot translate in full is marked for manual migration. Check navigation
restrictions before loading any external page.

For a local `tauri-plugin-*` Cargo dependency, `gouri migrate` also reads
the plugin's own library, permission files and guest bundle. This covers a
non-optional direct `path` dependency inside the project, including Cargo
renames, with the usual `links` name, `src/lib.rs` and a static
`tauri_plugin::Builder::new(COMMANDS)` in the build script. Gouri reads
the files without executing the script. `global_api_script_path` provides
the JS API when `withGlobalTauri` is enabled. Only a registered plugin
gets runtime handlers and its initialization script. The generated code
uses the dependency's own global scope. Port computed builds, conditional
registrations and dependencies outside the project manually.

A plugin command can share a name with an application command. The plugin only sees its own name after
the pipe. Port the handler bodies and any callback code marked for
manual migration. For example, this provides `plugin:reader|title`:

```go
var config struct{ Title string }
reader := gourirt.NewPluginBuilder("reader").
    Setup(func(app gourirt.AppHandle, raw json.RawMessage) error {
        return json.Unmarshal(raw, &config)
    })
reader.Bind("title", func(ctx context.Context, args json.RawMessage) (any, error) {
    return config.Title, nil
})
opts = append(opts, gourirt.WithTauriPlugins(reader.Build()))
```

Use `BindAsync` for asynchronous commands and `tauricmd.NewRequest` with
the local command name for raw bytes. Plugin callbacks can observe new
windows and webviews, navigation, page loads and run events. Plugins can
register URI schemes. `gourirt.RegisterPlugin` and `gourirt.RemovePlugin`
work on a running app. Registration does not grant permissions.

A generated handler receives its Tauri `CommandScope<T>` and
`GlobalScope<T>` arguments as separate `tauricmd.Scope[T]` values with
`Allow` and `Deny` slices. Apply the resource policy in the handler.
`Matches` checks deny entries first. If an allow entry is required, also
check that `Allow` is nonempty. An inline plugin defined by the app uses
the app's global scope, just like a command defined in the same Rust crate.
For a Go implementation of a separate `tauri-plugin-reader` crate, use
`tauricmd.GlobalScopeFromContext[Rule](ctx, "reader")`. Implement any
custom Rust scope conversion in Go.

To query a desktop webview outside an invocation, call
`gourirt.ResolveCommandScope[Rule](view, "reader", "open")`. It uses the
current URL, parent window and webview label, including after reparenting.
Check the error first. A nil result means the command has no access. An
allowed command returns a snapshot with separate `CommandScope` and
`GlobalScope` values, even when their lists are empty. Use the invocation's
own scopes when handling a command.

Conditional or computed plugin
registrations and external Rust implementations can require manual wiring.

With `app.withGlobalTauri`, a migrated project installs the core script and
each linked plugin's guest script in Cargo order. A page can check
`"dialog" in window.__TAURI__` to tell whether the dialog script was linked.
It also sees the same objects through `window.__TAURI_IIFE__` and the
individual script bindings such as `window.__TAURI_PLUGIN_DIALOG__`.
This does not grant permission to run a command.

Tauri can include a plugin's global JavaScript even when `#[cfg]` removes
its `.plugin(...)` call. For direct registrations with `init` or `Builder`,
the generated backend follows the target and feature conditions on the
statement, enclosing blocks and function. On a target without a registration
it uses `tauriplugin.GuestOnly`. With `withGlobalTauri` the page can still
find the compiled API, but invoking an authorized command returns the same
missing-plugin error as Tauri. The same applies to a dependency omitted
from all registrations when a Tauri builder runs or builds an app with
`generate_context!` and every plugin call can be resolved. For source
fragments and indirect registrations, migration retains the dependency
fallback for plugins without a resolved call. Check those by hand.

`gouri migrate` adds the ones that it finds in `Cargo.toml` to the new
`main.go` and prints which npm packages have to keep their original name. The
SQL plugin uses `@tauri-apps/plugin-sql` with the same `sqlite`, `mysql` and
`postgres` features as the Rust project. When Cargo target tables or
platform overrides select different plugins, the generated registrations
check `runtime.GOOS` and `runtime.GOARCH`. Check the warnings for callbacks, unresolved builder options and plugins that have
no counterpart.

Migration carries over static opener link handling and autostart arguments,
the app name and the macOS launcher when a single builder sets them.
It also reads the launcher and literal arguments passed to
`tauri_plugin_autostart::init`. This leaves the current login startup
setting unchanged. The source `Cargo.lock` determines the `auto-launch`
file format. Linux versions before 0.6.1 join arguments literally, so check
paths and arguments that contain spaces. Version 0.5 checks only the
current user's Run key on Windows. Before plugin 2.6, disabling an absent
Windows entry returns an error. Gouri keeps Windows executable paths
with spaces quoted, escapes XML text on macOS and keeps multiline values
on a single Linux `Exec` line even for these older releases.

For `tauri-plugin-log`, migration preserves simple
target lists and appends in order, literal file paths and names, levels,
time zones, rotation, size limits and startup behavior. `clear_format()`
maps to `tauriplugin.LogClearFormat()` and sends the original message.
A subsequent `timezone_strategy` restores the time, level and target.
In a webview location, `::` separates module names. A slash in a URL
or file path does not select a parent module's log level. Builder and target
filters can combine level comparisons and literal target checks with `&&`,
`||` and `!`. This includes `starts_with`, `ends_with` and `contains`.
Simple `format` callbacks can pass `format_args!` to `out.finish`. Use the
message, `record.args()`, `record.level()` or `record.target()` in display
fields. Numbered arguments, named arguments, message captures and escaped
braces work. A target formatter receives the builder's formatted message.
For `file()`, `line()` and `module_path()`, migration supports
`unwrap_or_default()` and `unwrap_or` with a literal. These callbacks use
`LogFormatWithSource` or `LogTarget.FormatWithSource`. The webview location
forms part of the target and leaves the module path unset. An empty file name
or a line number of zero still counts as supplied.
Filters and `level_for` accept the plugin's `WEBVIEW_TARGET` constant.
The first formatter can read webview `keyValues` using `LogSource.KeyCount`,
`KeyValue` and `KeyValueOr`. A target sees no keys after the builder has
finished formatting, including after `clear_format()`. Migration recognises
`key_values().count()` and literal key lookups followed by
`and_then(|v| v.to_borrowed_str())` or `map(|v| v.to_string())` with an
empty or literal fallback.
Port other callbacks and paths computed at runtime in Go. A warning
means the builder was left at its defaults, including its log destinations.
Check these before running with production data.

For `tauri-plugin-global-shortcut`, a direct `with_shortcut` or
`with_shortcuts` call with literal names becomes `tauriplugin.Shortcuts`.
This includes the desktop setup block and a plugin bound to a local
variable before registration. Setup calls through `app.global_shortcut()` and
`app.handle().global_shortcut()` keep the order of `register`, `register_multiple`,
`unregister`, `unregister_multiple` and `unregister_all` with literal names
or string constants. A `Shortcut::new` constructor can combine an explicit
`Code` with Control, Alt, Shift and Super. Handler branches can use
`shortcut.matches` together with a press or release test. A branch can
test `is_registered`, including a negated test and an `else` block.
The setup callback may bind the shortcut service and individual shortcuts
to local variables. A handler can compare those keys or match the two
shortcut states, with a wildcard for an ignored arm. The generated callbacks for `with_handler`,
`on_shortcut` and `on_shortcuts` can distinguish presses from releases,
look up a window at delivery time, and emit the key name, event ID and
press state. The local handler runs before the plugin-wide handler.
For callbacks that need custom code, use `tauriplugin.OnShortcutEvent`
or `tauriplugin.RegisterShortcutEvents` to receive the app manager and
`ShortcutEvent`. Port computed lists manually.
Check `isRegistered` on the page before and after unregistering a shortcut.
The plugin version in `Cargo.lock` determines registration errors. The
0.6 series of `global-hotkey` used different messages until the plugin
updated it in 2.2.1. On X11, F13 to F24 need plugin 2.3.2 or later and a
keyboard layout that maps those keys.

For `tauri-plugin-process`, check the runtime selected by `Cargo.lock`.
Before `tauri-runtime-wry` 2.12, the exit request event carries the code
passed to `exit`, but a normal exit through the event loop returns status
zero. From 2.12 on, the event loop passes the code to the operating system.
Without a resolved runtime version, Gouri uses the latter behavior.

On macOS, Tauri before 2.12.2 restarts the executable named in the app's
`Info.plist` and inherits the caller's streams. Starting with 2.12.2 it
tries LaunchServices first, and starts a detached executable if that
fails. From 2.12.6 it also passes `-g` to `open` to avoid taking focus.
Gouri selects this behavior from the source `tauri` crate version.

On Linux we observed that Tauri 2.7.0 with `tauri-plugin-process` 2.0.0,
2.0.1 or 2.2.0 could stall during restart. Gouri uses the nonblocking
restart request for all three. Test startup arguments and pending store
writes when updating an app from those versions.

For `tauri-plugin-single-instance`, migration keeps the `semver` and
`deep-link` features and a literal Linux `dbus_id`. Check the generated
`tauriplugin.SingleInstanceSemver()`, `tauriplugin.ForwardDeepLinks()`
and `tauriplugin.DBusID` options. Keep `Cargo.lock` available during
migration so an existing instance and a migrated one can communicate.

For direct `init` and `Builder::callback` registrations, migration
recognizes window lookups, show, unminimize, focus, title changes and
`emit` or `emit_to` calls using the argument vector and working directory.
This includes tuples, simple `Serialize` records with field renames,
and `serde_json::json!` objects with literal keys. The original application
receives the event and looks up its window on each launch. An empty
callback does nothing beyond the plugin's own deep-link handling.

Port custom conditions, logging, serializers or application logic as one
callback with `tauriplugin.SingleInstanceWithApp`. Its first argument
is a `tauriplugin.Manager`. Call `gourirt.AppHandleFor(manager)` to get
the original app handle. The callback does not run on the main thread.
Treat arguments and paths from another process as untrusted input.
Check these cases before relying on the callback.

- With plugin 2.2.1 through 2.3.0 and `zbus` 5.9 or later in the 5.x
  series, a new Linux process takes over the bus name. Both processes
  can stay open and write to the same data. Migration warns about this
  combination. Plugin 2.3.1 restored forwarding.
- Before 2.2.4 on macOS, the callback sees the first process's working
  directory. Before 2.5.4 on Windows, a pipe inside an argument can
  split it into multiple arguments.

For a link that starts the app, read `tauriplugin.OpenedURLs(app)`.
A nil result means that no link was supplied. A later launch arrives
through `tauriplugin.ListenOpenURLs`. Use the returned subscription ID
or the callback's `OpenURLEvent.ID` with `AppHandle.Unlisten`. Each
callback receives a separate list of URL strings. These events can also
come from a webview. Validate the scheme and destination before use.

Migration keeps direct `register_all`, `register` and `unregister` calls
in setup, including supported platform guards. It also recognizes an
`if let Some(urls) = app.deep_link().get_current()?` branch and
`on_open_url` listeners with a captured app handle, window operations
and event forwarding. Check the startup and second-launch paths separately.
Custom routing or other callback logic needs a Go implementation.

The `tauri-plugin-deep-link` version also affects the operating system's
handler registration. On Windows, versions before 2.2.1 query the current
user's registry and report a missing registration as an error. On Linux,
versions before 2.4.7 leave executable paths unquoted, so paths with spaces
may fail to launch. Before 2.5, unregistering can leave a handler in the
desktop database. Starting in 2.6.2, removing an association preserves
other handlers and comments in `mimeapps.list` and checks command status.
Version 2.6.3 tolerates a missing `update-desktop-database`.

For `tauri-plugin-window-state`, migration recognizes a single builder with
static state flags, file name, excluded windows and labels whose initial
restore is skipped. It resolves simple constants and target-specific flags
at build time. Static flags can use bitwise operators, `union`, `difference`,
`intersection`, `symmetric_difference` and `complement`. Numeric
`from_bits_truncate` and `from_bits_retain` values are supported. In a
zero-argument flag function or before the plugin builder, one local mask
can be updated with `insert`, `remove`, `toggle`, `set` with a fixed boolean,
and bitwise assignments. The translator preserves per-target updates.

A `map_label` closure can group related windows in a single
profile. For example, `|s| s.split('-').next().unwrap_or(s)` maps both
`editor-1` and `editor-2` to `editor` before testing the filter. Check the
migration warnings for custom callbacks and port any omitted options in
`main.go` before running with an existing profile. A different
filename can cause the app to start without a saved layout.

When porting code that saves a layout before hiding a window, call
`tauriplugin.SaveWindowState(app, flags)`. Use
`tauriplugin.RestoreWindowState(app, label, flags)` to restore selected
properties. Both use the same cache as the page. The configured filename
is available through `tauriplugin.WindowStateFilename(app)`. A relative
name resolves from the app configuration directory. An absolute path
replaces that directory. An explicit empty name leads to a save error.

The setup translator keeps calls such as
`app.handle().save_window_state(flags)?`, `window.restore_state(flags)?`,
and `window.set_title(&app.handle().filename())?` when the plugin is
registered for the desktop targets and the flags can be resolved. A
restoration inside an `if let Some(window)` lookup stays conditional.
A setup call that saves immediately can capture the position before
the window manager places the window, just as it can with Tauri.

In a generated desktop app, `RegisterMigratedCommands` registers the exact
command names used by `invoke`. Check the list against `generate_handler!`
and the names used in the frontend. Migration resolves static Rust paths,
imports, type aliases, re-exports, `rename` and `rename_all`. Commands with
distinct wire names get separate Go methods even if both names convert
to the same Go identifier. If the Tauri builder runs or builds the app with
`generate_context!` and no `invoke_handler` is present, the generated app
exposes no application commands. Source-only discovery still lists functions
marked with `#[tauri::command]`.

As in Tauri's `generate_handler!`, the first active registration for a
wire name wins. Migration selects recognized platform guards on handler
entries, command functions and entry points at build time. It follows
`if cfg!(...)` and `if !cfg!(...)` conditions on plugin and command
registrations, including nested branches and `else if`. For these registrations,
`debug_assertions` follows the app's Cargo `dev` or `release` profile.
Migration reads `debug-assertions` and per-package overrides from the
workspace root. The generated backend selects the dev profile when
`gourirt.IsDevelopment()` is true. Check custom profiles, compiler flags
and conditions that depend on application code separately. It can resolve
separate desktop and mobile registrations when the targets are disjoint.
The scanner follows conditions on `mod` declarations into `name.rs`,
`name/mod.rs` and literal `#[path]` overrides within the scanned `src` tree.
It also follows `cfg_attr` conditions on paths and `cfg` predicates. When
a builder receives consecutive `invoke_handler` calls, the last active
call replaces its predecessor. This includes a chain of calls and adjacent
assignments that pass the same builder along.
With a Cargo manifest, it evaluates local `cfg(feature = "...")` flags for
each platform using the defaults, aliases and `build.features` in the
merged Tauri configuration. This also applies to named Serde fields and
their input and output keys. Dependency features such as `tauri/tray-icon`
do not become local flags. If the original build uses additional Cargo
command-line flags, custom build-script conditions, arbitrary macros or
overlapping builders, check those by hand. When a handler list cannot be resolved, migration
warns and retains the discovered commands. Review that list before exposing
the backend. The library-mode `BindStruct` API also supports Go aliases.

Generated desktop apps run plain Rust `fn` commands on the main thread,
including renamed commands. An `async fn` or a `#[tauri::command(async)]`
command runs on its own goroutine. Migration uses Tauri 2.12.7's thread
assignments for core commands as well. For example, reading the app's
version runs on the main thread, and showing a popup menu is asynchronous.
If you keep a previous `main.go`, pass the synchronous command names to
`gourirt.WithMainThreadCommands`.

A command that takes a chrono `NaiveDate`, `NaiveTime` or `NaiveDateTime`
receives a validated, normalized string in Go. For example, `"8:03"`
becomes `"08:03:00"`. A combined date and time needs a capital `T` and
a seconds field. `DateTime<Utc>` converts the instant to UTC,
`DateTime<FixedOffset>` retains the offset and `DateTime<Local>` uses
the host time zone. These rules apply to chrono's default serde
representation. Go commands that construct their own replies should
format the returned strings the same way. Missing fields with
`#[serde(default)]` use the Unix epoch, expressed in the field's zone.
For a naive date or time this is `1970-01-01` or `00:00:00`.

A field annotated with `#[serde(with = "chrono::serde::ts_milliseconds")]`
uses an `int64` count of milliseconds since the Unix epoch. The bindings
also handle seconds, microseconds and nanoseconds and the corresponding
`chrono::naive::serde` adapters. An `_option` adapter uses `*int64` and
accepts JSON null. Add `#[serde(default)]` to allow an omitted key. Keep
the original unit when returning a value and account for JavaScript's
safe integer range when passing high-precision timestamps.

The generated handlers decode named arguments in declaration order. Missing
required values, null, a key in the wrong case and an out-of-range integer
can produce different errors. Test invalid calls as well as successful ones.
The WebView fixture in `pkg/migrate/testdata/invoke` compares both against
a pinned Rust reference. A normal `Vec<u8>` result is a JSON array. A raw
IPC response is a different type.

Rust `char` inputs use Go strings containing one Unicode scalar value.
This also applies to map keys. An emoji such as `💡` is one scalar, while
`👋🏽` consists of two. A defaulted `char` has the value `"\x00"`. Use
a single scalar when returning a `char` from the Go implementation.

The generated bindings for `std::time::Duration` and `std::time::SystemTime`
use `tauricmd.Duration` and `tauricmd.SystemTime`. Both accept a pair or the
named Serde fields. Results use `secs` and `nanos` for a duration,
`secs_since_epoch` and `nanos_since_epoch` for a timestamp. Keep nanoseconds
below one billion when constructing a result in Go.

Nonzero integer inputs retain their original widths and reject zero,
including in map keys and collections. Return a nonzero value in Go.
Sets of supported scalars discard duplicates on command input and
output. `tauricmd.BTreeSet[T]` sorts the values, `tauricmd.IndexSet[T]`
keeps insertion order and `tauricmd.HashSet[T]` keeps the first occurrence
in Go. Rust does not guarantee a particular `HashSet` iteration order.
For custom equality or ordering, port the Rust `Eq` and `Ord` logic
with the command. Review signatures that previously used plain slices.
A byte set is a JSON array, including when empty. Sets of `PathBuf`
compare path components and retain the first spelling, so `a//b` and
`a/b` share one entry. A leading `./` remains significant. Use
`tauricmd.PathBuf` for individual elements of these sets.

For scalar keys, `indexmap::IndexMap<K, V>` uses
`tauricmd.IndexMap[K, V]`. Use `Get` and `Insert` to read and update
entries, `ShiftRemove` to delete a key and `All` to iterate in order.
The zero value is an empty object. By default, Tauri visits keys in the
order of its sorted `serde_json::Value`. With `serde_json/preserve_order`
the visitor keeps the incoming order. Replacing a key keeps its position.
Generated bindings that used a plain Go map need these methods instead
of map indexing.

Numeric and path keys use `tauricmd.BTreeMap[K, V]` for Rust `BTreeMap`.
Command replies follow Rust key order, so `-21` precedes `-8` and `-1`.
Go map indexing still works and an ordinary Go `range` is unordered.
For `PathBuf` keys, deserialization keeps the first spelling and the last
value among equivalent paths. Use distinct paths when building a reply
by hand. `IndexMap` also compares path components for lookup and removal.

Application structs with `#[serde(flatten)]` check required fields before
passing the remaining entries to the flattened member. Flattened JSON
values use the same number types as other command arguments. Integers in
Go `any` values may now be `int64` or `uint64`, preserving large values.

An application binding for `[u8; 4]` uses `[4]byte`. The generator preserves
literal lengths from 0 to 32, including nested arrays and arrays in aliases.
For a symbolic length such as `[u8; N]`, verify the size when porting the
command. A tuple such as `(String, i8)` becomes a generated Go struct
with `Item0` and `Item1`. Its JSON representation is a positional array.
Each position is required, including the null slot for an absent `Option`.

A one-field tuple struct uses `Value` and sends the inner value. A unit
struct sends null. For an enum with data, the generated Go struct holds
the selected case in `Variant`. For example, `enum Edit { Reset, Zoom(u8) }`
maps to `Edit{Variant: EditZoom{Value: 2}}` for the second case. The page
receives `{"Zoom":2}` with the default external tags. For untagged inputs
the first matching case wins. Serde field and variant names may differ on
input and output. Aliases only apply to input. Review custom serializers
and deserializers when porting Rust implementations.

For a Rust `tauri::ipc::Request<'_>`, read the original body with
`request, ok := tauricmd.RequestFromContext(ctx)`. When `request.Raw` is
true, `request.Body` contains bytes, including a possible zero-length body.
Otherwise it contains JSON. Read headers with `ipc.HeaderFromContext`.
A newly generated desktop app passes raw requests to those commands
without building a JSON array first.

When the Rust result is `tauri::ipc::Response` or `InvokeResponseBody`,
return `[]byte` for an ArrayBuffer or a string containing serialized JSON.
Explicit `ipc.NewRawBinary(data, "")` and `json.RawMessage` also work.
A JSON object containing only `__gouri_binary_b64__` stays an object on
the Tauri command bridge. Use `ipc.NewRawBinary` for raw command results.
The Gouri bridge continues to decode `ipc.BinaryResponse`.
Use `tauricmd.Bytes` for a JSON array of numbers in a struct.

For `Result<T, E>`, a Go error rejects the promise with its message. Use
`tauricmd.Reject(value)` to preserve a serializable error value. For
example, `return "", tauricmd.Reject(map[string]any{"code": 7})` lets a
frontend catch handler read `err.code` as a number. A Go error containing
the text `{"code":7}` reaches JavaScript as a string.

The generated command arguments keep the callback tokens for Tauri IPC
channels. For example, port a Rust `on_event: Channel<Progress>` parameter
using `ch, err := b.openChannel(ctx, args.OnEvent)` in the generated main
package. Open the channel before returning from the handler, even if a
goroutine sends the updates later. Handle the error, call `ch.Send(progress)`
for each update and call `ch.Close()` when the stream finishes. The generated
handler closes any decoded channel it never opened, including when a later
argument fails to decode. The helper sends updates to the invoking
webview even when it moves to a different window. Delivery stops if that
document navigates away or closes. For a Rust `InvokeResponseBody::Raw`
chunk, use `ch.Send(ipc.NewRawBinary(data, ""))`. The page receives an
`ArrayBuffer`. Migration keeps existing main.go files, so an older entry
point may need the helper from a freshly generated project.

For a `JavaScriptChannelId` embedded in a request struct, use
`ch, err := args.Subscription.OnData.ChannelOn(ctx)` to send messages to
the calling document. Decoding an ID alone leaves the callback registered.
Close each stream you open.

Use `gourirt.WithChannelInterceptor` for a Rust `Builder::channel_interceptor`.
The last registered hook receives the sending webview, callback ID, message
index and encoded body before inline delivery or queuing. Inspect `body.Kind`
to select `body.JSON` (serialized text) or `body.Raw` (a byte copy). A
`Vec<u8>` sent as JSON becomes a numeric array. Use `ipc.NewRawBinary` for
an `InvokeResponseBody::Raw` buffer.

Return `false` for normal delivery. Return `true` only when your handler
takes responsibility for that index. The frontend `Channel` waits for
missing indices, including before unregistering at the end. The end marker
bypasses the interceptor. Hooks may run concurrently and may close a stream.
The last active send delivers the end marker in that case.

Migration recognizes simple predicates on the label, callback ID, index
or body variant. Port custom delivery code as a whole in `main.go`.

For Tauri v2, `gouri migrate` sets `app.tauriWindowDefaults`. An empty
window list stays empty, explicit blank titles stay blank, and macOS title
bar styles leave Linux decorations alone. A window with `create: false`
remains in the configuration for the backend to create later. A window
with `visible: false` still starts unless creation is disabled.

Migration follows the app builder through adjacent local bindings,
reassignments and shadowing, including a local import of `tauri::Builder`.
If a branch, helper or unrelated statement breaks that chain, review
the setup and run callbacks.

Use `gourirt.WithInvokeSystem(source)` to port `Builder::invoke_system`.
Each call replaces the transport script and discards earlier appends.
Even an empty string replaces the default. Keep the app's message handler
and any custom protocol it uses together. Gouri does not inject its direct
bridge into a replacement. For a custom protocol or application-specific
message handling, check the migration report for any Go code still needed.

`WithInvokeInitializationScript` appends to the native invoke script
before Tauri installs the public JavaScript API. Like
`append_invoke_initialization_script`, it joins the fragments verbatim.
Migration supports string literals, a single immutable local binding,
string constants and project-local `include_str!` scripts. Use
`WithInitScript` for ordinary document initialization.

On Windows and Linux, `gourirt.WithAnyThread()` lets a worker call `Run` or
`RunReturn`. The event loop stays on that OS thread. If you create windows
before `Run`, call `runtime.LockOSThread()` before `NewApp` and keep the
goroutine pinned through `Run`. macOS still requires the main thread.
Migration preserves platform guards on a standalone reassignment such as
`#[cfg(windows)] let app = app.any_thread();`. Port the code that starts
the worker in Go.

`WithDeviceEventFilter` sets the initial filter. `WithMacOSDefaultMenu`
and `WithActivateIgnoringOtherApps` control the default menu and initial
activation on Mac. Both default to enabled. A macOS-only reassignment
of the same builder can include these two options. Review any other
conditional builder code before porting it. The [desktop startup
example](../pkg/migrate/testdata/desktop-startup) covers initialization
in two windows, two URI handlers and intercepted channel messages.

For `Builder::setup`, migration follows a direct closure, a named function
taking `&mut tauri::App`, or a closure forwarding its argument and result
to such a function. The named function can live in another project module.
It must have one definition across all desktop targets. Resolve dynamic
dispatch or additional application logic in Go.

Migration can transfer a sequence of `WebviewWindowBuilder::from_config` and `WebviewWindowBuilder::new`
calls to a new `main.go`. Configuration indices refer to the active
platform's `app.windows` at startup. The selection can use an index,
`first()`, `last()`, `get(index)` or `iter().find(|w| w.label == "tools")`.
The generator follows a local binding and preserves both branches of an
`if let Some(...)` selection. A required selection such as `get(1).unwrap()`
stops startup if the declaration is missing. A computed index or an unknown
predicate leaves the callback for manual migration.

For `WebviewWindowBuilder::from_config`, a local mutable clone can also
override fields such as `title`, `label`, `url` and `width` before creation.
Later edits to the clone leave the original declaration and windows
already created from it unchanged.

A setup loop can visit `&app.config().app.windows` or use `.iter()`.
For example, `.iter().filter(|w| !w.create)` visits the declarations
that Tauri leaves for manual creation. Supported selectors include
literal `skip` and `take` counts before a filter. Conditions on the label,
`create`, `visible` or `resizable` can also guard actions inside the loop.

New windows take a literal label
and a `WebviewUrl`. Windows and child webviews can use `default()`, an
`App` path, or an explicit `External` or `CustomProtocol` URL. The last two
accept a valid literal or string constant parsed with `Url::parse` or
`.parse()`. Computed addresses keep the full setup in the migration report
for manual porting. Common setters such as
`title`, `position`, `inner_size`, `center` and `visible` keep their
source order. A window builder can get its size from `f64` constants,
or a physical size from `u32` constants passed to `set_size`. Physical
positions use `i32`. Boolean controls accept literal flags, typed
constants and supported `cfg!(...)` expressions, including negation.
For example, `.devtools(cfg!(debug_assertions))` follows the original
Cargo profile. Imported constants and alias chains resolve in the
declaring module. Review values computed at runtime and definitions
that have conditional attributes.

Literal `initialization_script` and
`initialization_script_for_all_frames` calls keep that order too. The
latter also runs in child frames. Only use it for code suitable for every
frame. The [startup example](../pkg/migrate/testdata/setupwindows)
checks both scopes with the same page on two Tauri versions.

The builder accepts a literal 16-byte array for `data_store_identifier`
and `profile_identifier`, including repeats such as `[0x34; 16]`. A Rust
`const` declared as `[u8; 16]` can also supply that array, including
through a module import or an alias. Review conditional definitions. A data
store ID alone selects a store on macOS 14 and later. A profile ID takes
precedence there and also selects a WebView2 profile on Windows.
`browser_accelerator_keys(false)` disables WebView2 browser shortcuts.
These settings do not select a different data store on Linux.

In Go commands, `AppHandle.FetchProfileIdentifiers` and `RemoveProfile`
use the application's native profiles on macOS and Windows. Pass a
completion callback. Check both the returned dispatch error and the
error passed to the callback. The callback can run immediately or on
the main thread later. Do not wait for it from a UI callback. A
successful empty list encodes as `[]`. Close all views that use a
profile before removing it. On Windows the profile may remain in use
until WebView2 has released its files. The older
`FetchDataStoreIdentifiers` and `RemoveDataStore` methods refer only to
macOS WebKit stores. On unsupported systems the native methods report
an error. The JavaScript plugin keeps Tauri's portable empty result or
no-op behavior on those systems.

In Linux WebKitGTK comparisons with Tauri 2.12.7 and 2.13.1, an
incognito window opened first ran the app page. When opened after a
regular window with the same data directory, it appeared in
`getAllWindows()` but its page did not respond during the check in either
runtime. Verify that the page itself loads if you use this arrangement.

String literals follow Rust's escape rules, including `\u{1f4ac}` and
continued lines. Labels, app paths, titles and scripts can also refer to
string constants. A startup script can use `include_str!("init.js")`
directly or through a `const`. Migration reads a UTF-8 `.js`, `.mjs` or
`.cjs` file inside `src-tauri` relative to the Rust file containing the
macro. The generated Go code embeds the original bytes. If the script
changes, update the generated setup as well.

The same callback can look up an existing window with
`app.get_webview_window("main").unwrap()` or `.expect("main")`. The Go
callback uses `runtime.GetWebviewWindow(app, "main")` and returns an error
if lookup fails. This call requires a single matching webview. Adding a
child webview prevents that lookup until the child closes.

For `if let Some(w) = app.get_webview_window("editor")` the generated
callback checks for the window at that point in setup. It also keeps an
optional `else` block. For instance, an app can show a window if it exists
and build it from configuration otherwise. The two branches can refer to
earlier windows. A local binding ends with its block.

Migration also handles `if let Ok(w) = builder.build()` and
`if let Some(w) = builder.build().ok()`. A successful build binds the new
window inside the block. A duplicate label takes the optional `else`
branch, even if the previous window is still open. A `?` on
`from_config(…)?` still propagates a configuration error before either
branch runs.

To attach a dialog to a window, pass a previous lookup or build result to
`.parent(&main)?`. The Go equivalent is `.Parent(main)` on the builder.
Windows uses the parent as the owner, Linux sets the transient parent,
and macOS adds a child window. Parent handles belong to the original
window. A replacement with the same label does not inherit the handle.
Failure to obtain the parent stops configuration even for `BuildOptional`.
For platform-specific relationships, `Owner` on Windows and `TransientFor`
on Linux are available on both window builders. `InnerSizeConstraints`
on each builder preserves logical and physical units independently.

Migration transfers literal `data_directory`, `extensions_path` and
`proxy_url` settings on both webview windows and child webviews. Paths
use the same base as in the original process. Choose a matching working
directory when using relative paths. The underlying webview engine
determines support for these settings and for WebKit's
`limit_navigations_to_app_bound_domains`.

The lookup returns a `runtime.WebviewWindow`. Its `SetSize` and
`SetPosition` methods accept logical or physical coordinates. For example,
`w.SetSize(gourirt.LogicalSize{Width: 402.5, Height: 267.25})` keeps the
fractional values until the platform applies its rounding and scale
factor. `w.SetMinSize(nil)` removes the minimum. Migration handles literal
`LogicalSize::new` and `PhysicalSize::new` calls, the corresponding
positions, typed missing limits such as `None::<Size>`, `set_theme` and
`set_zoom`. Use `gourirt.ThemeSystem` to clear the theme override.
`set_background_color(Some(Color(r, g, b, a)))` applies the four channels
to the window and the webview in that order. `None` clears the override.
On macOS, `set_title_bar_style` also works after creation.

In a desktop command, call `gourirt.WebviewWindowFromContext(ctx)` for
a Rust `WebviewWindow` parameter. Use `w.URL()` to read the current
address and `w.Navigate(absoluteURL)` to navigate through the webview's
policy. `w.EvalWithCallback(script, func(result string) { … })` returns
the native engine's serialized result in the callback. For instance, a
JavaScript string includes the JSON quotes. For objects, decode the JSON
before reading properties since the engine may vary the key order.
`Print` and `ClearAllBrowsingData` also use the attached webview.

Both `gourirt.Webview` and `gourirt.WebviewWindow` expose `WebviewCookies`.
Use `CookiesForURL(absoluteURL)` for the HTTP or HTTPS address you need,
`Cookies()` for the complete webview store, and `SetCookie` or
`DeleteCookie` with a `gourirt.Cookie`. The browser applies the domain,
path and other attributes. A missing attribute is `nil`. Cookie results
from an empty store are non-nil empty slices. On Windows read cookies
in an async command or worker goroutine so WebView2 can finish the
request on the UI thread. The HTTP client plugin has a separate store.

Use `gourirt.WindowControls` for operations common to a `Window` and a
`WebviewWindow`. For example, a backend can set a minimum width in logical
units and an independent height limit in physical pixels.

```go
limits := gourirt.WindowSizeConstraints{
    MinWidth:  gourirt.LogicalUnit(320),
    MaxHeight: gourirt.PhysicalUnit(1080),
}
if err := w.SetSizeConstraints(limits); err != nil {
    return err
}
return w.SetCursorIcon(gourirt.CursorIconCrosshair)
```

`CursorPosition` reports screen coordinates. `SetCursorPosition` accepts
a position relative to the window. Use `gourirt.SetWindowIcon(w, image)`
with a backend image. Pass nil to `gourirt.SetWindowOverlayIcon` to remove
a Windows taskbar overlay. Badge counts, badge labels, attention requests,
effects and progress bars follow the native platform restrictions. A
successful call can have no visible effect on an unsupported desktop.

A Go command can use Tauri's native window and webview objects. On the
UI thread, call `GTKWindow` and `DefaultVBox` on Linux, `NSWindow` and
`NSView` on macOS, or `HWND` on Windows. These handles belong to the
window and are valid only while it exists.

Use `Parent` with a managed parent in the same application. When
integrating with a native window outside Tauri, both window builders
also accept a borrowed platform handle. Linux `TransientForRaw` takes a
GtkWindow. macOS `ParentRaw` takes an NSWindow. On Windows `OwnerRaw`
creates an owned top-level window, whereas `ParentRaw` creates a child
within the parent HWND. Keep the native parent alive through `Build`,
and never accept a native handle from the page.

Use `WithWebview` on either a `Webview` or a `WebviewWindow`. The
callback runs on the UI thread and may run before the call returns.
Linux supplies `Inner` (WebKitWebView). macOS supplies `Inner` (WKWebView),
`Controller` (WKUserContentController) and `NSWindow`. Windows supplies
the WebView2 `Controller` and `Environment`. Use those objects only
inside the callback. Never release them or pass their addresses to
JavaScript. To handle a view closing before dispatch, provide an optional
drop callback. A dispatch error may also trigger that callback.

`WindowBuilder` and `WebviewWindowBuilder` both accept `Icon` and
`Effects`. These methods copy the pixels, effect list and optional fields
when called. Use `SetIcon` and `SetEffects` on an existing window, or
`SetEffects(nil)` to clear its effects. Migration recognizes literal
`Image::new` and `Image::new_owned` byte arrays, the app's default icon
and `EffectsBuilder::new()` chains. It preserves effect order and
`clear_effects()`. A missing required icon still fails setup when the
builder's final result is discarded.

Migration also translates literal cursor, badge, attention, progress,
fullscreen and size constraint calls on a setup window. It preserves
`Some(0)` as a pointer to zero and `None` as nil. Use `gourirt.Some` when
writing a pointer argument in Go. A literal `Url::parse("…")?` can supply
`navigate`. Dynamic arguments or a struct update from a variable cause a
setup warning so that the backend author can preserve the original order.

A statement such as `let _ = view.hide();`, `view.hide();` or
`view.hide().ok();` runs the call and discards its result. A trailing
`?`, `.expect(...)` or `.unwrap()` still checks for an error, including
inside `let _ = ...;`. The Go builder's `BuildOptional` corresponds to
`from_config(...)?.build().ok()`. It reports a missing parent during
configuration and returns a nil window for a failed build.

A local builder can span adjacent statements. For instance, a
`let mut builder = WebviewWindowBuilder::from_config(…)?;` binding can be
updated with `builder = builder.visible(false);` before `builder.build()?;`.
A new `let` may also take ownership of the builder. The target can select
an update to the same binding. For instance, this option only affects
macOS, even when migration runs on Linux.

```rust
let builder = tauri::WebviewWindowBuilder::from_config(app, &app.config().app.windows[1])?;
#[cfg(target_os = "macos")]
let builder = builder.title_bar_style(tauri::TitleBarStyle::Overlay)
    .traffic_light_position(tauri::LogicalPosition::new(12.0, 18.0));
builder.build()?;
```

The generated application evaluates supported target and development
conditions before applying the next option. Options keep their order.
A `#[cfg(…)]` block can also assign back to a mutable builder, as in
`{ builder = builder.hidden_title(true); }`. A block that creates or looks
up a window keeps its bindings local. The same conditions can guard a
single call or an `if let` with its fallback.

Window controls on macOS require decorations and an overlay title bar.
`prevent_overflow_with_margin` retains logical or physical units. Keep
the callback manual if it runs other operations between construction
and the build or if it uses a predicate migration cannot resolve.

Use the result of a lookup or `.build()?` for later calls, or call a
method directly on the new window. For instance, in
`let _ = builder.build()?.show();` the build must succeed even though
the callback ignores a failure to show the window. Migration keeps
the order of operations such as `hide`, `set_title`, `center`, `show` and
`set_focus`. For example, `splash.close()?;` requests a close after the
editor opens, while `splash.destroy()?;` skips the close request. A hidden
window still appears in `getAllWindows()`. The callback can also `reload`
a webview or call `eval` with a static script. Those scripts run through
the webview dispatcher at the point of the call. Document-start scripts
still belong on the builder.

An unsupported call or an unrecognized condition leaves the entire
callback for a manual port. For example, a Go setup hook can reveal a
window that started with `visible: false`.

```go
gourirt.WithSetup(func(app core.App) error {
    editor, ok := gourirt.GetWebviewWindow(app, "editor")
    if !ok {
        return fmt.Errorf("editor is missing")
    }
    if err := editor.SetTitle("Ready"); err != nil {
        return err
    }
    return editor.Show()
})
```

A literal `theme(Some(Theme::Dark))` becomes `Theme(gourirt.ThemeDark)`.
Use `Theme(gourirt.ThemeSystem)` for `theme(None)`. The builder also
accepts four RGBA bytes in `BackgroundColor`, a background throttling
policy and a native scroll bar style. These settings have the same
platform limits as the native webview. For example, the Fluent overlay
style only changes WebView2. `DisableJavaScript()` also disables page
calls to the application.

If a call depends on runtime data, an unsupported method or
other setup work, port the callback together with its conditions. Review
any existing `main.go` that migration kept. Without a startup window or
a setup hook the process can run without opening a window.

On desktop, `runtime.WithSetup` runs on the event loop after startup
windows and assets are ready, before plugins see the ready event. Use
`runtime.WindowByLabel(app, "main")` to get an open window. To create
a second window with `create: false` and open a new one, add this option
before calling `runtime.NewApp`.

```go
opts = append(opts, gourirt.WithSetup(func(app core.App) error {
    if _, err := gourirt.WebviewWindowBuilderFromConfig(app, cfg.App.Windows[1]).
        Title("Panel").Build(); err != nil {
        return err
    }
    _, err := gourirt.NewWebviewWindowBuilder(app, "preview", "preview.html").
        InnerSize(480, 320).Center().Build()
    return err
}))
```

`NewWebviewWindowBuilder` starts with the native defaults of Tauri's
`::new`, which can differ from the defaults of a configuration entry.
Position and size use logical pixels, including fractional values.
Both builders share the usual window labels, IPC policy and lifecycle.
You can still pass an unmodified entry to `app.CreateWindow`.

In a command, `AppHandleFromContext(ctx)`, `WindowFromContext(ctx)`,
`WebviewFromContext(ctx)` and `WebviewWindowFromContext(ctx)` give you
handles to the same application. Pass any of them to a webview window
builder or `GetWebviewWindow`. Windows created from commands use the
application's normal window factory and permission checks. To open a
`create: false` window at index 1 of the active `app.windows` list:

```go
handle, err := gourirt.AppHandleFromContext(ctx)
if err != nil {
    return err
}
details, err := gourirt.WebviewWindowBuilderFromConfigIndex(handle, 1).BuildManaged()
if err != nil {
    return err
}
return details.Show()
```

`Webview` and `WebviewWindow` both expose `OpenDevtools()`,
`CloseDevtools()` and `IsDevtoolsOpen()`. They address the same inspector
when the handles point to the same webview. The two actions return no
value. In a normal release build without Tauri's `devtools` feature,
the actions have no effect and the query returns false. Platform support
and the individual webview settings still apply.

Migration recognizes `open_devtools()` and `close_devtools()` in supported
setup and page-load callbacks. For example, a call guarded by
`#[cfg(debug_assertions)]` in setup leaves subsequent window creation
in place when the guard is false. A native `Window` can have multiple
webviews. Obtain the intended webview before calling these methods.

For a URL whose variant was selected explicitly in Rust, use
`NewWebviewWindowBuilderWithURL` or `NewWebviewBuilderWithURL`. For
example, `gourirt.WebviewURL{Kind: gourirt.WebviewURLExternal, Value: "about:blank"}`
retains `WebviewUrl::External` even though the configuration string
`"about:blank"` would select `CustomProtocol`. The same navigation and
feature checks apply, including `webview-data-url` for `data:` pages.

For a native window with independent child webviews, use
`NewWindowBuilder` and `NewWebviewBuilder`. `Build` on the webview
corresponds to `Window::add_child`. Positions and sizes can use logical
or physical units. For example, inside a setup callback:

```go
frame, err := gourirt.NewWindowBuilder(app, "main").Title("Editor").InnerSize(800, 600).Build()
if err != nil {
    return err
}
_, err = gourirt.NewWebviewBuilder("document", "index.html").AutoResize().
    Build(frame, gourirt.LogicalPosition{}, gourirt.LogicalSize{Width: 800, Height: 600})
return err
```

Migration also accepts `WindowBuilder::from_config` and
`WebviewBuilder::from_config` with the same `app.windows` selectors.
The Go equivalents are `WindowBuilderFromConfig(app, index)` and
`WebviewBuilderFromConfig(index)`. To build from an edited copy, use
`WindowBuilderFromOptions(app, options)` or `WebviewBuilderFromOptions(options)`
with the copied `core.WindowOptions`. The child uses the parent application's
URL settings. Use a managed webview window for the Gouri-specific `DisableIPC`
switch. Use `GetWindow(app, "main")` for
the parent and `GetWebview(app, "document")` for the child. A child
can change parents, so use `view.Window()` in a callback to find its
current window. `WebviewsForWindow(frame)` returns its current children.
During setup, a named child can move to another native window with
`reparent(&destination)`. Migration keeps literal `set_auto_resize` and
`set_bounds` calls in order. The `Rect` position and size can independently
use logical or physical units, including fractional logical coordinates.
Keep the version from Cargo.lock for the Linux webview layout. GTK
uses a vertical box in the 2.12.7 comparison and honors individual
bounds in the 2.13.1 comparison.

In an imported app without `unstable`, both `Webview.Reparent` in Go and the
frontend command reject a move involving a `WebviewWindow`. The original
parent and URL remain unchanged. In a Linux comparison with Tauri 2.12.7
and 2.13.1 this call from a Rust command failed to return within 40 seconds.
Gouri releases the parent lock before checking the window hierarchy and
returns `cannot reparent when using a WebviewWindow`. Treat this case as a
known difference in completion behavior. Native Go backends with no imported
Tauri configuration retain the child API's original behavior.

The last setup option wins. Returning an error stops startup and wraps
the error in the result of `app.Run()`.

For Tauri's `App::run` callback, set `WithRunEvent`. It receives the
live `AppHandle` and a typed event after plugin dispatch. `RunEventReady`
follows setup. Use `RunEventWindowEvent` and `RunEventWebviewEvent`
for labeled events. Menu, tray, resume, opened URL, reopen and
main-events-cleared events retain their own variants.

Closing the last window can trigger a separate request to quit.
For example, a tray app can keep running without visible windows and
still honor explicit exit codes.

```go
opts = append(opts, gourirt.WithRunEvent(func(app gourirt.AppHandle, event gourirt.RunEvent) {
    if e, ok := event.(gourirt.RunEventExitRequested); ok && e.Code == nil {
        _ = e.PreventExit()
    }
}))
```

The generated context can be passed directly or through a local binding
such as `let ctx = tauri::generate_context!();`. The migration uses that
binding when resolving plugin registrations, setup and run handlers.
For a mutable context, fixed assignments to `config_mut().app.windows[i]`
are applied after loading the target platform's configuration, before
creating windows. This includes titles, visibility, logical sizes,
minimum and maximum sizes, and common window flags. A local borrow such
as `let w = &mut ctx.config_mut().app.windows[0];` works too.
For optional windows, `if let Some(w)` can use `first_mut()`, `last_mut()`,
`get_mut(1)` or `iter_mut().find(|w| w.label == "main")`. A missing
window skips the block. A match updates the first selected window,
including a window reserved for later creation with `create: false`.
A fixed `WebviewUrl::App` can change which bundled page loads, including
the query and fragment. The migrator also preserves a window's user
agent, theme, background color, title bar style, data directory, profile
and common webview flags. Clearing the user agent restores the browser
default. An explicitly empty user agent stays empty in the configuration.
Port a computed index, fallback branch or custom predicate as a group.
The migration report points to the configuration step.

Migration recognizes a direct `.build(…).expect(…).run(…)` chain
and a built app bound to a local variable before `run` or `run_return`.
The callback can be an inline closure, a named function taking
`&tauri::AppHandle` and `tauri::RunEvent`, or a closure that forwards
both arguments unchanged to that function. Aliases are resolved where
the callback is defined. A wrapper with additional actions needs a
manual port.
If the original app discards the status from `run_return`, the generated
main also returns normally. To pass it to the calling process, use
`std::process::exit(app.run_return(callback))` or bind the result and
pass it unchanged to `std::process::exit` in the next statement. Port
any additional shutdown work or status conversion in Go.
A run callback can match `Ready`, `Resumed`, `MainEventsCleared`,
`Opened`, `Reopen`, `WindowEvent`, `WebviewEvent`, `ExitRequested`,
`MenuEvent`, `TrayIconEvent` and `Exit`. Each arm can look up a
window, change its title or visibility and emit an event. On macOS a
`Reopen` branch can test `has_visible_windows` before showing and
focusing a window. `Opened` can forward its URL list to the frontend.

A `WindowEvent` arm can match `CloseRequested`, check the label, call
`prevent_close` and hide that particular window. The same callback can
allow other windows to close. The event can appear in the arm's pattern
or in a nested match. Supported window and webview payloads include
physical sizes, focus state and paths from a drag-and-drop event.

A `MenuEvent` arm can select items by ID. A `TrayIconEvent` arm can
distinguish a left-button release from a press or a right click. These
arms run at the original callback position after the plugin listeners.

Migration preserves supported platform conditions, the first matching
arm and the difference between a match guard and an `if` in its body.
`ExitRequested` can test `code.is_none()`, `code.is_some()` or a
supported `cfg!` predicate, prevent the request and request a literal
exit code. An unsupported arm leaves the entire callback for manual
porting and produces a warning.

Migration preserves `request_restart()` on an app handle in supported
setup, listener, menu, tray and run callbacks. In Go use
`app.RequestRestart()` on an `AppHandle`, or `gourirt.RequestRestart(app)`
on the app passed to a menu or tray callback. The request returns to
the caller and the next process starts after cleanup with the same
arguments.

For `restart()` use `app.Restart()` or `gourirt.Restart(app)`. On the UI
thread a standalone app cleans up and relaunches immediately, without
delivering `ExitRequested` or `Exit`. On a worker goroutine the event loop
delivers both before relaunch. A successful `Restart` terminates the
process, including when running with `RunReturn`. Deferred code in the
caller will not run.

Call `PreventExit` during the callback. A restart request always
continues. `RunEventExit` runs before final cleanup. Use
`code, err := gourirt.RunReturn(app)` in place of `app.Run()` when
the Go caller needs to handle a nonzero status. The two entry points
share one event loop and one cleanup path. An application runs once.

Register a close handler on the application to keep a window alive in
the background. For example, this handler applies only to the editor.

```go
opts = append(opts, gourirt.WithOnWindowEvent(func(w gourirt.EventWindow, event gourirt.WindowEvent) {
    if request, ok := event.(gourirt.WindowEventCloseRequested); ok && w.Label() == "editor" {
        if err := request.PreventClose(); err == nil {
            _ = w.Hide()
        }
    }
}))
```

The manager dispatches `tauri://close-requested` before these handlers.
Each handler runs synchronously on the event loop in registration order.
Call `PreventClose` before returning. A later call cannot change the
decision. `Destroy` skips the request. An event carries its original
window even when the label is reused. A handler registered on a single
`WebviewWindow` receives events only for that window. In setup, a local
listener can capture a handle obtained with `let copy = window.clone();`.
Reusing the variable name later does not change the captured handle.

Migration recognizes a direct `on_window_event` with an `if let` or a
`match` with block bodies and an empty fallback. A handler can combine
`CloseRequested`, `Resized`, `Moved`, `Focused`, `ScaleFactorChanged`,
`ThemeChanged`, `DragDrop` and `Destroyed`. It can check the window label,
prevent a close, apply literal window changes or use `emit` and `emit_to`
to forward labels and bound values such as the physical size.
A listener on a native `Window` or a `WebviewWindow` can capture an
earlier handle or its clone. It follows the original handle if the Rust
name is reused later. For example, a `CloseRequested` handler can prevent
the close, hide its window and report the change to the page.
If any arm needs custom logic, port the complete handler in Go. Unresolved
builder handlers of the same kind produce a warning and are left together
so their registration order can be preserved.

A window whose URL is `index.html` opens at the application root, or at
the configured development URL. For apps that save their position from
Rust window events, use `runtime.WithOnWindowMoved` to receive the window
label and signed outer coordinates in physical pixels. Port the persistence
and restoration logic as well.

On Linux and macOS migration embeds a PNG from `bundle.icon` or the default
`icons/icon.png` as `app.windowIconData`. The application icon API returns
an image resource ID or null. Windows uses the executable resource.
The generated configuration also embeds the configured tray image. Re-run
migration after changing the source image. Check migration warnings for
unreadable images. See [setup tray icons](#setup-tray-icons) for icons
created by the backend.
Development builds use `app.security.devCsp` when present. Production
builds continue to use `app.security.csp`.

`gouri migrate` also sets `app.useTauriOrigin`, so the pages keep the address
that they have in Tauri (`tauri://localhost`, on Windows
`http://tauri.localhost`), and with it their `localStorage` and IndexedDB and
what a server knows as their `Origin`. Without the setting the address is
`gouri://localhost`, as in applications that began with Gouri.

For an application with a policy in `app.security.csp`, it also sets
`app.security.dangerousDisableAssetCspModification` to the value that it has in
Tauri, which is `false` when nothing is written. Gouri then adds the hashes of
the application's scripts to `script-src`, and a nonce for each `<style>` to
`style-src`. As in Tauri, `'unsafe-inline'` has no effect in a directive with a
nonce or a hash: put the directive on the list, such as `["style-src"]`, if the
pages need it.

On the Tauri bridge, a release build rejects commands denied by the
capability rules with `Command … not allowed by ACL`. Development builds
can include the matching permission and window or webview context. For
example, a denied `plugin:fs|read_file` can name `fs:allow-read-file`.
The Gouri router has its own `ERR_PERMISSION_DENIED` error code.

Once the app is built, Go code can use the registered plugin from any
`tauriplugin.Manager`. Pass a `core.App`, `runtime.AppHandle`, `Window`,
`Webview` or `WebviewWindow`. They share live state. For instance, a store
opened with `tauriplugin.OpenStore(window, path)` is available with
`tauriplugin.GetStore(view, path)`. Calls that already pass a `core.App`
still work. Code that stores a function in a variable with an explicit
function type must use `tauriplugin.Manager` for the app parameter.

`ClipboardFor`, `NotificationFor` and `OpenerFor` return the native
services used by their desktop plugins. For example,
`clip, err := tauriplugin.ClipboardFor(view)` retrieves the clipboard
used by the original JS API. Read text or images in an async command so
the app can process a request from the clipboard owner. Backend calls
are trusted. Validate any path or URL supplied by a page before opening it.

Use `dialogs, err := tauriplugin.DialogFor(window)` for `window.dialog()`.
Call `dialogs.Message("Save?").Parent(window).Show(callback)` or
`dialogs.File().SetParent(window).PickFile(callback)` on the main thread.
In an async command the `Blocking` variants wait for the same results.
`BlockingPickFiles` returns `*[]string` to preserve `null` on cancellation.
Only frontend file commands add paths to the filesystem and asset scopes.

Migration recognizes direct `DialogExt::dialog` chains in desktop setup.
Message builders keep the title, kind, button labels and explicit parent.
A `show` callback receives a boolean. A `show_with_result` callback can
match built-in results or use the label from `MessageDialogResult::Custom`.
In Go, branch on `answer.Kind` before reading `answer.Label`. A custom
button named "No" can produce the same JSON string as the built-in No
button.

File builders keep literal filters, the initial name, directory and
parent, and the preference for creating directories. The generated
callback receives `*string` for a single path and `*[]string` for a
multiple selection. Both use `nil` on cancellation. The generated app
resolves paths at startup, including supported path lookups through
`app.path()`. A callback can change a captured window or emit the answer
to the frontend. Port callbacks with other work as a whole. Avoid a
blocking picker during setup.

Generated command parameters, return values and fields can use
`tauriplugin.MessageDialogKind`, `MessageDialogButtons`, `MessageDialogResult`,
`PickerMode` and `FileAccessMode`. The desktop plugin checks the last two
options and ignores them when it opens the picker.

After registering `tauriplugin.Geolocation()`, use
`geo, err := tauriplugin.GeolocationFor(window)` for `window.geolocation()`.
All windows in the application share that service. On desktop,
`geo.GetCurrentPosition(nil)` returns zero coordinates. Both
`geo.CheckPermissions()` and `geo.RequestPermissions(nil)` report `prompt`
without asking for access. `geo.WatchPosition(options, callback)` returns
a channel ID, then the watch ends without delivering a position or error.
`geo.ClearWatch(id)` also succeeds for an unknown ID.

Generated commands use `tauriplugin.LocationPosition` for the plugin's
`Position`, `LocationPermission` for `PermissionType` and
`LocationPermissionStatus` for `PermissionStatus`. The other types are
`Coordinates`, `PositionOptions` and `WatchEvent`. A watch event holds a
position or, if `Error` is non-nil, the error string.

Use `fs, err := tauriplugin.FSFor(window)` for `window.fs()`. Call
`fs.Read`, `fs.ReadToString` or `fs.Open` with a `tauricmd.FilePath`.
`tauricmd.LocalFilePath(name)` wraps a native filename and
`tauricmd.ParseFilePath(value)` accepts file URLs as well. Set the
required access mode on `tauriplugin.NewFSOpenOptions()` explicitly.
Generated commands recognize `FilePath` from the filesystem and dialog
plugins, including Cargo dependency renames and Rust re-exports.
`SafeFilePath` accepts a string, rejects native parent components and
returns a tagged value. File access from Go uses backend privileges. Validate the caller
and paths before opening a file on behalf of the frontend.

Use `sh, err := tauriplugin.ShellFor(window)` for `window.shell()`.
Call `sh.Sidecar("helper")` for a bundled executable or `sh.Command(path)`
for an ordinary program. Choose the program in Go and validate arguments.
These trusted backend calls are independent of shell permissions for the
frontend. Call `Status` or `Output` from a worker. As in the Rust shell
plugin, `Output` appends a newline after each event, including raw chunks.
Their boundaries depend on the pipe reader. To handle bytes directly,
use `events, child, err := cmd.Spawn()`, check the error, drain `events`
and release the child with `Drop` or `Kill`.

For `tauri-plugin-positioner`, the migrator translates `move_window` and
`move_window_constrained` for a window or webview window. This includes
setup, supported listeners and windows looked up in app menu, tray and
run callbacks. A callback that gets a window with `if let Some` skips
the action if that window is missing. A lookup with `unwrap` or `expect`
requires the window at delivery time.

Use a `Position` variant or a typed constant. The nine
screen positions use the current monitor and the outer size at the
moment of the call. That size can change during startup. Tray positions
need the `tray-icon` feature, a registered plugin and the icon's location.
Pass the event to `tauriplugin.OnTrayEvent(app, event)` at the same point
as `tauri_plugin_positioner::on_tray_event` in Rust. Click, enter, move
and leave update the icon's bounds. Double clicks leave them unchanged.
Use `TrayIconAt` to supply the bounds directly in physical pixels.

Use `OpenStore` for `app.store(…)`, `RegisterShortcut` for
`app.global_shortcut().on_shortcut(…)`, and `MoveWindow` for
`window.move_window(…)`. Use `SetAutostart` and `AutostartEnabled` for
`app.autolaunch()`. `OpenedURLs`,
`OnOpenURLs`, `ListenOpenURLs`, `RegisterScheme`, `RegisterSchemes`, `UnregisterScheme` and
`SchemeRegistered` stand for `app.deep_link()`. `CheckUpdate` is
`app.updater()?.check()`; it returns an `Update` with `Download` and `Install`,
and `RestoreUpdate` is `restore_update`. What Rust code gives to
`updater_builder()`, such as other endpoints, headers or a proxy, are options of
`CheckUpdate`, or of `Updater` for every check.

For a single builder registered at startup, `gouri migrate` transfers
literal `target`, `pubkey`, `header`, `installer_arg` and `installer_args`
settings and recognizes `clear_installer_args`. Clearing arguments leaves
the configured arguments intact. The extra arguments apply on targets
where `plugins.updater.windows` is present. If a builder computes its
options, registers conditionally at runtime or uses a custom version
comparator, the migration report asks you to port the builder as a whole.

On Linux the migrated updater chooses an installer from the original
plugin version. Version 2.0 handles AppImages. Versions 2.1 through 2.9
check whether dpkg owns the installed executable. From 2.10 onward,
including an unlocked project, a Debian or RPM bundle marker selects the
corresponding installer. Other builds expect an AppImage. The downloaded
file must still match the expected format.

If Cargo disables the updater’s default features and leaves `zip` off,
migration adds `tauriplugin.UpdateWithoutZip()`. Windows accepts raw EXE
or MSI installers and Linux accepts uncompressed AppImages. The macOS
bundle format is unchanged.

```go
store, err := tauriplugin.OpenStore(app, "settings.json")
err = store.Set("theme", "dark") // a page that has loaded settings.json gets an event
err = tauriplugin.RegisterShortcut(app, "CommandOrControl+Shift+K", func(pressed bool) { /* … */ })
err = tauriplugin.MoveWindow(app, "main", tauriplugin.BottomRight)
```

The global shortcut registry is shared by Go and the frontend. Use
`RegisterShortcuts(app, names, handler)` for `on_shortcuts`. A nil handler
selects `register_multiple`. The callback receives the normalized shortcut
and the press or release flag. `UnregisterShortcuts` releases the named
keys and `UnregisterAllShortcuts` also releases shortcuts registered by
a page. `IsShortcutRegistered` treats an invalid name as absent, as the
Rust method does. The JavaScript query rejects that name. Batch registration
validates every name first. If the OS refuses a key, earlier successful
registrations remain active.

When Rust setup uses `app.store(path)?` or a `StoreBuilder`, migration
can keep that store open for the frontend. A later `load` of the same
path sees the original handle and startup values. `get_store` only looks
up an existing store. Supported setup code includes `if let Some` and
`if let Ok`, literal defaults, auto-save delays, `create_new`,
`override_defaults`, writes of literal JSON, delete, clear, reset, save
and reload. Startup branches can check `has`, `is_empty`, `length`
against a literal count and `get(key).is_some()` or `is_none()`. A
successful `if let Some(value) = store.get(key)` keeps a snapshot that
can be written under another key, even after deleting the original.
For a boolean preference, `get(key).and_then(|v| v.as_bool()).unwrap_or(false)`
uses the fallback for missing, null and non-boolean values. Check the
migration report for dynamic expressions and custom serialization
callbacks before opening existing files.

Go writes, defaults and deserializers use the source app's `serde_json`
settings. A native `float64` retains its value until a file reload.
For example, without `float_roundtrip` or `arbitrary_precision`, setting
`0.9999999999999999` stores that value in memory, while reloading it
from disk yields `1.0`. A `float32` widens to `float64` unless
`arbitrary_precision` retains its decimal representation. Nonfinite
floats become null. Byte slices, custom JSON codecs and structures
that need Go-specific field resolution use `encoding/json`.

To retain nested key order or a decimal token, pass a
`json.RawMessage` to `Set` and read into a `json.RawMessage` with `Get`.
Go maps have no insertion order. Numbers converted to a JavaScript
`Number` or a Go `float64` may already have lost precision. Resetting
an object whose keys are merely reordered restores its default order
without emitting an extra change event.

For a store with custom file formats, use
`tauriplugin.StoreWithCodecs(tauriplugin.StoreCodecs{...})` in place of
`tauriplugin.Store()`. Port the Rust serializer and deserializer callbacks
before opening existing data. Set `DefaultSerialize` and `DefaultDeserialize`
for the default format. Put named callbacks in the `Serialize` and
`Deserialize` maps under the names passed by the original page in
`serializeFnName` and `deserializeFnName`. For a single file opened from Go,
pass `StoreSerialize(fn)` or `StoreDeserialize(fn)` to `OpenStore`.

Migrated shell calls use `tauriplugin.ShellWithDecoder(shellencoding.Lookup)`.
That [optional package](../pkg/tauriplugin/shellencoding/lookup.go) uses
`golang.org/x/text` for the character tables. An unlabeled stream requires
valid UTF-8. An explicit text label strips a matching Unicode BOM and
replaces malformed input. `raw` returns numbers. Use `tauriplugin.Shell()`
for UTF-8 and raw output alone. In versions before 2.4.1 the Rust child
could signal termination before its last output. Gouri waits for both
output readers, as the current plugin does.

Known differences of the translated plugins: on Windows `opener` and `shell`
pass the target to the chosen program as one quoted argument, and on Linux
`revealItemInDir` opens the folder when no file manager answers on D-Bus.
`clipboard-manager` also reads some images with which Tauri's fails, such as
bitmaps of Windows that do not repeat their color masks after the header.
`log` has the
default logger of `log/slog` in the place of Rust's `log`, and an attribute
stands behind the message as `key=value`. On Linux `global-shortcut` needs an X
server, as Tauri's does; without one it registers nothing and reports no error.
`http`, `upload` and `websocket` trust the certificates of the system, where Tauri's
bring a list of their own; `tauriplugin.WebSocketTLS` sets others.
A locked `websocket` before 2.2.1 accepts the original six configuration
fields. Later versions add `readBufferSize` and use a different decoder for
frame and message limits. Gouri retains finite defaults when an older caller
leaves those limits out. Set explicit limits when they matter to the app.

When the fs plugin is registered on all desktop targets, migration can
carry over `fs_scope()` setup calls to allow or forbid files and directories.
The app, its handle and a window can share a scope. Use literal paths or
`path()` directory lookups followed by literal `join` steps. Migration
preserves `parse("$APPDATA/draft")` and `resolve("draft", BaseDirectory::AppData)`
as separate runtime calls, including on a bound resolver. A setup condition
can combine `is_allowed` and `is_forbidden` on scope handles and direct
lookups. For a manual port, `gourirt.JoinPath` preserves Rust
path components, including `..`. Check unsupported setup callbacks as a
whole before relying on their permissions.

Setup can use `fs().read_to_string(path)` or `fs().read(path)` to load
a title or initialize `State<String>` and `State<Vec<u8>>`. The generated
code uses `tauriplugin.FSFor(app)` for native reads. These reads do not
grant webviews access to the file. Bytes use `tauricmd.Bytes`, so a
command returning the stored vector sends an array of numbers to JS.
Supported branches include `if let Ok(value)`, `is_ok`, `is_err`, and
length or emptiness checks on the loaded value. A missing file can
fall back to `unwrap_or_default()` or a literal string via `unwrap_or`.

Use `tauriplugin.FSScope(app)` for `app.fs_scope()` and
`tauriplugin.AssetProtocolScope(app)` for `app.asset_protocol_scope()`.
The same setup translations work for `asset_protocol_scope()` with the
asset protocol enabled, including when the fs plugin is absent. The
runtime reads the existing asset protocol configuration.
They return separate live scopes. An `AllowFile` in the first does not
grant `asset://` access. A denial takes priority over an earlier grant.
Pages still need the relevant command permissions. A backend can observe
changes with `Listen`, `Once` and `Unlisten`.

Add `persisted-scope` after `fs` to retain file access across launches.
With `protocol-asset`, use `tauriplugin.PersistedAssetScope()` to save
the asset scope as well. The two files use the Rust plugin's format.
Before plugin 2.4.3 only a grant triggered a save, so the last revocation
could be lost on restart. Gouri saves revocations for all versions.
Compare the next launch if the source used an older plugin.

Migration registers `localhost` when it finds one startup registration
with a static port and an optional static host. Other programs can read
the pages served at that address. A dependency alone never opens a port.
For a port chosen at runtime, conditional startup, or an `on_request` hook,
follow the migration warning and port the registration in `main.go`.
Keep the original host, request callback and window URL.

| Plugin | gouri status | Notes |
|---|---|---|
| `plugin-opener` | Implemented | `openUrl`/`openPath`/`revealItemInDir` with scheme validation |
| `plugin-fs` | Partial | Scoped fs, recursive/debounced/immediate watch, `create`/`truncate`/`size`/`readTextFileLines`; no security-scoped bookmarks of macOS |
| `plugin-dialog` | Partial | Built-in dialog plugin; audit message/ask/confirm/open/save option parity per OS |
| `plugin-clipboard-manager` | Partial | Text, HTML and secrets (NSPasteboard / Win32 / Wayland+X11 tools). Images need the translated plugin, `tauriplugin.ClipboardManager()`, which also needs no tools on Linux |
| `plugin-shell` | Partial | `open` plus `execute`/`spawn`/`kill`/`stdin_write` in the compat layer; permission scopes are enforced through the capability ACL, parity depth not yet fully audited |
| `plugin-notification` | Partial | macOS native, Windows toast, Linux freedesktop; audit scheduling/channels/actions depth |
| `plugin-global-shortcut` | Partial | Built-in. On Linux the keys come from the X server; a Wayland desktop needs a hook of `global_shortcut.SetLinuxHook` |
| `plugin-autostart` | Partial | `tauriplugin.Autostart()` makes the same entry as Tauri, with the name of the application, so it finds the one of an earlier version made with Tauri. `pkg/plugin/autostart` names its entry after the identifier |
| `plugin-window-state` | Partial | Migration keeps literal state flags, filenames, denylists and initial restore exclusions. For `map_label` it accepts a literal, the same label, simple `if`/`else` or string `match` arms, a split prefix, either side of `split_once`, or stripping and trimming a fixed prefix or suffix. Filters and mapping conditions can use fixed comparisons, `matches!`, a fixed array with `contains`, and string `starts_with`, `ends_with` or `contains`. The filter tests the mapped label. Port other rules with `MapLabel` and `FilterWindows` before reopening an existing profile. |
| `plugin-deep-link` | Partial | `tauriplugin.DeepLink()` makes the same entries in the registry and in `~/.local/share/applications` as Tauri. On Windows and Linux a URL starts a second process; add `tauriplugin.ForwardDeepLinks()` to `SingleInstance` to pass it to the first, as the feature `deep-link` of the crate does. macOS takes the schemes from the bundle |
| `plugin-single-instance` | Partial | Simple launch callbacks keep the running app, window actions and payload. Check unsupported callback logic and version-specific forwarding behavior above. |
| `plugin-updater` | Implemented | Minisign (Ed25519) signed updates via Tauri-format endpoints/`latest.json`; signatures are **mandatory** unless explicitly opted out via an unsafe API; keys interchangeable with `tauri signer`; updater artifacts verified in CI against tauri-plugin-updater's own code |
| `plugin-store` | Partial | Built-in store; audit atomicity/options parity |
| `plugin-sql` | Partial | `tauriplugin.SQL()` uses SQLite. `SQLDrivers` selects SQLite, MySQL and PostgreSQL in any combination. Uses SQLx 0.8.6 migration history and the original npm package. System SQLite versions can differ. Use `SQLLibrary` for the application’s own library and `OpenSQL` to access a pool from Go. Desktop coverage is described below. |
| `plugin-http` | Implemented | `tauriplugin.HTTP()` for the original npm package: streams, redirects, proxies, `data:` addresses, and cookies in the same file as Tauri, so an application that was made with Tauri keeps them. Options include `dangerous-settings`, `unsafe-headers`, `cookies`, `gzip`, `brotli`, `deflate` and `zstd`. `pkg/plugin/http` has its own client |
| `plugin-websocket` | Implemented | `connect`, `send`, `disconnect` and listeners over an RFC 6455 client in Go; `tauriplugin.WebSocket()` for the original npm package, or `pkg/plugin/websocket` with `WithWindowEval`, where a capability can limit the URLs |
| `plugin-upload` | Implemented | Upload and download with progress. As in Tauri, `tauriplugin.Upload()` has no scope: a page with the permission can send and write every file that the application can |
| `plugin-persisted-scope` | Implemented | `tauriplugin.PersistedScope()`, with `tauriplugin.PersistedAssetScope()` for the feature `protocol-asset`; the state was compared with the plugin in 22,000 random runs. It has no page side |
| `plugin-localhost` | Implemented | `tauriplugin.Localhost(port)` serves the embedded assets. Starting with plugin 2.3.2, responses default to `Cache-Control: no-cache`. The application's `LocalhostOnRequest` hook can override it. There is no guest API. |
| `plugin-log` | Partial | Built-in log plugin; audit targets/levels parity |
| `plugin-os` | Partial | Built-in; audit field coverage |
| `plugin-process` | Partial | Versioned exit status, argument forwarding and restart. Check the Linux restart caveat above |
| `plugin-cli` | Implemented | `tauriplugin.CLI()` for the original npm package: `getMatches`, help and the texts of errors as with clap, compared in 180,000 random command lines. Go code uses `tauriplugin.CommandLine` or `tauriplugin.ParseCommandLine`. Returning the resulting `Arguments` directly from a command preserves `args`, `subcommand`, and the nested `matches` objects, including nulls. Migration carries `app.manage(app.cli().matches()?)`, local bindings and `if let Ok` into setup, including `matches_from` with literal argv. It can also keep branches on flags, occurrence counts, string values, nulls, argument presence and subcommand presence. Commands receive `State<Matches>` as `tauricmd.State[tauriplugin.Arguments]`. `pkg/plugin/cli` with `cli.FromAppConfig` is another parser, for `@gouri-apps/tauri-compat` |
| `plugin-notification` (mobile channels etc.) | Not yet | Mobile-only surfaces wait for mobile targets |
| `plugin-geolocation` | Desktop | As in Tauri, returns zero coordinates, reports `prompt` for both permissions and ends a watch without delivering positions. It never reads a device. |
| `plugin-haptics` | Desktop | As in Tauri, validates the duration and feedback variants and resolves without producing vibration. |
| `plugin-biometric` | Desktop | With plugin 2.5.0, `checkStatus` and `authenticate` use LocalAuthentication on macOS and report unavailable on Linux and Windows. Earlier releases publish only their JS on desktop. `biometricCipher` has no desktop command. |
| Other official plugins (e.g. `plugin-barcode-scanner`, `plugin-nfc`, `plugin-stronghold`) | Not yet | Mostly mobile-oriented; no gouri equivalent today |
| Community plugins (Rust crates) | Partial | Keep existing frontend calls and register Go implementations with [NewPluginBuilder](../pkg/runtime/plugin.go). The original Rust code requires a port. |

For macOS authentication, a fresh context is created for each request.
Device credentials are allowed only when requested. A preflight failure
and a canceled prompt reject with an object containing `message` and,
when available, `code`. Supply a nonempty reason. Gouri rejects an empty
reason before calling the native prompt because the platform raises an
exception for it. The tests check option handling and simulate replies.
Check an actual prompt, cancellation and success on a Mac with Touch ID.

### Desktop handles in Go commands

`gourirt.AppHandleFromContext(ctx)` resolves the running application of a
command. `gourirt.AppHandleFor(app)` returns the same handle from setup.
Use its `GetWindow`, `GetWebview` and `GetWebviewWindow` methods to look
up another label. `Windows()`, `Webviews()` and `WebviewWindows()` return
independent maps. The values still operate on the original native objects.

In setup, a literal `app.set_theme(Some(Theme::Dark))` changes the
application theme at that step. The same call on `app.handle()` is
supported. In Go, use `app.SetTheme(gourirt.Some(gourirt.ThemeDark))`
and `app.SetTheme(nil)` to restore the system preference. A window's
theme and a webview's CSS media query can report different values on Linux.

Application setup also accepts literal device event filters. On macOS,
it preserves calls to `set_activation_policy`, `set_dock_visibility`,
`show` and `hide`. The app and its handle have different error behavior
for the first two methods. Migration checks the result when the original
handle call propagates an error.

`app.PrimaryMonitor()`, `app.MonitorFromPoint(x, y)` and
`app.AvailableMonitors()` return the same `tauricmd.Monitor` values as
the window command helpers. This also works without an open window.
For a specific `Window` or `WebviewWindow`, the same methods ask that
window's dispatcher. Use `w.CurrentMonitor()` to find the display that
contains that window, including a different window from the caller.
A successful lookup may return nil if there is no matching display.
Positions use physical coordinates. `WorkArea` is a pointer and is
omitted on the wire for projects locked to Tauri before 2.6.

For the invoking document itself use `WindowFromContext(ctx)`,
`WebviewFromContext(ctx)` or `WebviewWindowFromContext(ctx)`. For example,
a command invoked by a child webview can evaluate a script on just that
child. The window can also host other documents.

```go
view, err := gourirt.WebviewFromContext(ctx)
if err != nil {
    return err
}
return view.Eval("window.dispatchEvent(new Event('project-updated'))")
```

A group of webviews has a parent `Window` and separate `Webview` handles.
Tauri only provides a `WebviewWindow` for a window with a single matching
view. After `view.Reparent(other)` the same handle reports its new parent
through `view.Window()`. Labels in the command payload do not affect
resolution of the invoking document.

`gourirt.WindowWebviews(owner)` lists just the views attached to the
given window. `view.Bounds()` and `view.SetBounds(rect)` use
`tauricmd.Rect`. The position and size can use different units.
The native layout may override a requested rectangle. Query `Bounds`
after layout to read the result. `view.ConvertFileSrc(path, nil)`
uses the asset protocol and encodes the path in the same way as Tauri.
Pass a protocol name by pointer to select a custom scheme.

### Reading the application's frontend assets

`app.SupportsMultipleWindows()` reports the desktop runtime's window support.
Use `app.AssetResolver()` from an app handle in a command or setup. For
example, a command can reuse a file that the frontend already ships.

```go
asset := app.AssetResolver().Get("help/index.html")
if asset == nil {
    return nil, errors.New("help is unavailable")
}
return asset.Bytes, nil
```

`Get` and `GetForScheme(path, useHTTPS)` return independent bytes, a
`MimeType` and an optional `CSPHeader`. Packaged apps apply Tauri's HTML
and index fallbacks. With a dev server and a frontend directory, lookup
reads the requested file from that directory.

`Iter()` returns the stored keys and bytes in unspecified order. Migration
looks for a Rust asset resolver and iterator call, then checks the selected
Cargo features for each target. When compression is enabled it registers
`gourirt.WithAssetEncoder(assetbrotli.Encode)` using
`github.com/choism4/gouri/pkg/tauriplugin/assetbrotli`. If the iterator
is hidden in an external dependency or added later in Go, register that
option when you need compressed entries. Encoding uses Brotli quality 2
in development and 9 in a production build. Use `Get` for decoded contents.

### Replacing packaged assets

For a Rust `Context::set_assets` call, a direct assignment to
`context.assets` or a custom `generate_context!(assets = ...)`, port the
store to Go and register it before `gourirt.NewApp(opts...)`. For example,
a backend can serve a generated file and delegate all other reads to the
bundled frontend.

```go
type workspace struct{ gourirt.Assets }

func (w workspace) Get(key gourirt.AssetKey) ([]byte, bool) {
    if key.String() == "/workspace.txt" {
        return []byte("My workspace"), true
    }
    return w.Assets.Get(key)
}

// In main, before NewApp
opts = append(opts, gourirt.WithAssets(func(previous gourirt.Assets) gourirt.Assets {
    return workspace{Assets: previous}
}))
```

The runtime calls each factory in registration order with the previous
store. Return a store implementing all three methods for a complete
replacement. The example inherits `Iter()` and `CspHashes(key)`, so the
generated file is readable but absent from the list of stored files.
Override those methods if the Rust provider also changes that list or
the page's CSP hashes. A custom `Iter` controls its own bytes. The
encoder above only applies to the original bundled files.

Only the final store's optional `Setup(gourirt.AppHandle)` method runs.
It runs after configured windows have been created and before the app's
setup hook. Files may be requested before then. Store methods must be
safe to call concurrently. Keep returned slices immutable.

### Finding existing data from a Go command

Use `app.Path().AppDataDir()`, `app.Path().AppConfigDir()` and the other
directory methods on a desktop `runtime.AppHandle` to locate the same files
as `app.path()` in Rust. `runtime.PathFor(window)` and `runtime.PathFor(webview)`
return the same resolver. `Resolve` takes the path followed by a
`runtime.BaseDirectory`, and `Parse` expands Tauri path variables. The resolver
uses the running application's identifier, directory overrides and resource
location. Handle errors for directories unavailable on the current platform.

`app.PackageInfo()` returns the package metadata. `app.Config()` returns an
independent snapshot in the Tauri schema, as does `tauricmd.CurrentConfig(ctx)`
during an invocation. Editing nested objects in a snapshot has no effect on
the application's settings.

### Package and configuration changes before startup

`Context::package_info_mut()` changes what `getName()` and `getVersion()`
report. The product name and version in `Context::config_mut()` are
separate optional values. Changing the identifier in that configuration
also changes `getIdentifier()`. Use `WithAppMetadata` to keep these
values separate when porting a startup hook.

```go
gourirt.WithAppMetadata(func(meta *gourirt.AppMetadata) {
    meta.PackageInfo.Name = "Editor"
    meta.PackageInfo.Version = "2.1.0"
    meta.Identifier = "org.example.editor"
    meta.Version = nil
})
```

This hook runs during `Configure` before application setup. A changed
package version must be a valid semantic version. Migration handles
fixed strings, optional product names and versions, and parsed literal
package versions. Port changes computed at runtime in the same hook.
The source configuration and Cargo metadata stay on disk unchanged.

For `Context::config_mut().app.app_directories_override`, the migrator
applies a shared root, individual directories or `None` before
`app.Configure(cfg)`. The same paths are then available to backend
commands and the frontend path API. It also translates the
`if let Ok(dir) = std::env::var("MY_APP_DATA_DIR")` pattern with
`AppDirectoriesOverride::Root(dir.into())`. The generated application
reads the variable when it starts. An absent or non-Unicode variable
leaves the existing configuration in place.

### Launch arguments and desktop OS information

Use `launch := app.Env()` on a desktop `runtime.AppHandle` to get
`Manager::env()`. `launch.ArgsOS` starts with the program name. Each call
returns its own copy, so removing arguments from that slice leaves the
application's restart arguments unchanged. On Linux `AppImageSet` and
`AppDirSet` indicate whether the corresponding `AppImage` and `AppDir`
values were present, including a variable set to an empty string.

`runtime.EnvFor(window)` and `runtime.EnvFor(webview)` return a copy and
an error if the manager or its launch state is missing. Migrated commands
with `State<'_, tauri::Env>` receive `tauricmd.State[tauricmd.Env]` from
the application. Use `launch.Inner().Clone()` for a mutable snapshot of
that state. Avoid exposing the argument list to frontend scripts.

For Rust calls to `tauri_plugin_os`, use `tauriplugin.OSPlatform()`,
`OSType()`, `OSFamily()`, `OSArch()`, `OSExeExtension()`, `OSVersion()`,
`OSLocale()` and `OSHostname()` in Go. `OSVersion` returns the displayed
version string. `OSLocale` returns nil if there is no preferred language.
These functions work directly in the backend. Keep `tauriplugin.OS()`
in the plugin list for the frontend API. The default OS permission
includes locale. Reading the computer name from a page requires
`os:allow-hostname`.

### Resources owned by Go commands

Use `gourirt.ResourcesFor(owner)` with an app, a native window, a
webview or a webview window. A webview window uses its view's table.
For a resource local to one document, use the invoking view. In this
example `ticket` implements `Close()`.

```go
view, err := gourirt.WebviewFromContext(ctx)
if err != nil {
    return 0, err
}
table, err := gourirt.ResourcesFor(view)
if err != nil {
    return 0, err
}
return table.Add(ticket), nil
```

The existing JavaScript `Resource` can use the returned ID. Its `close()`
removes the entry before calling the Go close hook. A second close
rejects the promise. A sibling window cannot close a document's entry.

`GetResource[T](table, id)` checks the type. `TakeResource[T](table, id)`
also removes the entry without closing it. An incorrect type leaves the
entry intact. `Replace` keeps the ID. Explicit close and owner teardown
are separate. Implement `DropResource()` when the Go value also needs to
release a handle at teardown. This hook runs for a registration still in
the table at teardown. The caller owns a taken or replaced value.

For an immediate process exit outside the normal event loop, call
`appHandle.CleanupBeforeExit()` just before exiting. It releases the
app, window and webview resources. Avoid further calls into the desktop
runtime. Starting with Tauri 2.13, every table is detached before any
of the registrations are dropped. Normal shutdown already runs cleanup.

### Default icon before window creation

Apply `WithDefaultWindowIcon(img)` when the original backend calls
`Context::set_default_window_icon`. Passing `nil` clears the default.
Omitting the option retains the bundled image. Migration recognizes
fixed RGBA images, including a local binding, and static image files
inside the Rust project. `tauri::include_image!("icons/icon.png")`
resolves from the Cargo manifest. In `Image::from_bytes(include_bytes!(
"../icons/icon.png")).unwrap()` the path starts at the Rust source file.
The frontend still needs permission to read the default icon.

Use `WithTrayIconImage(img)` for `Context::set_tray_icon` when
`app.trayIcon` already declares a tray. Passing `nil` keeps the item
and clears its image. This setting leaves the default window icon alone.
An app without a configured tray gets no new tray from this option.

### Images shared with a webview

Use `gourirt.ResourcesFor(view)` on the invoking webview. A page can pass
the `rid` of a Tauri `Image` to a Go command. Read it with
`gourirt.GetResource[*gourirt.Image](table, rid)`. Its `RGBA()` method
returns a copy of the pixels. Use `TakeResource` to remove the ID while
keeping the image, or `table.Replace` to update the same ID.

In the other direction, return `table.Add(gourirt.NewImage(rgba, w, h))`
and pass that number to `new Image(rid)` from `@tauri-apps/api/image`.
`ImageFromBytes(view, encoded)` and `ImageFromPath(view, path)` use the
app's Cargo image features. The path is a native backend path.
`DefaultWindowIcon(view)` returns nil if there is no app icon.

### Custom protocols and app resources

Keep the frontend's original `convertFileSrc` and `fetch` calls. Pass
`gourirt.WithURISchemeProtocol("notes", load)` to `NewApp` for a Rust
`register_uri_scheme_protocol` handler. The request retains the encoded
URI, method, HTTP version, repeated headers and binary body. For example,
a response from an in-memory document service can look like this.

```go
func load(owner gourirt.URISchemeContext, request gourirt.URIRequest) gourirt.URIResponse {
    return gourirt.URIResponse{
        Headers: http.Header{
            "Content-Type": {"text/plain"},
            "X-View":       {owner.WebviewLabel()},
        },
        Body: []byte("ready"),
    }
}
```

Use `net/http` for headers. Preserve the original access checks, CORS
headers and range handling. `owner.AppHandle()` is the running app.
`WithAsynchronousURISchemeProtocol` adds a third argument of type
`gourirt.URISchemeResponder`. Call `Respond` once, optionally from a
goroutine. A second call returns an error. These options keep the existing
application origin and leave Tauri's built-in IPC protocol in place.

Migration recognizes inline protocol closures and shared Rust response
functions with a `UriSchemeContext`, a `Request<Vec<u8>>` and a
`Response<Vec<u8>>`. It can transfer method and path tests, selected
request headers, repeated response headers, status codes, byte literals
and request bodies. A responder can send a completed response directly
or from `std::thread::spawn`. A handler declared on a plugin stays on that
plugin's `PluginBuilder`. Its schemes are installed when the plugin
initializes, including when setup registers a plugin before opening a
window. If any registration on a builder needs a manual port,
the generator leaves the entire group to the developer to preserve
registration order and access checks. For example, an application that
reads local files must port its own path and permission checks.

For `on_web_resource_request`, call `OnWebResourceRequest` on the window
or child webview builder. The callback takes a `gourirt.URIRequest` and
a `*gourirt.URIResponse` and can edit the response in place. On Linux,
WebKitGTK can share the first app protocol handler across webviews using
the same web context. In that case a resource callback on the first
view also affects the other views. The custom protocol context still
reports the requesting view's label.

Migration keeps supported inline callbacks on the original builder. They
can set, append or remove literal headers, assign common HTTP statuses and
replace the body with literal bytes. Conditions may compare the method or
path, including prefix, suffix and substring tests. `request.Path()` returns
the encoded path without the query. For example, `/files/a%20b?x=2` yields
`/files/a%20b`. When a callback needs a helper, dynamic data or an unknown
branch, the report points to `OnWebResourceRequest` for a manual port.

### Popup, download and permission handlers

Both webview builders accept `OnNewWindow`, `OnDownload` and
`OnPermissionRequest`. These callbacks belong to the individual webview.
For a popup, return `gourirt.NewWindowDeny{}`, `gourirt.NewWindowAllow{}`
or `gourirt.NewWindowCreate{Window: child}`. To retain the opener and
requested geometry, create the child inside the callback with
`NewWebviewWindowBuilder(app, label, "about:blank").WindowFeatures(features).BuildManaged()`.
Handle the build error before returning the window.

To share the opener while choosing your own size and position, pass
`features.Opener()` to `WithOpener` on either webview builder. This
uses WebKitGTK's related view, the WebView2 environment or the target
WKWebView configuration. Call `Build` or `BuildManaged` before returning
from `OnNewWindow`. Creating the view later or from another thread can
lose access to the native object.

A browser can block a popup before the callback runs if the page has
no user gesture.

A download callback receives a `*gourirt.ManagedWebview` and a
`gourirt.WebviewDownloadEvent`. In the `gourirt.DownloadEventRequested`
case you can call `event.SetFileName(name)` to update the suggested
filename using Rust path rules, or set `*event.Destination` to an absolute
path. Return true to accept the download or false to cancel it. For
`gourirt.DownloadEventFinished`, check `Success` and the optional
`Path`. On Linux the engine can send
a completion with `Success` false after cancellation.

Use `gourirt.WithOnPermissionRequest` to set the application's browser
permission handler. The last registration wins. A webview's own
`OnPermissionRequest` runs first. Returning `PermissionResponseAllow` or
`PermissionResponseDeny` there decides the request. With
`PermissionResponseDefault` or no local policy, the app handler runs.
Default at the app level leaves the decision to the browser. A stored
decision or a missing user gesture may keep a request from reaching either
handler. The original capability files still govern IPC commands.

Migration translates popup decisions based on the requested URL,
including a managed `NewWindowResponse::Create` with a fixed label.
Capture `app.handle().clone()` immediately before constructing the
requesting window. The handler can forward `window_features`, set its
title from the requested URL and track document title changes. The
new window is created only when the request arrives. A direct clone
of the opener's `webview`, `environment` or `target_configuration`
in the corresponding builder call becomes `WithOpener` in Go. If Go fails to
build that window, it denies the request. Dynamic label generators and
custom side effects still require a manual port.

For downloads, migration handles a constant decision or a match on
`Requested` and `Finished` with a fallback arm. It can rename the file,
apply a URL condition, and emit the URL, success flag or path to the
page. Unknown operations keep the setup manual. Migration also handles
complete permission matches with a fallback. Permission conditions can compare the requesting view's label
and the permission kind. If the report flags a policy, port the entire
decision in Go, including its original conditions and fallback.

### Webview callbacks

`gourirt.WithOnWebviewPageLoad` receives a `gourirt.Webview` and the
native started or finished event. A second registration replaces the
first. It runs before plugin hooks and `WebviewWindowBuilder.OnPageLoad`.
The separate portable `WithOnPageLoad` observer can also report failures.

On macOS, `WithOnWebviewProcessTerminate(func(view gourirt.Webview) { ... })`
receives the webview whose content process ended. Registration replaces
the default reload, even with an empty handler. Use `view.Reload()` to
request a reload. Only the last registration applies. The portable
`WithOnWebContentProcessTerminate` observer receives a window label.
Migration preserves direct `on_web_content_process_terminate` callbacks
with supported webview actions, including a label check followed by a
reload. A macOS-only builder assignment can use `target_os = "macos"`,
`target_vendor = "apple"` or a guard selecting macOS and iOS.

Drag and drop on window content goes to the window handlers. With the
`unstable` feature, check the webview delivery path even for a window
with a single view. Migration preserves direct `on_webview_event` handlers
for `DragDrop` with `Enter`, `Over`, `Drop` and `Leave` patterns. A handler
can forward the paths, cursor position or current label to the page,
or call a supported method on the webview or its parent. For custom
handling use `WithOnWebviewEvent` on the builder. For a single view, use
`OnWebviewEvent` on that `Webview` or `WebviewWindow`. Migration keeps
these registrations on the selected view, including a child created with
`add_child`. Its `Window()` method resolves its current parent at the
time of the event.

`WebviewWindowBuilder.OnNavigation` takes a function of the parsed
`gourirt.NavigationURL`. Return false to cancel. `OnDocumentTitleChanged`
receives the window and the document title. For example, the following
code copies the document title to the window.

```go
builder.OnDocumentTitleChanged(func(w *gourirt.ManagedWebviewWindow, title string) {
    _ = w.SetTitle(title)
})
```

Migration handles direct callbacks for literal script evaluation, title
updates and event emission, including a phase or label check. Navigation
conditions can compare a URL's scheme, host, path or full text to constants.
A partial navigation condition cannot be carried over safely. When migration
warns about a webview callback, port the complete policy and setup in Go.

### Shared application state

Use `gourirt.WithState(value)` for Tauri's `Builder::manage`. The value
is available before setup. From a setup callback, `gourirt.Manage(app,
value)` returns false if the type is already registered. Windows and
webviews belonging to the same app see the same value. In Go, give
different state types distinct names even if they have identical fields.

For a Rust argument `counter: State<'_, Mutex<i32>>`, the generated Go
method takes a separate `stateCounter tauricmd.State[tauricmd.Mutex[int32]]`.
The frontend passes only the ordinary command arguments. For example, the
Go body of a command that adds a delta and returns an i32 can use the
following code.

```go
counter := stateCounter.Inner()
counter.Lock()
defer counter.Unlock()
counter.Value += int32(args.Delta)
return int(counter.Value), nil
```

Calls to `gourirt.TryState[T](app)` and `tauricmd.StateFromContext[T](ctx,
key, command)` access the same registration. `gourirt.Unmanage[T](app)`
removes it. References held by earlier Go calls remain valid. A missing
state rejects the invocation at its position in the original argument list.

Migration recognizes direct builder and setup registrations with integer,
boolean and string literals, including `std::sync::Mutex` and
`std::sync::RwLock` around those values. `tauricmd.StaticStr` keeps a
registered `&'static str` separate from an owned `String`.

A managed `Vec<T>` becomes a Go slice, including inside a lock.
`Vec<u8>` uses `tauricmd.Bytes` so JSON contains a number array.
For `State<'_, Mutex<Vec<String>>>` the Go method receives
`tauricmd.State[tauricmd.Mutex[[]string]]`. Migration recognizes
`Vec::<String>::new()`, array literals in `Vec::from`, and `vec!`
with known elements or a repeated scalar. The initializer determines
the registration type. For example, `vec![0, 255]` registers `[]int32`
and `vec![0, 255u8]` registers `tauricmd.Bytes`. In a non-Serde state
record, a vector field also supplies its element type to `Vec::new()`,
`Vec::with_capacity(n)`, `Default::default()` and vector literals.
This also applies inside a `Mutex` or `RwLock`.

`tauri::async_runtime::Mutex<T>` and `tokio::sync::Mutex<T>` use
`tauricmd.AsyncMutex[T]`. The two re-exports of `RwLock<T>` likewise
share `tauricmd.AsyncRwLock[T]`. Both remain separate from standard
library locks of the same payload type. For a command with a parameter
named `queue`, acquire the lock through the managed pointer.

```go
q := stateQueue.Inner()
q.Lock()
defer q.Unlock()
q.Value = append(q.Value, args.Value)
```

Use `RLock` and `RUnlock` for read-only access to a reader/writer lock.
These types use Go mutexes. Port code that depends on the order in
which tasks acquire a lock or on a custom reader limit manually.

For managed `Option<T>` values, the command binding uses a pointer.
A registered `None::<String>` passes a `tauricmd.State[*string]` to the
command. Its inner pointer holds `nil`. This is distinct from a missing
registration, `Some(String::new())` and a separate `State<String>`.
With `Mutex<Option<String>>`, use `stateRecent.Inner().Value` under
the lock to read or replace the pointer. Set it to `nil` to clear it.
Migration can infer `Some` with supported literals. For `None` it needs
a declared field type or an explicit type, such as `None::<u16>`,
`Option::<String>::None` or `Mutex::<Option<String>>::new(None)`.
Unsupported initializers require registration in the Go backend.

A standard `HashMap<String, String>` is a Go `map[string]string`.
The same lock and state rules apply to maps. For supported scalar
types, migration keeps `HashMap::from` entries, typed empty maps and
capacity hints. When the array has a duplicate key, the last entry
wins. An unknown entry or a custom hasher needs a manual port.

An `Arc<T>` in command state becomes `tauricmd.Arc[T]`. With
`State<'_, Arc<Mutex<Vec<String>>>>`, use
`q := stateQueue.Inner().AsRef()` to get the shared lock. A
`stateQueue.Inner().Clone()` handle keeps the same value alive even
after the app removes its registration. `tauricmd.NewArc` takes a fresh
value, and `tauricmd.ArcFrom` accepts an existing pointer to avoid copying
a lock. Go manages the lifetime. Use the inner lock for mutations.
A setup callback can bind an initialized `Arc` to a local variable and
register it through `app.manage(rows.clone())` or `app.manage(Arc::clone(&rows))`.
The generated callback allocates once and preserves the surrounding window
condition and registration order. A local created before the builder can
also be passed to `.manage` or captured in the setup closure. Port other
uses of that local before registration manually, including mutations.

A direct record or tuple constructor
can supply those fields and static string slices without deriving Serde.
For example, `struct Session(&'static str);` with `.manage(Session("desktop"))`
makes `stateSession.Inner().Value` available to a command taking
`session: State<'_, Session>`. A separate `#[cfg(mobile)]` entry point does
not change the desktop initialization. Port custom initializers such as
database connections in Go and register the generated state types before
the corresponding command runs. Go locks do not implement Rust poisoning.

### Desktop app menus

The desktop builder creates Tauri's built-in menu on macOS, including the
reserved Window and Help IDs. Without an app menu, Windows and Linux start
without a menu bar. An explicit empty menu stays empty.

To modify a running menu, use `gourirt.GetAppMenu(owner)` or
`GetWindowMenu(window)`. `NewMenu(owner, spec)` builds a separate native
tree. Install it with `menu.SetAsAppMenu()` or `SetWindowMenu(window, menu)`.
Both return the previous menu. Passing nil to `SetWindowMenu` detaches the
window menu. Use `PopupMenu(view, menu, position)` with a menu or submenu.
A nil position uses the cursor.

In a Go command, `app.Menu()` returns a retained handle or nil.
`app.SetMenu(menu)` and `app.RemoveMenu()` return the previous menu.
You can restore it with another `app.SetMenu(previous)` and close each
returned handle after use. Check for a non-nil returned handle even
on errors. `app.HideMenu()` and `app.ShowMenu()` keep the menu installed.

Register listeners on a live handle with `app.OnMenuEvent(handler)`
and `app.OnTrayIconEvent(handler)`. Inside either callback, use
`gourirt.AppHandleFor(owner)` to recover the same app as the command
or setup that registered it.

For Tauri 2.13 item handlers, use `NewMenuItemBuilder`,
`NewCheckMenuItemBuilder` or `NewIconMenuItemBuilder`. An item's handler
runs before the app and window listeners. Registering another handler for
the same ID replaces it. Use distinct IDs for independent actions.

```go
item, err := gourirt.NewCheckMenuItemBuilderWithID("grid", "Show Grid").
    Checked(false).
    Accelerator("CmdOrCtrl+Shift+G").
    Handler(func(it *gourirt.CheckMenuItem, event gourirt.MenuEvent) {
        if checked, err := it.IsChecked(); err == nil {
            _ = app.Emit(event.ID, checked)
        }
    }).Build(app)
if err != nil {
    return err
}
defer item.Close()
return submenu.Append(item)
```

The submenu retains the item. The handler receives a borrowed handle,
which can be cloned for later use. The last owner's `Close` releases the
registration.

An item created in JavaScript is also available by resource ID in a Go
command. Use the table of the invoking webview, as for an image.

```go
item, err := gourirt.GetResource[*gourirt.CheckMenuItem](table, rid)
if err != nil {
    return err
}
defer item.Close()
return item.SetChecked(true)
```

The page retains its own handle. Resource IDs belong to the webview. Close every handle returned by a constructor, a lookup,
`Items` or a menu replacement. The `AsSubmenu` and other `As` methods
borrow their item from the returned `MenuItemKind`.

For a direct Rust `Builder::menu` closure, migration follows the returned
tree. It carries over literal IDs, text, enablement, check state, accelerators,
predefined roles and nested submenus. Submenus and icon items accept a
named `NativeIcon` or the app's default window icon. Migration preserves
the difference between an optional `default_window_icon().cloned()` and
an image required by `unwrap()`. For a custom image in Go, pass it to
`NewSubmenu` or `NewIconMenuItem`. Update the image with `SetSubmenuIcon`,
`SetMenuItemIcon` or `SetMenuItemNativeIcon`. Pass nil to clear it.
Native menu images are specific to macOS. Tauri 2.13 menus keep small
images at their original size and scale down larger ones to a maximum
height of 18 points. Use `SetMenuItemIconTemplated(item, image)` to
request template rendering and `item.IconIsTemplate()` to read the flag.
Setting an ordinary or native image clears the flag.

Tauri 2.13 `.handler(|item, event| …)` closures can
change the item, emit its ID, text, enabled or checked state through
`item.app_handle()`, and act on a window found through that handle.
The generated `core.MenuItem.Handler` runs on every activation. A handler
with unsupported actions leaves the menu for a manual port.

A page can retrieve the previous menu
with `Menu.setAsAppMenu()` and update it through the guest API. The same
option can be used from a Go backend.

```go
checked := true
opts = append(opts, gourirt.WithAppMenu(gourirt.AppMenu{
    ID: "bar",
    Items: []core.MenuItem{{
        ID: "view", Label: "View",
        Submenu: []core.MenuItem{{
            ID: "guides", Label: "Guides", Checked: &checked,
            Accelerator: "CmdOrCtrl+Shift+K",
        }},
    }},
}), gourirt.WithOnMenuEvent(func(app gourirt.MenuApp, id string) {
    if id == "guides" {
        _ = app.Emit("picked", id)
    }
}))
```

Both `app.set_menu(menu)?` and `menu.set_as_app_menu()?` in Rust setup
become `gourirt.SetAppMenu(app, menu)` inside `WithSetup`. The same
applies to `menu.set_as_window_menu(&window)?` for a known window.
Migration preserves the order of `hide_menu`, `show_menu` and `remove_menu`
on the app or its handle, including interleaved window creation. A window
with its own menu keeps it when the app menu changes. If the Rust setup
reuses an installed or returned menu, keep that handle in a manual port.

Static constructors, builder chains, `append` and `append_items` can
form one tree. Build that tree in adjacent statements and use each
item once. Keep other setup actions outside the construction sequence.

The event loop runs `WithOnMenuEvent` handlers in registration order.
Listeners registered in setup with `app.on_menu_event` or
`app.handle().on_menu_event` become calls to `gourirt.OnMenuEvent`.
They follow all builder listeners, including those written after
`.setup(…)` in the builder chain.

For a window-specific menu, use `WindowBuilder.Menu` or
`WebviewWindowBuilder.Menu` at creation, or `SetMenu` on a window
from `GetWindow` or `GetWebviewWindow`. The window keeps its own menu
when the app menu changes. Both window types have `IsMenuVisible`,
`ShowMenu`, `HideMenu` and `RemoveMenu`. For a child webview, use the
menu of its parent window. On macOS the application controls the visible
menu bar. The Go setters release the previous handle. Port Rust code that
uses the return value explicitly.

A window's `OnMenuEvent` is keyed by label. A second registration on the
same label replaces the first. The handler receives a `gourirt.MenuWindow`
and the item ID after the app handlers have run, including when the item
came from the app menu. `MenuWindow.Emit` sends to app-wide listeners.
A migrated app receives its native item callbacks and explicit backend
events. The Go menu API (`WithMenu` and `WithMenuHandler`) retains its
own ID mapping and additional notifications.

Migration handles direct callbacks that emit a literal value or the
incoming ID, select a literal action by ID, exit with a fixed code, or
operate on a window found with `if let Some`. Menu and tray callbacks
can branch on that window's `is_visible()`, including a negation and
an optional `else` block. The generated code reads the live state on
each click. A literal `unwrap_or(true)`, `unwrap_or(false)` or
`unwrap_or_default()` supplies the fallback on error. An unsupported
branch leaves the whole callback for a manual port. Check the warnings for
unresolved closures. Port dynamic items, shared handles, custom icons and
other backend logic in Go. Preserve the whole group of handlers if one
of them needs a manual port. A menu found in a helper function or a tray
definition is never installed as an app menu based on discovery alone.

The [menu example](../pkg/migrate/testdata/appmenu) records the guest API
results before and after replacing a native menu in both startup paths.

### Setup tray icons

Use `app.TrayByID(id)` to get a tray icon in a Go command and
`app.RemoveTrayByID(id)` to take the app's reference. Both return a
handle and a boolean. Close each successful result. A retained handle
remains usable after removal. In a command, `app.DefaultWindowIcon()`
provides the configured icon when available.

A direct Rust `TrayIconBuilder` chain in setup becomes
`gourirt.AddTrayIcon(app, options)`. It runs at the original point in
setup. The application retains the icon after the local handle goes out
of scope. A page can retrieve the same resource with `TrayIcon.getById`
or remove it with `TrayIcon.removeById`. Keep the `tray-icon` Cargo
feature and existing guest permissions.

```go
id, title, left := "status", "Ready", false
return gourirt.AddTrayIcon(app, gourirt.TrayIconOptions{
    ID: &id, Title: &title, DefaultWindowIcon: true,
    ShowMenuOnLeftClick: &left,
    Menu: &gourirt.AppMenu{Items: []core.MenuItem{
        {ID: "inspect", Label: "Details"},
    }},
    OnMenuEvent: func(app gourirt.MenuApp, id string) {
        if id == "inspect" {
            _ = app.Emit("picked", id)
        }
    },
})
```

For a command that needs to retain an icon, use `NewTrayIcon(owner, options)`.
Its `Icon` field accepts an image from the same table as the JS image API.
For Tauri 2.13, pass a variant name such as `"Folder"` in `NativeIcon`
instead of an image. Call `SetNativeIcon(&name)` to replace it or
`SetNativeIcon(nil)` to clear it. `SetIconTemplated(image)` enables
template rendering on macOS. `IconIsTemplate()` reports the current flag
there and returns false on Windows and Linux. `TempDirPath` selects the
directory for the Linux AppIndicator backend.
`WithInnerTrayIcon` borrows the native handle on the UI thread. Use its
`AppIndicator` pointer only during that callback.
Use `TrayByID(owner, id)` to look up an icon or `RemoveTrayByID(owner, id)`
to take it out of the application registry. Both return a handle and a
boolean. The owner can be an app, window or webview. Close each returned
handle. Removing the registration immediately invalidates the JS resource ID.
The native icon lives until all remaining handles are closed. A menu can
be replaced with `SetMenu`. Linux keeps an existing menu on `SetMenu(nil)`.

Migration recognizes a static ID, the default window icon, literal
title and tooltip, template and click flags, autosave name, a local
menu tree and simple menu handlers. A tray menu handler receives
items from all menus, including those on windows. Registering the same
function twice gives two calls.

`WithOnTrayIconEvent` and `OnTrayIconEvent` register listeners for all
tray icons, on the builder and in setup respectively. On Windows and
macOS, they run in registration order before the listener for the
individual icon. Linux does not deliver tray pointer events. Use
`TrayIconOptions.OnTrayIconEvent` for the icon's listener.

Migration accepts a direct event emission, an `if let` pattern or one
`match` arm with an empty fallback. It preserves the event kind, button
and button state, for example showing and focusing the main window only
when the left button is released. Port dynamic icons, shared menu
handles, additional branches and later uses of the Rust tray handle in
Go. `IconData` accepts PNG or ICO bytes.

The [setup tray example](../pkg/migrate/testdata/traysetup) checks
lookup, mutation, removal and an error from the original page.

### File watching

`gouri migrate` enables `watch` and `watchImmediate` only on targets where
the Rust dependency `tauri-plugin-fs` has the `watch` Cargo feature. Granting
a capability alone does not compile the command into an app. With the feature
enabled, `Cargo.lock` selects the notification behavior. In particular, fs
2.8.0 coalesces short-lived files differently from 2.7.1. Without a lock,
a simple version requirement starting at 2.8 or later selects the newer
behavior. A broad requirement such as `2` keeps the older behavior.

For a manual port, `tauriplugin.FS()` includes the 2.7 watcher. Use
`tauriplugin.FSWithOptions(tauriplugin.FSOptions{})` to omit watching, or
`tauriplugin.FSWithOptions(tauriplugin.FSOptions{Watch: true, Debounce08: true})`
for the 2.8 watcher.

### SQL drivers

Use `tauriplugin.SQL(tauriplugin.SQLDrivers(tauriplugin.SQLite(), sqlmysql.Driver(), sqlpostgres.Driver()))`
to enable all three. The optional packages are `github.com/choism4/gouri/pkg/tauriplugin/sqlmysql`
and `github.com/choism4/gouri/pkg/tauriplugin/sqlpostgres`. The migration CLI
imports the server packages required across the supported Cargo targets.
Only drivers selected for the running target are registered.

For a direct `.plugin(tauri_plugin_sql::Builder::default()...)` registration
in `main` or `run`, the CLI translates static `add_migrations` lists into
`tauriplugin.SQLMigrations`. It accepts literal `vec!` lists, immutable local
lists and SQL from `include_str!` files under `src-tauri` with the `.sql`
extension. It preserves the file's original UTF-8 bytes and translates
`MigrationKind::Down` entries without running them. If a list is dynamic,
conditional or only partly resolved, the CLI warns and leaves the migration
lists for that builder out of the generated code. Port them before starting
the app, keeping the database URL, version and SQL text identical so the
checksums of existing migrations match.

The SQLite implementation was previously compared with Tauri in 104,701
random calls. Additional desktop comparisons with tauri-plugin-sql 2.6.0
used SQLite, MySQL 8.0 and PostgreSQL 16 on local sockets. These covered
preparing statements, typed results, error responses, reopening databases
and applying migrations across runtimes. Remote TLS and other server versions
were outside that run.

## Configuration compatibility

- `gouri migrate` reads `tauri.conf.json` / `tauri.conf.json5` plus
  `Tauri.toml` and per-platform overlays and generates
  `gouri.conf.json`, Go bindings, and a bootable backend.
- On Windows a focused WebView2 page keeps the keys of a Tauri menu.
  A menu bar installed through Gouri's `WithMenu` option handles its
  own shortcuts. A tray or popup menu alone leaves page keys alone.
- Tauri 2.13 window creation uses the same option names and defaults for
  configured windows and calls from the frontend. On Windows,
  `browserAcceleratorKeys: false` disables WebView2 browser shortcuts.
  On desktop, `onNewWindow` defaults to `deny`. For `allowDefault` the
  initial URL must match the optional `urls` list. `allowTauriWindow`
  applies the list to later navigations of the managed window as well.
  An empty list denies all initial URLs. The Cargo `url-pattern` feature
  selects URLPattern matching. Other builds use glob patterns.
  On macOS, WebKit shares the opener's configuration. Gouri routes
  managed popup requests to the popup's own handlers and checks its
  permissions. A scheme registered only on the opener returns 404 in
  the popup. Apps that depend on the opener's label for these requests
  can see a different result.
- Check migration warnings and compare the generated config to the original.
  Plugin options are retained for backend code, including options for custom
  plugins. Keeping an option does not install a plugin or implement its behavior.
  Verify each plugin against its original npm client and permissions.
- Migration reads the `tauri` dependency and follows feature aliases from
  Cargo defaults and `build.features`. For dependencies declared with
  `workspace = true`, migration adds the shared features declared in the
  selected project's `[workspace.dependencies]` table to the member's
  features. Cargo target tables can select different Tauri features for
  each platform and CPU. Migration generates platform overrides only
  where needed. It uses the same Rust target triples as the desktop
  build hooks (GNU on Linux and MSVC on Windows). Custom Rust targets,
  CPU instruction sets and simulator builds on Apple Silicon still need
  review. The `unstable` feature enables child webview creation.
  `webview-data-url` enables `data:` URLs and applies the configured
  content security policy to embedded HTML. On macOS, `macos-proxy`
  enables the WebKit proxy implementation in both `gouri dev` and
  `gouri build`. Tray commands are available with `tray-icon`
  or a configured tray, and `devtools` enables the developer tools command
  in release builds. `image-png` enables PNG decoding. `image-ico` enables
  ICO, PNG and BMP, including 4-bit and 8-bit run-length encoding.
  Raw RGBA and existing image resources work even
  without either decoder. Re-run migration after changing Cargo features.
- Cargo package and workspace metadata supply missing bundle fields such as
  the short description, homepage and license. Explicit empty strings stay
  empty. Check `build.tauriCliVersion` against the CLI used for packaging,
  especially if the original uses a global CLI. Migration looks for an exact
  local version, including npm and pnpm lockfiles. For RPMs, Tauri CLI
  versions before 2.12.3 use different file modes, dependencies and script
  metadata. The Tauri 2.13 `bundle.linux.deb.compression` setting controls
  both the control and data archives. The default is gzip level 6. Gzip and
  uncompressed output use Go's standard library. For zstd, xz or bzip2,
  install the corresponding command on the packaging machine. Check the
  resulting file with the target's `dpkg-deb`. Some versions reject
  `control.tar.bz2` even when the package comes from Tauri itself.
- With Tauri CLI 2.13, `bundle.linux.pacman` generates the inputs for
  Arch Linux's `makepkg` under `pacman/`. This includes a `.tar.gz`
  containing the `data/` tree, `PKGBUILD`, `.SRCINFO` and any configured
  install and changelog files. The CLI does not run these scripts or
  publish the result. As in Tauri, the first source has the archive's
  SHA-512 and additional sources use `SKIP`. Verify these before publishing.
  Older CLI versions retain their original three Linux formats for `all`.
  Pacman files are excluded from the updater's downloads.
- Desktop entry descriptions retain surrounding whitespace. Line breaks
  are escaped as Desktop Entry text to avoid generating extra keys or
  invalid launcher files. A multiline description can therefore differ
  from the raw template substitution in Tauri.
- For bundled content and `asset://` files, migration follows the
  `tauri-utils` version that Tauri resolves in `Cargo.lock`. Through
  2.10.2 extensions are case-sensitive. Version 2.10.3 recognizes case
  variants. From 2.10.4 a known text extension takes precedence over
  content detection, so a JavaScript file containing `%PDF` still loads
  as JavaScript. Older versions bypass detection only for `.svg`.
- With `app.security.assetProtocol.enable` the desktop runtime serves
  `asset://` using the configured scope and subsequent file selections,
  drops and restored asset grants. New migrations leave that handler in
  place. If a second migration warns about a preserved `main.go`, remove
  the old generated `assetScope`, `assetHandler` and
  `WithProtocolHandler("asset", ...)` block together. Keep custom checks.
  An explicit handler for that scheme takes precedence over the runtime.
  The source `tauri` version also determines the HTTP response. A plain
  `HEAD` request omits the body from 2.0.3. Starting at 2.0.5, scripts
  can read `Content-Range` on partial responses. In 2.10 and later a
  missing file returns 404 and an OS permission denial returns 403. Older
  versions return 500 with the OS error. A scope denial remains 403.
  The resolved `http-range` crate also controls the Range unit. Versions
  before 0.1.6 require lowercase `bytes=`. Later versions accept mixed
  case when a webview passes the header through.
- Linux `asset://` media on x86-64 and ARM64. For imported Tauri CLI 2.13
  projects, the Debian and RPM packages include the per-app GStreamer
  plugin. AppImages include it with `bundleMediaFramework` enabled.
  The CLI checks Tauri's cache, then its own, before downloading
  [gst-plugin-tauri v0.0.2](https://github.com/tauri-apps/tauri-gstreamer-plugin/releases/tag/gst-plugin-tauri-v0.0.2).
  For offline builds, point `GOURI_GSTREAMER_ASSET_PLUGIN` at the release
  file for the target architecture. All copies are checked against the
  same pinned SHA-256. With the asset protocol enabled, the 2.13 runtime
  configures WebKit before launch. `gouri dev` stages the plugin with the
  dev binary. Playback still depends on the system's media codecs.
- Capabilities/permissions: Tauri capability files are scanned during
  migration, synced into the migrated app, and enforced through
  gouri's per-window/per-origin `IPCPolicy` with command scopes
  (allow/deny scope entries attached to granted commands). Subfolders,
  TOML files, `app.security.capabilities`, capabilities written in
  `tauri.conf.json` and `AppManifest::commands` are carried over, and
  `.json5` files when the project enables Tauri's `config-json5` feature.
  Migration reads static `capabilities_path_pattern` and
  `AppManifest::permissions_path_pattern` globs in `build.rs` within the
  selected project. It supports string literals, named strings and
  `concat!`. It does not run arbitrary Rust code to compute paths.
  Static `Attributes::plugin` and `Attributes::plugins` declarations
  keep each `InlinedPlugin`'s `commands`, `default_permission`,
  `permissions/<plugin>` files or `permissions_path_pattern` in a
  separate namespace. A plugin permission cannot grant an application
  command of the same name. Port the plugin handlers to Go and bind
  them under the original `plugin:<name>|<command>` names. Computed
  declarations require manual translation.
  File extensions are case-sensitive. Migration copies the files needed
  by any target. The build and the running application use the JSON5
  setting of the target OS and CPU, including the build script's features.
  For a migrated Cargo project, both `gouri build` and `gouri dev`
  parse every file even with command removal off. A duplicate file ID or
  a second reference to the same file ID fails the build. Inline entries
  replace an earlier selection with the same ID. Platform filters use
  the destination OS. With a resolved `tauri` and `tauri-build` in
  `Cargo.lock`, migration also records direct plugin dependencies for
  the target CPU. A transitive dependency alone provides no permission
  manifest. Before `tauri-build` 2.7, even unselected files are checked
  for unknown permissions on the destination. From 2.7 only selected
  capabilities undergo permission resolution. Gouri checks window,
  webview and remote URL patterns when resolving their commands.
  Source projects using Tauri before 2.12 apply a command deny entry
  across all origins. From 2.12 the origin must match. In development,
  command refusals use the project's permission identifiers, window and
  webview labels, and locked crate versions. Production pages get the
  short denial, while the host retains its own diagnostic in the log.
  Without any capability, core and plugin commands are refused as in
  Tauri. A rule matches the current host's `windows` pattern or the
  invoking view's `webviews` pattern, including character classes such as
  `pane[1-3]`. A reparented webview retains its label and takes on its
  new window's grants. In a command, use `ipc.NativeWindowLabelFromContext(ctx)`
  and `ipc.NativeWebviewLabelFromContext(ctx)` to read the two labels.
  A generated command with a `tauri::WebviewWindow` parameter rejects
  calls while the window hosts a view with a different label. This
  includes calls from the primary view. The [child view comparison](../pkg/migrate/testdata/childviews/README.md)
  checks this before and after reparenting and verifies argument errors
  in the order that Rust extracts the parameters.

  An app can add a capability after launch. Use
  `handle.AddCapability(gourirt.RawCapability(text))` with a trusted JSON
  or TOML document. For example, this builder lets a local editor window
  change its title on Linux.

  ```go
  err := handle.AddCapability(gourirt.NewCapabilityBuilder("editor").
      Window("editor-*").
      Platform(gourirt.PlatformLinux).
      Permission("core:window:allow-set-title"))
  ```

  A successful addition applies to existing and future windows. It
  does not enable an IPC-disabled window or compile missing commands.
  The generated app passes the same policy to `router.SetPolicy` and
  `gourirt.WithIPCPolicy`, then uses `gourirt.WithCapabilityRouter(router)`
  to keep its dedicated command router in sync. Leave independent routers
  separate if they have their own restrictions.

  Migration recognizes `app.add_capability(...)` and
  `app.handle().add_capability(...)` in supported setup callbacks. Use
  fixed strings, `include_str!` for project JSON or TOML files, or an
  inline `tauri::ipc::CapabilityBuilder` with fixed labels, platforms,
  origin patterns, permissions and string scope lists. Port dynamic
  expressions and structured scope values in Go. An unsupported step
  defers the entire setup callback. Never use page input as a capability.

  Through Tauri 2.5, `create_webview` uses a separate `label` and requires
  `x`, `y`, `width` and `height` in `options`. It ignores unrelated fields.
  From 2.6 it reads `options.label` and uses `WindowConfig`, which checks
  unknown fields. The `tauri-utils` dependency in `Cargo.lock` selects the
  available window fields, effect names and color formats for both these
  calls and `app.windows`. For example, 2.10.2 parses each pair of digits
  separately. From 2.10.3 it trims surrounding whitespace and checks for
  hexadecimal digits first. Migration preserves legacy colors as RGBA.
  Invalid platform or permission names can still go unreported at build time.
- Custom protocols registered by the application are not part of its own
  content automatically; name them with `runtime.WithLocalOrigins`.
- `beforeDevCommand` / `beforeBuildCommand` and `devUrl` waiting are
  honored by `gouri dev` / `gouri build`; `--config` merge patches are
  supported.
- For a migrated Tauri 2 project with a local `frontendDist` directory and no
  `devUrl`, `gouri dev` starts the static server on loopback. It tries ports
  starting at 1430. Select a port with `--port` or `TAURI_CLI_PORT`, or use
  `--no-dev-server` to load embedded assets. Smoke tests still use embedded
  assets unless you provide `--dev-url`.
- The server watches subdirectories and reloads the webview without restarting
  Go. As in Tauri CLI 2.12.6 it checks the first event of each one-second
  batch. On Linux a direct overwrite can start with an open event and skip
  reload. A save that replaces the file triggers reload. Folders you also
  list in `additionalWatchFolders` still trigger a backend rebuild.

### Linked projects

For a new Tauri 2 application backend generated inside its original project,
`gouri migrate` records relative paths and hashes of the generated files in
`gouri.tauri.json`. Keep that file in version control. On each `gouri build`
and each `gouri dev` rebuild, the CLI reads the Tauri config, platform
overlays, Cargo metadata, app permissions and capability files again. It
resolves paths relative to the original project. Each build embeds the
same inputs used to validate the permissions and select command handlers.
Changes to the originals take effect without rewriting Go code or the copies
under the backend. The development watcher tracks config and ACL file changes.
Restart the development session after changing its server or startup hook.

In a linked project `--config` and `-c` take Tauri settings. Pass an inline
JSON object or a JSON, JSON5 or TOML file. The CLI combines repeated
arguments first, keeping nulls, and applies that patch after the platform
overlay and before translating the result. This keeps paths such as
`build.frontendDist` relative to the Tauri directory. Hooks, custom runners
and the development app receive the original combined patch through
`TAURI_CONFIG`. The embedded copy uses the translated settings. Standalone
projects continue to accept patches in Gouri's config format.

If only the Go copy of a file changed, the CLI keeps that edit. If both
versions of the same file changed and disagree, the build stops and names
the conflict. Restore the original generated copy to follow Tauri for that
file. A missing Tauri config also stops the build. For an independent
backend, review the copies, including any permissions revoked since
migration, then remove `gouri.tauri.json`. Plain `go build`, older projects
without a link and backends generated outside the project use the copies.

The link refreshes configuration only. Changes to Rust handlers and plugin
registrations still require corresponding Go code.

When you rerun `gouri migrate`, it updates the command scaffold only if
both `backend_migrated.go` and `backend_migrated_test.go` still match their
generated contents. It keeps edited files together, reports them in
`filesKept`, and also keeps older files it cannot identify as unchanged.
In linked projects it checks for local edits to configuration and
permissions before writing any files. Resolve conflicts in those inputs
first, including any revoked permissions.

To compare new Rust declarations with a port, pass `--out` with a fresh
directory and merge the relevant changes. Generated tests check argument
serialization and command signatures without executing the handlers. Add
tests for the behavior of each ported command.

## Known incompatibilities (read before migrating)

1. **Rust backend code does not carry over.** Commands are re-implemented in
   Go (bindings are generated; bodies are yours to port, or an agent skill —
   `/tauri-to-gouri` — can drive the port). Domain logic in Rust crates must
   be rewritten in Go or kept behind a separate native library you load
   yourself; the latter is a hybrid architecture, not Pure Go, and should
   be described as such.
2. **Community Rust plugins require a Go backend.** Migration recognizes
   static builders, local initialization functions and certain direct
   local Cargo dependencies. Port custom command bodies, callbacks and
   unrecognized plugins. Keep the original capability checks.
3. **Mobile support is experimental.** Migration reads mobile overlays and
   build guards. The [mobile hosts](../mobile/README.md) exercise a separate
   lifecycle and ABI experiment. Desktop validation does not establish
   compatibility on iOS or Android.
4. **Number conversion depends on the source build.** Command arguments
   and JSON request bodies follow `serde_json`'s default decimal conversion.
   For example, `0.9999999999999999` becomes `1.0`. Migration detects
   `float_roundtrip`, `preserve_order` and `arbitrary_precision` in the app and
   through local Cargo paths inside the selected project. It accounts for
   target-specific dependencies, workspace aliases, default features and
   optional packages. Cargo resolver 1 combines JSON features from
   normal, build and target dependencies. Resolvers 2 and 3 separate
   the host and target. A workspace uses the root resolver setting.
   `float_roundtrip` retains the original value here.
   Built-in command arguments use these features too. Store keeps nested
   object order in its default values, changes, reads and saves when the
   source enables `preserve_order`. The store's top-level keys are a Rust
   `HashMap` with no stable ordering guarantee. Custom Go codecs and
   untyped Go arguments still receive ordinary Go maps.
   Migration also reads the `serde_json` version used by Tauri
   from `Cargo.lock` for numeric argument errors and JSON store files
   (`1e19` through 1.0.146,
   `1e+19` since 1.0.147). Check the actual build for features added by
   registry or Git dependencies, or when there is no lockfile.

   With `arbitrary_precision`, generated `serde_json::Value` parameters
   use `json.RawMessage`. The command visitor reads a numeric token at
   the target type's width. For example, passing `2.3` to an `i32` now
   reports `invalid number`. For adjacently tagged enums, Serde buffers
   the content if it precedes the tag. This can change the reported type
   even for the same numeric token. The locked crate also selects exponent
   normalization (1.0.149) and whether a Value argument can turn `0.000001`
   into `1e-6` (through 1.0.154). This cannot recover digits a JavaScript
   `Number` lost before invoking the command. A custom Go JSON decoder
   controls the precision of any values it parses itself.

   Generated application bindings use `tauricmd.Int128` and
   `tauricmd.Uint128` for Rust `i128` and `u128`. Use
   `tauricmd.ParseInt128` or `tauricmd.ParseUint128` with a decimal
   string to construct a value. Results serialize as JSON numbers.
   Tauri's `CommandItem` rejects a direct `i128` or `u128` parameter
   even for zero. Values within an `Option`, struct or collection are
   handled by `serde_json`. An integer outside the range of `i64` and
   `u64` needs `arbitrary_precision` in the source for those value
   arguments. Numeric map keys keep their decimal digits in both modes.

   A `serde_json::Number` parameter uses `json.Number`. A `PathBuf`,
   `Url`, `Uuid`, IP address or socket address uses a Go string. The
   generated decoder applies the Rust visitor to values and object keys
   before calling the command. For example, `http://EXAMPLE.org:80`
   arrives as `http://example.org/`. URLs, UUIDs and addresses constructed
   by the Go command should already be in their canonical form. UUID
   diagnostics use the application's direct `uuid` 1.x dependency from
   `Cargo.lock` when available. The fallback follows the current visitor.

   `tauricmd.CString` stores bytes without a terminating NUL. Its wire
   representation is an array of bytes. `tauricmd.OSString` keeps a
   Unix byte sequence or Windows UTF-16 code units, including unpaired
   surrogates. A nonempty map keyed by either type cannot be returned
   as a JSON object. `BTreeSet` bindings for these types and network
   addresses sort by native values and remove duplicates. In particular,
   `tauricmd.IPSet` and `tauricmd.SocketSet` contain `net/netip` addresses
   and endpoints.

   For a Rust `tauri::Size`, set exactly one field of `tauricmd.Size`.
   For example, `tauricmd.Size{Physical: &tauricmd.PhysicalSize[uint32]{Width: 640, Height: 480}}`
   returns `{"Physical":{"width":640,"height":480}}`. The corresponding
   `Position` and `PixelUnit` types also distinguish logical from physical
   coordinates. Concrete types such as `LogicalPosition<f64>` have no
   wrapper. Constraints serialize absent dimensions as `null`.

   Application bindings also support `tauricmd.EventTarget`, RGBA
   `tauricmd.Color`, `tauricmd.BaseDirectory` and `tauricmd.WindowSizeConstraints`.
   A theme, window effect, webview URL or safe path arrives as a string
   after its Tauri visitor has run. Supply a supported spelling when
   constructing a response in Go. These rules follow imported and
   re-exported Tauri types. A local struct named `Size` still uses its
   own fields.

   For a `tauri::Config` result such as `app.config().clone()`, return
   `tauricmd.CurrentConfig(ctx)` from the Go desktop command. It produces
   an independent `tauricmd.Config` with the source project's relative paths
   and the defaults of the resolved `tauri-utils` version. Tauri's
   `generate_context!` leaves out the build hooks and resets many installer
   options. The snapshot also preserves the asset scope but reports the
   generated value of `assetProtocol.enable`. The file server still uses
   the application's configured flag and permissions. The helper never
   adds a command to the frontend. Only return settings your callers should
   see, including any values in `plugins`.

   The same type can receive a `tauri::Config` command argument. In that
   direction, build hooks, installer options and asset settings remain
   ordinary data. Reading the argument has no effect on the running app.
   To construct a new record in Go, use `tauricmd.DefaultConfig` with
   the resolved `tauri-utils` version and set its `Identifier`.
   A command accepts a literal semantic version. Only the project loader
   can read a version from a file. On older releases the order of object
   keys in plugin settings or a CSP map can change between Rust launches.

   Commands can also take or return `AppConfig`, `BuildConfig`,
   `BundleConfig`, `SecurityConfig` and `PluginConfig` from
   `tauri::utils::config`. To return one section with its release-specific
   field names, use the corresponding method on `tauricmd.Config`.
   For example, `cfg.SecurityConfig()` retains the source schema when
   `cfg` came from `tauricmd.CurrentConfig(ctx)`. Plugin values arrive
   as `json.RawMessage`. Their nested objects follow the command's
   `serde_json` key order and number representation.

   In `app.config()`, a plugin's nested JSON keys keep their source order
   when `preserve_order` is enabled both for the build that expands
   `generate_context!` and for the application. Platform overlays can
   add, replace or remove keys. Updater settings in this snapshot retain
   custom fields, empty lists and explicit false values. The native
   installer continues to use its validated options.

   For a `tauri::Monitor` result, a Go command can call
   `tauricmd.CurrentMonitor(ctx)`, `PrimaryMonitor(ctx)`,
   `MonitorFromPoint(ctx, x, y)` or `AvailableMonitors(ctx)` in the
   same package. Pass the command context so the native query uses
   the invoking view's window. The first three return a pointer that
   can be nil. Tauri versions before 2.6 omit `workArea`. Rectangle
   results use `tauricmd.Rect`, `PhysicalRect[P, S]` or `LogicalRect[P, S]`.
   `tauricmd.DefaultRect()` creates an empty logical rectangle at the origin.

   `tauri::image::JsImage` becomes `tauricmd.JSImage`. Check `Kind` to
   distinguish a path, encoded bytes, a resource ID and raw RGBA pixels.
   Receiving the argument does not open the path or resolve the image.
   A Go command can call `img.Resolve(ctx)` to get an independent RGBA
   snapshot. Pass the command context so IDs use the calling webview's
   resource table and decoding uses the app's image features. For
   `tauricmd.JSImagePath`, apply the app's file access rules before
   calling `Resolve`. With a decoder enabled it reads the local file.

   `tauricmd.ProgressBarState` preserves an absent status or progress.
   A `WindowEffectsConfig` uses the locked tauri-utils color parser. Before
   tauri-utils 2.10 the generated type is `ClassicWindowEffectsConfig`,
   which has no `interactive` field.

   A `tauri::utils::config::WindowConfig` argument becomes
   `tauricmd.WindowConfig`. It uses the same field names, aliases and
   defaults as window creation. A handler can set `options.Title` and
   return `options`. The response retains the original tauri-utils
   schema. For example, 2.11 includes `browserAcceleratorKeys` and
   `onNewWindow` even when both have their default values. To construct
   a fresh record, pass the tauri-utils version from Cargo.lock to
   `tauricmd.DefaultWindowConfig`. Decoding a record does not open a window.
5. **Binary values have several wire types.** For original Tauri calls,
   `Vec<u8>` results are JSON arrays. A raw `tauri::ipc::Response` arrives
   as an `ArrayBuffer`. Verify empty input and views with nonzero offsets.
   The `gouri://` streaming protocol has separate range request semantics.
6. **Installers.** The targets are app/DMG (macOS), `.deb`/`.rpm`/AppImage
   (Linux), and NSIS/WiX-MSI (Windows), each installed and removed in CI on
   its OS. The Windows installers use the templates of tauri-bundler 2.11.1
   and copy the configured WebView2 folder for `webviewInstallMode.type`
   set to `fixedRuntime`. Place it under the Tauri backend directory and
   use a relative path. WiX also links `.msm` merge modules found next to
   the built executable. With `bundleVCRuntime` enabled, both installers
   include the target's Visual C++ runtime DLLs. Gouri uses the installed
   Visual Studio `vswhere.exe` on Windows. To specify the location directly,
   set `VCTOOLS_REDIST_DIR` to the parent of the versioned directories.
7. **npm packages:** `@gouri-apps/api` and `@gouri-apps/tauri-compat` are
   currently consumed from the repo/generated `.gouri/tauri-compat`
      directory; public npm publication is pending. This line will be
   updated with the version-sync policy when packages are published.

## How migration surfaces gaps

`gouri migrate ./your-tauri-app` will:

1. Scan config, capabilities, and Rust command signatures.
2. Generate the Go backend and compat shims, and add the translated plugins of
   `Cargo.toml` to `main.go`.
3. Report unsupported settings and unresolved command registrations.
4. Leave you a bootable app you can verify immediately with
   `gouri dev --dir ./gouri-backend --smoke-test` — a real WebView boot +
   IPC check, structured JSON result, non-zero exit on failure.

If a warning names something your app depends on, that is a real gap, not a
formality — check this page, then file an issue with the warning text.
