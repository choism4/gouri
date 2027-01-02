# Changelog

All notable changes to Gouri are documented in this file.

## [Unreleased]

### Fixed

- Fix Go-to-TypeScript generation in `pkg/ipc` (`GenerateDTS` and `GenerateRouterDTS`) to match `encoding/json` and `NormalizeNilSlices`: emit `string | null` for `[]byte`, `number[]` for `[N]byte`, `Record<K, V> | null` for maps, `unknown` for unsupported map keys and `json.Marshaler`, `string` for `encoding.TextMarshaler` and `,string`-tagged scalars, `number` for `json.Number`, BFS dominance/diamond ambiguity for embedded structs (with optional fields for pointer embeds), sanitized generic struct names, and disambiguated colliding struct names across packages.
- Run `build.beforeBuildCommand` when `gouri dev --smoke-test` is invoked without `--dev-url` and the configured `frontendDist` directory does not yet exist, and list next steps (`beforeBuildCommand` / `--dev-url`) in the missing-assets error (#411).

### Added

- Add `ipc.GenerateRouterDTS` and `ipc.WriteRouterDTS` to emit TypeScript definitions (`GouriCommands`, strict `GouriInvoke` on `window.__GOURI__.invoke`, and `@tauri-apps/api/core` overloads) from `*ipc.Router` commands registered via `ipc.Handle*` without linking `reflect.Method` or `MethodByName`, plus `scripts/check_dts.sh` verified by `tsc` on Linux CI.
- Export `EmitFilter` in `pkg/runtime` as a thin layer over `internal/port/tauri` so migrated backends can filter event recipients by `EventTarget`.
- Download pinned NSIS 3.13 and WiX Toolset v3.14.1 automatically on Windows when they are not installed, matching `tauri-bundler` 2.11.1 and honoring `NSIS_PATH`, `bundle.useLocalToolsDir`, and mirror environment variables (#412).
- Add typed `ipc.Handle*` command helpers in `pkg/ipc` (#406).
- Add `scripts/size_budget.sh` and CI checks for stripped binary sizes, `reflect.Method` / `MethodByName`, and non-init `crypto/tls` symbols on macOS and Windows (#406, #407).

### Fixed

- Emit PascalCase predefined menu roles (`CloseWindow`, `SelectAll`, `HideOthers`, `ShowAll`, etc.) instead of Rust snake_case method names in `gouri migrate`'s `main.go` menu guidance comment so `NewPredefinedMenuItem` accepts them, and note when nested submenu items are omitted.
- Restore original `tauri.conf.json` `bundle.externalBin` names from `build.tauriConfigSource` in `internal/desktopadapter/config.go` so `Command.sidecar()` from the page works on migrated apps while the bundler and `gouri dev` keep using the rebased paths (#421).
- Update `gouri migrate`'s `main.go` menu guidance comment to emit a commented `gourirt.WithAppMenu(gourirt.AppMenu{...})` literal and mention `gourirt.SetAppMenu` instead of `gourirt.WithMenu`.
- Map `shell:allow-execute`, `shell:allow-spawn`, `shell:allow-kill`, `shell:allow-stdin-write`, and `shell:allow-open` to their real commands in `gouri migrate`'s capability summary.

### Changed

- Emit receiver-aware, error-checked setup hints in `main.go` for unported `.setup(...)` closures and named setup callbacks, covering `manage`, `get_webview_window`, `listen`/`once`, `path().*_dir()` with `create_dir_all`, and spawned `emit` calls (#427). Skip decoders on positional `Serialize`-only enum variant wrappers and keep constants for non-skipped variants of `#[serde(skip)]` unit enums (#427).
- Generate typed Go structs and `MarshalJSON` methods without decoders for `#[derive(Serialize)]`-only enums (and their payload structs) whose JSON is certain, plus typed wire-name constants for unit enums (#427). Warn on custom `impl serde::Serialize` structs and `serialize_with`/`with` or unsupported `skip_serializing_if` fields, and emit `Channel` enum send hints and `RwLock`/`AsyncRwLock` lock hints (#427).
- Emit targeted, receiver-aware Go hints with error checks and resolved state types inside `gouri migrate` command stubs, add mutex/bytes hints and clearer manual-port warnings, and document fallback `any` enums with serde metadata, verified example JSON, and a review-count warning.
- Raise the default `--smoke-test` timeout from `5s` to `30s` in `gouri dev`, `gouri init`, and `gouri migrate` generated `main.go` (respecting an explicit `--timeout` or `GOURI_SMOKE_TIMEOUT`), and on timeout suggest a longer `--timeout` (plus `dbus-run-session -- xvfb-run -a` on Linux).
- Register `gouri init` commands with `ipc.HandleValue` instead of `BindStruct` and load `./app.js` with `devMode` set to `false`. Compared with v0.13.2, stripped `gouri build` binaries drop from 20.72 to 14.83 MiB on macOS arm64, 22.76 to 16.27 MiB on Windows amd64, and 20.75 to 16.52 MiB on Linux amd64. An app made with `gouri init` before must switch its commands to `ipc.Handle*` and pass `false` to `protocol.NewFromConfig` to get this size (#407).
- Switch `gouri migrate`'s `emitStructCommands` to `Bind(string, core.InvokeHandler)` without `BindStruct` or `MethodByName`. It binds `lowerCamelCase` names first and legacy aliases second, keeps missing or `null` alias payloads as zero values, registers only migrated commands (not extra exported methods), and imports `pkg/core` (#407).
- Inline `protocol.NewFromConfig` so a constant `false` `devMode` lets the linker drop `DevProxyProvider` and `crypto/tls`. Compared with v0.13.2, the migrated fixture drops from 17.01 to 14.82 MiB on macOS arm64, 18.60 to 16.26 MiB on Windows amd64, and 16.97 to 16.50 MiB on Linux amd64. An existing migrated app gets this size just by updating the library, without any edit (#407).
- Move package-level interface assertions for `*desktopapp.App` and `*protocol.DevProxyProvider` into tests, fold away `newDevServer` on desktop builds, switch `protocol.Router` off concrete `*DevProxyProvider` checks, guard `publicassets.playMedia` to Linux, and switch `gouri-starter` and `smoke-app` to `ipc.Handle*` (#406).

## [v0.13.2] - 2026-12-31

### Added

- Add `DirectInflightTracker.Repeat` and `DirectInflightCall.Overtaken` in `pkg/ipc` so a direct IPC fallback atomically claims, rejects, or reserves a call name before a late request registers it.

### Fixed

- Run the command of a `__GOURI_INVOKE__` call once when the page sends the call again before its first request has been let in. The late request ends without running the command. The 4096-name limit per document is now shared by direct requests and messages.
- Notarize and staple the macOS `.app` before building a `.dmg` so the app inside the disk image carries its notarization ticket. Zip the app with `--sequesterRsrc` and sign the zip before submitting, and sign DMGs when using a non-ad-hoc signing identity.
- Accept Tauri's macOS notarization variables (`APPLE_PASSWORD`, `APPLE_API_KEY`, `APPLE_API_ISSUER`, and `APPLE_API_KEY_PATH`, searching `./private_keys`, `~/private_keys`, `~/.private_keys`, and `~/.appstoreconnect/private_keys` when the path is unset) while keeping `--notary-profile`, `GOURI_*`, and `APPLE_APP_SPECIFIC_PASSWORD`, and redact notarization secrets from errors.
- Do not report a smoke-test timeout after `Quit()` has already been called when shutdown finishes past the deadline; log `smoke_test_shutdown_pending` once instead so a hanging shutdown stays visible, and keep the timeout active if exit is prevented.

## [v0.13.1] - 2026-12-31

### Added

- Add `DirectInflightTracker.Started` in `pkg/ipc` to report whether a direct IPC call whose grace period ended or that was already claimed has started its command. Up to 4096 call names are kept per window until `CancelWindow` is called.

### Fixed

- Run a Tauri IPC call once when a page loses the answer to a custom-scheme request and repeats it as a message. Whichever path passes its checks first claims the call; the repeat waits for or receives the kept answer (500 ms to 1 s, 64 MiB per document), or returns an error if the answer is no longer kept or another repeat is already waiting.
- Remember `__GOURI_INVOKE__` call names until their document ends (up to 4096 per document) and reject late or duplicate repeats with an error instead of running the command again after the 500 ms grace period. A repeat that arrives before its request is registered can still run the command twice.
- On macOS, open `window.open()` popups without a URL like `about:blank`, and let `window.close()` close an allowed popup's window. A web view supplied by the application in `NewWindowCreate` keeps its own delegate.
- On Windows, keep the WebView2 parent subclass on the actual native parent window when a handler moves the web view again during reparenting, so the web view continues to follow its parent's size and focus.
- On Windows, always report a page-load failure event when WebView2 commits an error page, even after WebView2 retries the load with a status that previously prevented the event.
- On Linux, claim WebKitGTK custom-protocol scheme requests before answering them so reentrant close or responder calls cannot drop or reuse an in-flight request. Read a popup opener's ID before creating the popup window, and attach the destroy handler before adding the box.
- Recover when a macOS disk image stays busy after `hdiutil detach`: confirm ownership through `hdiutil info`, keep retrying for up to 24 more seconds (30 seconds total), and force-detach only an image proven to belong to the build with nothing mounted.
- Retry `hdiutil create` for up to 30 seconds when macOS reports `Resource busy`, removing any partial disk image at the output path before each retry. Other errors still fail immediately.

## [v0.13.0] - 2026-12-30

### Added

- Add file scope rules, access checks and native file reads to migrated startup code. Keep file and asset protocol scopes separate. Resolve paths through the application manager, and use `runtime.JoinPath` to join paths like Rust's `PathBuf`.
- Carry typed vectors, hash maps and optional values into command state. Share `Arc` state between registrations and windows with `tauricmd.Arc`, and port locks from Tokio and Tauri's async runtime with `AsyncMutex` and `AsyncRwLock`.
- Register, remove and query global shortcuts from Go, one at a time or in batches. Handlers can receive the owning app, the shortcut ID and the press or release state.
- Read launch arguments and AppImage directories with `Env` and `EnvFor`. Read the values of the OS plugin from Go commands.
- Add capabilities to a running application from JSON, TOML or `NewCapabilityBuilder`. `WithCapabilityRouter` applies the same update to the application's command router.

### Changed

- Update mocks of the desktop app handle for the new methods `Env` and `AddCapability`.
- Generated applications connect their command router to runtime capability updates.

### Fixed

- Accept `move` closures without a space before the parameters when migrating desktop callbacks.
- Skip locale variables with invalid text on Linux and use the next one.

## [v0.12.0] - 2026-12-30

### Added

- Access desktop window handles and borrow the native webview on the UI thread. Keep opener relationships, managed popup handlers and download destinations when porting supported callbacks.
- Expose typed plugin configuration, command and global scopes, URI schemes, event and drop callbacks, and plugin replacement at runtime. Support the desktop restart and request-restart APIs.
- Open a store during setup, share it with the frontend and condition startup actions on stored values. Carry tray icon templates, native menu images, per-item handlers and AppIndicator directories through migration.
- Keep supported log filters, formatters, source locations and structured fields in file, console and webview output.

### Changed

- Update mocks for new methods on desktop handles. Native webview references are valid only within the callback.

### Fixed

- Respect plugin setup order and preserve store number types and reload errors. Follow the selected Tauri version for menu item callbacks and macOS image sizing.

## [v0.11.0] - 2026-12-30

### Added

- Port supported ready, resume, open, reopen and exit callbacks. Preserve window close, resize, drop, menu and tray actions in the application event loop.
- Control the initialization scripts and invoke system from Go. Use supported Windows and Linux event loop options, development tools, macOS content recovery and typed window settings.
- Work with browser profiles and cookies through the desktop handles. Handle webview permission requests with a fallback to the application.

### Changed

- Update mocks for the expanded app and webview interfaces. `Webview.CookiesForURL` now accepts a URL string in place of the internal URL type.

### Fixed

- Route channel responses, interceptors and completion to the originating webview. Keep native listener targets separate when a window is closed and its label is reused.
- Respect the selected Tauri version when cleaning up application resources before exit.

## [v0.10.0] - 2026-12-30

### Added

- Open webview windows from a command's app, window or webview handle. Use a configuration entry by index or choose a URL variant explicitly. Query displays, adjust constraints, cursors, icons and progress indicators, and control the attached webview from Go.
- Expose the current application, theme, menu, tray and asset resolver to ported code. Preserve stored asset bytes when iterating over the bundle.
- Migrate supported synchronous and asynchronous custom URI handlers, including shared response helpers, binary bodies, repeated headers and encoded paths. Keep supported web resource hooks attached to their original builders.

### Changed

- `NewWebviewWindowBuilder`, `WebviewWindowBuilderFromConfig` and `GetWebviewWindow` now accept `any` as their first parameter. Direct calls with `core.App` continue to work. Update stored function types and mocks of the extended app, window and webview interfaces.

### Fixed

- Keep parent relationships, label errors, menu changes, theme changes and local event handlers in the original order when creating windows. Keep the application available to menu and tray callbacks.
- Preserve child webview bounds, automatic resizing and reparenting restrictions. Route webview operations to the intended document even when multiple webviews share a native window.
- Use AppKit's event pool when forwarding application and window events on macOS. Keep temporary responder objects alive until AppKit finishes dispatch.

## [v0.9.0] - 2026-12-29

### Added

- `gouri migrate` reads Tauri configuration, Cargo features, registered commands, capabilities and plugin versions. Generated projects keep using the original frontend and can pick up source configuration changes at build time.
- Port application commands with live window, webview, channel, resource, state and plugin handles. Generated bindings preserve more Serde wire types, Tauri event targets and structured rejections.
- Preserve supported setup, menu, tray, window, page and lifecycle callbacks. Handle cold launches, second-instance arguments, deep links, saved window layouts, file drops and close vetoes.
- Use the original app's plugin instances for file I/O, dialogs, the clipboard, notifications, URL opening, stores, shell commands and sidecars.

### Changed

- Use the installed CLI module version in new projects. Preserve existing Go command bodies on repeat migrations and report code that needs a manual port.
- Plugin helpers accept `tauriplugin.Manager` so commands can access the running app through a native handle. Direct calls passing `core.App` still work. Update explicitly stored Go function types to take `tauriplugin.Manager` where needed.

### Fixed

- Keep JSON objects intact when an application field happens to match the legacy Gouri binary marker. Explicit binary replies still arrive as an ArrayBuffer.
- Preserve WebView2 keyboard input with native menus, and pass macOS dialog replies back to the waiting command through a worker.
- Honor `bundle.windows.bundleVCRuntime` for NSIS and MSI. Select redistributable DLLs for the target architecture from the latest version under `VCTOOLS_REDIST_DIR` or the installed Visual Studio redist directory.
- Link WiX `.msm` merge modules from the executable directory using the IDs generated by tauri-bundler.
- Use a configured WebView2 `fixedRuntime` for Windows dev and release builds. Include its files in NSIS and MSI packages without launching the system WebView2 installer.
- Resolve imported Rust structs in their defining modules and preserve Serde nulls, conditional omission, directional fields and flattened fields in generated JSON.
- Preserve Cargo package metadata, the executable name, GTK window identity and desktop application categories.
- Keep Gouri convenience aliases out of the Tauri command surface for translated plugins.
- Respect Tauri bundle activation and run `beforeBundleCommand` after compilation. Skip updater packaging with `--no-bundle` and support local unsigned builds with `--no-sign`.
- Generate bindings for registered application commands under their Tauri names, including command renames and argument casing. Preserve required argument errors and JSON byte vectors.
- Resolve an explicit `index.html` to the app root, load the default window icon on Linux and macOS and expose window movements via `runtime.WithOnWindowMoved`.
- Carry over plugin configuration, including custom options for backend code. Use Cargo metadata for missing package fields and honor the original Tauri CLI version when building RPMs.
- Include Linux tray dependencies and package `bundle.linux.deb` file mappings, dependency relationships, changelog and maintainer scripts.

## [v0.8.1] - 2026-12-29

Install the CLI and update existing projects with `go get github.com/choism4/gouri@v0.8.1` and `go mod tidy`. Rebuild the app to pick up the runtime changes.

### Fixed

- Preserve camelCase command arguments and IPC channel tokens, and generate a helper to stream updates back to the calling window.
- On Windows, let an application finish quitting when the last internal paint message is missing.
- `gouri migrate` finds imported Rust commands and preserves Tauri v2 startup windows, deferred creation, blank titles, window effects and configured tray icons. It also carries over the main binary name, GTK app ID setting, development CSP and versions from project JSON files or explicit Cargo package versions.

## [v0.8.0] - 2026-12-27

Install the new CLI. To update the library in an existing application, run `go get github.com/choism4/gouri@v0.8.0` and `go mod tidy` in the project folder, then rebuild. Refresh the vendor folder with `go mod vendor` if you use one.

The installers of `gouri build` are now those of Tauri.

### Added
- **`.rpm` packages.** `bundle.targets` takes `rpm`, with every option of `bundle.linux.rpm`: dependencies, scripts, files, compression and a signature with `TAURI_SIGNING_RPM_KEY`.
- **Every option of Tauri's Windows installers.** `bundle.windows.nsis` and `bundle.windows.wix` take languages, templates, hooks, images and the other settings that they have in Tauri, and `installMode: "both"`. An `.msi` is built for each language. `bundle.licenseFile`, `webviewInstallMode`, `minimumWebview2Version` and `allowDowngrades` work for both.
- `bundle.linux.appimage` with `bundleMediaFramework` and `files`, `bundle.linux.deb.desktopTemplate`, and `bundle.license`.
- `gouri migrate` carries all of these over.

### Changed
- **The AppImage contains GTK 3 and WebKitGTK of the computer that builds it**, as Tauri's does. It starts on systems without them, is about 86 MB for the example application, and needs a glibc that is as new as the one of that computer. Build it on the oldest system that you support. GTK 3 and WebKitGTK have to be installed there.
- **`"all"` builds an `.rpm` on Linux too**, as in Tauri.
- The Windows installers are made from the templates of tauri-bundler 2.11.1, so their pages are those of Tauri. The `.msi` adds a shortcut to the desktop, and its shortcut in the start menu is in a folder with the name of the product.
- The desktop entry of a `.deb` and of an AppImage is named after the product, not after the program, as in Tauri.

### Fixed
- **`gouri dev` no longer rebuilds without end after a change** in a project whose `frontendDist` is another folder than `dist` of the application, which is the usual case after `gouri migrate`. Each build copied the pages, and the copy counted as the next change.
- `gouri dev` notices a change that is made while the first build runs.

### Security
- **Windows: `pkg/plugin/updater` starts the installer from a folder that other programs of the same user cannot change.** Before, such a program could replace the installer in the temporary folder after its signature was checked. The translated `tauriplugin.Updater` works as Tauri's does and still uses the temporary folder.

### Not supported
- `webviewInstallMode` with `fixedRuntime` stops the build, and `.msm` files next to the program are not picked up.

## [v0.7.0] - 2026-12-26

An application made with v0.6.0 or v0.6.1 needs no change. The plugins of `pkg/plugin` behave as before; the translated plugins below are used only by an application that adds them.

### How to update
Install the new `gouri` command. In the folder of your project that contains `go.mod`, run `go get github.com/choism4/gouri@v0.7.0` and `go mod tidy`, and `go mod vendor` if the project has a Go `vendor` folder. If your application uses a version before v0.6.0, follow the steps of v0.6.0 below as well.

### Added
- **Twenty-four official plugins of Tauri as translations of their own Rust code: `gourirt.WithTauriPlugins` and `pkg/tauriplugin`.** autostart, cli, clipboard-manager, deep-link, dialog, fs, global-shortcut, http, localhost, log, notification, opener, os, persisted-scope, positioner, process, shell, single-instance, sql, store, updater, upload, websocket and window-state, on macOS, Windows and Linux. Pages use the original `@tauri-apps/plugin-*` packages, or `window.__TAURI__` with `app.withGlobalTauri`. Permissions, scopes and settings have Tauri's names. CI compares them with a real Tauri application on Windows and macOS.
- Go code shares these plugins with the pages: `tauriplugin.OpenStore`, `RegisterShortcut`, `UnregisterShortcut`, `MoveWindow`, `MoveWindowConstrained`, `TrayIconAt`, `SetAutostart`, `OpenedURLs`, `OnOpenURLs`, `RegisterScheme`, `CheckUpdate` and `RestoreUpdate`.
- `gouri build` writes the kind of installer into the program of each package, as the bundler of Tauri does. `getBundleType` then answers `nsis`, `msi`, `deb`, `rpm`, `appimage` or `app`, and an update takes the entry for that kind (such as `windows-x86_64-nsis`) before the one for the platform, with `tauriplugin.Updater()` and with `pkg/plugin/updater`. Before, an application that came from one kind of installer could get the other kind as its update. The program that is not in a package stays as it was.
- SQLite databases without a driver, with `tauriplugin.SQL()`: it uses the SQLite of the system, or one that comes with the application (`tauriplugin.SQLLibrary`). Pages use `@tauri-apps/plugin-sql`, Go code uses `tauriplugin.OpenSQL`. A database of a Tauri application goes on with the migrations that it has.
- Images on the clipboard, with `tauriplugin.ClipboardManager()`. On Linux it needs no `xclip` or `wl-copy`.
- A page can use a file that the person chose in a dialog or dropped on a window, with `tauriplugin.FS()`, as in Tauri. `watch` tells it about changes with the events of Tauri.
- `pkg/plugin/global_shortcut` works on Linux with an X server. Before, it needed a hook of the application there.
- `gouri migrate` adds these plugins when it finds them in `Cargo.toml`, and sql of `pkg/plugin` for MySQL and PostgreSQL. It names what has to be written by hand and the plugins that Gouri does not have.
- `pkg/plugin/websocket`, a client that is compatible with tauri-plugin-websocket, and `pkg/plugin/cli`, `getMatches` as in tauri-plugin-cli.
- `unregister` of `pkg/plugin/deep_link`; `create`, `truncate`, `size` and `readTextFileLines` of `pkg/plugin/fs`.
- `gourirt.WithDataDirectory` sets the directory in which the pages of an application keep cookies and `localStorage`, on Windows and Linux. Two copies of a program with a directory each no longer share them.
- `gourirt.WindowEval` gives a plugin its way to the page.
- `app.security.dangerousDisableAssetCspModification`, for pages with `app.useTauriOrigin`. With `false`, the policy of a page names its scripts by their hashes and its `<style>` elements by a nonce, as in Tauri, so a page with a script in its HTML works with a strict policy. An application without the setting keeps its policy as it is written.

### Changed
- `gouri migrate` sets `app.security.dangerousDisableAssetCspModification` to the value that it has in Tauri, for an application with a policy.
- `gouri migrate` sets `app.useTauriOrigin`, so the pages of a migrated application keep the address that they have in Tauri, and with it what they stored in `localStorage` and IndexedDB. A project that was migrated before stays as it is.

### Fixed
- `gouri migrate` no longer says that `app.security.assetProtocol` was not migrated: it is.
- A command that needs the main thread no longer waits forever when the event loop has ended.
- **Autostart, updates and deep links on some Macs.** On a Mac where a library of the system changes the environment before the program starts, Go does not find its own program: `os.Executable` fails with "cannot find executable path". `pkg/plugin/autostart` and `pkg/plugin/deep_link` then answered with that error, `pkg/plugin/updater` did not know which application to replace, and `core.ResolveFramework` did not look into the bundle. They ask macOS now. It was seen on macOS 15 with an Intel processor.

## [v0.6.1] - 2026-12-26

The library is the same as in v0.6.0. Only the `gouri` command changed.

### How to update
Install the new `gouri` command. An application made with v0.6.0 needs no change, and its `go.mod` can stay as it is. If your application uses an older version, follow the steps of v0.6.0 below as well.

What older versions left in the cache goes by itself when it was not used for five days. `go clean -cache` empties the whole cache at once; the next build of each project then takes longer.

### Changed
- **The build cache of Go stays small.** Go keeps every compiled package for five days, without a limit for the size, and the compiled package of an application contains its pages. So every saved page left another copy of the whole frontend in the cache: ten changes to a frontend of 20 MB added 193 MB, and now nothing. `gouri dev` and `gouri build` remove the copy that a new build replaces. They touch only packages of the application's own module.
- **`gouri dev` builds with `-trimpath`, as `gouri build` does.** What it compiles now also serves `gouri build` and other folders with the same project, such as git worktrees. The first `gouri build` after `gouri dev` took 5.8 s and 270 MB in the example application, now 0.6 s and nothing. In a panic of a development build, the files are named by package instead of by folder. If your debugger needs the folders, run `GOFLAGS=-trimpath=false gouri dev`.

## [v0.6.0] - 2026-12-26

The window code is new. macOS, Windows and Linux now run on a Go translation of tao, wry, muda, tray-icon and the runtime of Tauri 2.12, which is compared with a real Tauri application in CI. The interfaces of `pkg/core` and the options of `pkg/runtime` stay as they are. A few applications have to change something, see *Changed*.

### How to update
1. Install the new `gouri` command.
2. In the folder of your project that contains `go.mod`, run `go get github.com/choism4/gouri@v0.6.0` and `go mod tidy`: the library now also needs `golang.org/x/net`. If the project has a Go `vendor` folder, run `go mod vendor` as well.
3. Make the changes described below, build again, and try your application on every system you publish it for.

There is no switch back to the old window code. If something does not work, stay at v0.5.0 and open an issue.

### Security
- A malformed redirect during an update check or download no longer exposes the redirect URL’s user name and password in the error message.
- With Tauri capabilities, `shell:default` now restricts `open` to HTTP(S), `tel:` and `mailto:` links and known programs given by `with` or `openWith`, unless the app also enables `file:` URLs.
- On macOS, WebKit asks for permission to use the camera or microphone when the application has supplied no decision.
- **Headers and passwords stay at their server after a redirect (`pkg/plugin/http`, `pkg/plugin/upload`, `pkg/plugin/updater`).** When a server answered with a redirect to another one, `Authorization`, `Cookie`, `Cookie2`, `Proxy-Authorization` and `WWW-Authenticate` of the caller went there too. They are now sent only to the server they were meant for. Other headers still follow, as in Tauri, also one that carries a secret under a name of its own, such as `X-Api-Key`. Error texts no longer contain the user name and password of an address. *What to do:* update. If you use one of these plugins with such headers against servers that redirect elsewhere, consider the credentials known to the other server.

### Added
- `useTauriOrigin` and the transport of `@tauri-apps/api` work on all three systems.
- `WithMainThreadCommands` names commands that must run on the main thread, one after the other. All other commands run beside it, as before.
- On Windows and Linux, `NavigationRequest`, `OnPageLoad`, `OnDownload` and `OnWebContentProcessTerminate` have the same details as on macOS as far as the web view knows them.

### Changed
- **The program is larger.** The example application `smoke-app` grows from about 10 MB to about 20 MB on each system (built with `-trimpath -ldflags="-s -w"`).
- **One application in a process.** A second `NewApp` returns `ErrPortOwnerExists`, also after the first application has ended. Tests that make several applications need a process for each.
- **The page.** `window.__GOURI__` and `window.__TAURI_INTERNALS__` stay; `webkit.messageHandlers.gouri` is gone. Commands of Gouri's plugins keep their arguments and answers over `window.__GOURI__` and Gouri's own JavaScript package. Over `window.__TAURI_INTERNALS__`, the commands of Tauri's core (`plugin:window|…`, `plugin:menu|…` and so on) now take and return exactly what they do in Tauri, as `@tauri-apps/api` expects: `set_size` takes `{ value: { Logical: … } }`, and `create` takes `{ options: … }` and returns nothing. With `withGlobalTauri`, `window.__TAURI__` is Tauri's own script, with `image` and `mocks`; the plugins are still there. `convertFileSrc` returns `asset://localhost/…` on Linux.
- **Windows.**
  - `WithDirectComposition` is refused by `NewApp` with `ErrPortUnavailable`. The web view is hosted in a window, as in Tauri.
  - Removed from `pkg/runtime/windows`: `AddMenuCommandHandler`, `AddWindowCreatedHandler`, `AddWindowDestroyedHandler`, `SetWindowMenuBar`, `AttachedMenuBar`, `SetWindowAccelerators`, `WindowAcceleratorCount`, `NormalizeMenuRole`, `CoreMenuLabel` and `EditRoleShortcut` with their types: use `core.App.SetMenu` or `pkg/plugin/menu`. `RunOnWindowThread`: use `DispatchMainSync`. `WindowHWNDs` and `ErrNotGouriWindow`: use `Windows` and `WindowHWND`. `ComputeChromeStyle` and the other functions about window styles, and `WM_COMMAND`: no replacement.
- **macOS.** `pkg/runtime/darwin/objc` is gone; use `github.com/ebitengine/purego/objc`. A link with `download` goes to `OnDownload` without asking `OnNavigation`. The answer of `OnReopen` has no effect. `gouri://open-urls` reaches the page a moment after the system has called the application.
- **Linux.** WebKitGTK 4.1 is needed; 4.0 is no longer used.
- When a page asks for an exit code other than zero (`plugin:process|exit`), `Run` ends the process with it after the cleanup. Deferred functions of `main` do not run then. With the code zero `Run` returns, where v0.5.0 ended the process at once: what follows `Run` in `main` now runs.
- **A function in front of the router.** The handler of `WithRouter`, `WithDirectIPCHandler` or `WithRawIPCHandler` still gets every command of a page first, may refuse it and may change its arguments. It sees the result of the router, as before. For a page that uses `@tauri-apps/api`, the runtime carries out the commands of Tauri's core in place of the plugins of `pkg/plugin`, with Tauri's arguments and results. A handler that the application binds to such a name itself stays. `docs/security-model.md` has the details.
- **Arguments with one name twice.** A command of Tauri's core with `{"label":"a","Label":"b"}`, or with `Label` alone, is refused, because Go and Tauri would read different values. The data of an event can have any names.
- **Events for another window.** As in Tauri, a page that listens with `listen` of `@tauri-apps/api` can name another window or `Any` as the target, and then hears events that `EmitTo` sends there. In v0.5.0 it heard nothing of them. Only `plugin:event|listen` in the policy keeps a page from it, not a function in front of the router. Do not send secrets with `EmitTo` to an application with pages that you do not trust.
- **Before `Run`.** What a goroutine other than the main one asks for before `Run`, such as `CreateWindow` or `DispatchMainSync`, waits for `Run`. So a test that never calls `Run` hangs there, where v0.5.0 on Linux made the window. `Run` itself has to be on the main goroutine on every system.
- **Labels of windows.** A label has letters, digits and `-`, `/`, `:` and `_`, as in Tauri. `CreateWindow` and `Configure` refuse any other, for example `settings.main` or `my window`.
- **`Configure` comes first.** Questions about monitors, the pointer, menus and trays make the native application. `Configure` can no longer change the identifier, the version, the security settings or the plugins after one of them, and says so.
- Windows and Linux: a window is in the middle of the screen only with `Center`. v0.5.0 put every window there.
- `SchemeTask.Raw` returns 0 on macOS and Linux. The runtime keeps the task of the system to itself.
- If `OnDownload` panics, the download is refused on macOS too, as on Windows and Linux.
- macOS: the size of a window with a title bar counts the bar, as in Tauri. With a height of 640 the page has 612. A window whose size `window_state` saved with v0.5.0 therefore comes back shorter by the title bar, once.
- `core.DefaultMenu` is the default menu of Tauri on macOS, with File, View and Help. An application without a menu of its own gets it, on macOS and nowhere else.
- The label of a window is free again when the event loop has handled its end. `CreateWindow` waits for that, except on the main thread, where it returns an error.
- A refused download is also reported as finished, without success, on Windows and Linux.
- `SetMinSize` enlarges a window that is smaller.

### Fixed
- Listing windows during a close no longer calls `OnDestroyed` twice for the same window.
- When `CreateWindow` builds the application during `Configure`, the first window takes its title and global API setting from the same configuration.
- Closing the last window from Go and the desktop at the same time no longer leaves the application running.
- Calls on a closed window no longer affect a new window with the same label.
- After navigation, listeners from the previous page can no longer keep the window open.
- A JavaScript close listener now receives `{"blocked":true}` when the application refuses to close the window.
- With `useTauriOrigin`, a file provider for another scheme serves that scheme and leaves the application's own pages at `tauri://`.
- A router passed to `WithAssetProvider` uses the application's content security policy for HTML unless the response already has one.
- Bundled files under `/asset/` take precedence over files of the same name in a local file root.
- On Windows, windows created at run time with `UseHTTPSScheme` can read allowed files through the asset protocol over HTTPS.
- A debounced watch now waits for each file to settle independently, so a busy file no longer delays unrelated changes.
- `protocol.ServeLocalFileRange` accepts relative file paths again.
- On macOS, a scheme handler now receives `StopURLSchemeTask` when WebKit cancels a pending request while the window is open.
- On macOS, `CreateWindow` returns an error naming the scheme if WebKit refuses an Objective-C scheme handler.
- The updater respects `WithVersionComparator` even when `allowDowngrades` is set.
- The updater orders numeric prerelease identifiers before alphanumeric ones and compares large numbers without truncation.
- Closing an update during download now discards its temporary file even if another update reuses its resource ID.
- When a Linux manifest lists both AppImage and Debian updates and no RPM, apps outside an AppImage now select the Debian package by default.
- Generated MSI installers now relaunch the app with its arguments after an update unless the caller sets `restartAfterInstall: false`.
- On macOS, migrated apps decide when to restart after an update, so in an existing generated `main.go` change `updater.NewBundleInstaller(bundlePath, true)` to `updater.NewBundleInstaller(bundlePath, false)`.
- On Windows, predefined items in `pkg/plugin/menu` send clicks to the Go handler again, so the application can ask about unsaved work before quitting.
- A page can use IDs beginning with `gouri-menu-` without losing clicks or running an unrelated Go command.
- Reinstalling a Go menu restores it after a page replaces it, and Windows shortcuts follow the current menu.
- On macOS, replacing the menu with `core.App.SetMenu` releases the application’s copy of the previous menu, and items a page keeps still send clicks to Go.
- A tray icon receives each menu click once and stops receiving clicks when the menu is detached or the icon is removed.
- On macOS, an unsupported shortcut such as `MediaPlayPause` is omitted and the rest of the menu still works.
- On Linux, Gouri’s All Files filter once again includes extensionless files for both `*` and `*.*`.
- On Linux, the file picker skips names with invalid UTF-8 so JavaScript never receives a different path in their place.
- `relaunch()` from `@tauri-apps/plugin-process` now reaches the process plugin through `plugin:process|restart`.
- The open and save dialogs now read the options sent by `@tauri-apps/plugin-dialog`.
- Saving a maximized or minimized window preserves its previously saved size and position.
- Windows uses the configured fixed WebView2 runtime even without `WebView2Loader.dll`.
- On Windows, `Quit` releases the remaining native windows before `Run` returns.
- On Windows, `OnNavigation` again reports a link that opens a new window as `NavigationLinkClicked`.
- On Linux, closing a webview releases its download handlers even when other views share its context.
- On Linux, redraws reach the waiting event loop without waiting for keyboard or pointer input.
- Linux windows report scale changes to `WithOnWindowDPIChanged` and `tauri://scale-change`.
- Linux sets the GLib program and application names from the configured identifier and product name before GTK starts.
- A webview command queued during a move follows the webview to its new window.
- Closing a webview clears its page and navigation state so a replacement with the same label starts fresh.
- Gouri page listeners again receive `true` for `tauri://focus` and `false` for `tauri://blur`.
- `WithDevMode(true)` enables the web inspector even in a production build, which still ignores development URLs.
- Servers listed in `WithLocalOrigins` can use commands granted by local capabilities.
- After a reload, the first command can no longer pick up the previous page’s answer.
- `window.__GOURI__.invoke` delivers large and binary replies when the page’s content security policy blocks the fetch, without running the command twice.
- A capability with `"*"` in `AllowedOrigins` no longer prevents the application from starting.
- With `useTauriOrigin`, `LoadHTML` installs the bridge for local capabilities when the document starts at `about:blank`.
- Preflight responses for direct commands and stored replies now allow the `Gouri-Document` header.
- When a page blocks fetch, `window.__GOURI__.invoke` sends the exact bytes of a `DataView` or typed array.
- On macOS, `plugin:app|fetch_data_store_identifiers` reports an error when WebKit lacks the required methods instead of waiting forever.
- Linux: when `LoadHTML` was called again before the first document was there, the second one could be taken for a page of somebody else, and its commands were refused.

## [v0.5.0] - 2026-12-24

Applications have to change something for this version. Read *Security* and *Changed* before you update.

### How to update
A new `gouri` command alone does not update your application: `go.mod` of your project names the version of the library, and `gouri init` and `gouri migrate` wrote an old one there. Wherever *Security* says "update", do this:
1. Install the new `gouri` command.
2. In the folder of your project that contains `go.mod`, run `go get github.com/choism4/gouri@v0.5.0`. If a `replace` line in `go.mod` or `go.work` names an older Gouri, remove or raise it. If the project has a Go `vendor` folder, run `go mod vendor` as well.
3. Make the changes described below, build again, and publish the new program.
4. Check the finished program with `go version -m <program>`: the line with `github.com/choism4/gouri` must show v0.5.0 or later. On macOS the program is in `<name>.app/Contents/MacOS/`.

`gouri build` and `gouri dev` print a warning when the application still contains an older version.

### Security
- **Projects made with `gouri init` or `gouri migrate` in any version up to v0.4.1 must be updated now.** The `main.go` written by these versions, by `gouri init` since v0.1.1, let pages read files in the home and temporary folders, and not only the application's own pages: pages of other sites shown in a window or a frame could read them too, and the answers of binary handlers. On Linux, such a page could in some cases be taken for the application's own even when a policy was installed. *What to do:* update as described above and publish your application again; this stops the access from other sites. Then remove `protocol.WithLocalFileRoot(...)` for the home and temporary folders from your `main.go` all the same, and allow only the folders your page needs. New projects no longer contain these lines.
- **Pages of other servers could be taken for the application's own (`pkg/ipc`, `pkg/runtime`).** The check was too generous, and every server on `localhost` was trusted, also in finished programs. A page of another site that a window opened could then call the commands of the application and its plugins. Affected are all versions up to v0.4.1, in particular applications whose windows can open pages of other sites or whose policy lists an address with `:*` as the port. Only the application's `gouri://` pages, documents it loads with `LoadHTML` and, during development, the exact `devUrl` are its own. *What to do:* update, and remove `http://localhost:*` and `http://127.0.0.1:*` from your own `AllowedOrigins`. If your application serves its interface from its own HTTP server, add `gourirt.WithLocalOrigins("http://127.0.0.1:<port>")`.
- **Without a capability file, every core and plugin command was allowed.** This was so in all versions up to v0.4.1. Such an application now refuses these commands, as Tauri does; commands it registered itself keep working from its own pages. A program without a policy also answered pages of other sites. *What to do:* update, add `capabilities/default.json` and load it with `ipc.LoadCapabilities`. The error message and the log line contain the file and the permission that is missing. `ipc.AllowAll()` switches the checks off on purpose.
- **Capability files were not read the way Tauri reads them.** Files in subfolders and `.json5` files were left out, `app.security.capabilities` and capabilities written in `tauri.conf.json` had no effect, an empty `platforms` list counted as active, and a denied command was denied only in the windows of that file. Migrated applications could therefore allow more than the original, or refuse what it allowed. In v0.4.0 and v0.4.1 a `deny-` permission even allowed its command. Versions before v0.4.0 did not read capability files at all, and `gouri migrate` of all versions up to v0.4.1 did not install a policy. *What to do:* update, then change `main.go`. Running `gouri migrate` again is not enough: it copies the capability files, but an existing `main.go` and `go.mod` stay as they are. There are two ways:
  - Move your `main.go` away, run `gouri migrate` again to get a new one, and bring your own changes back.
  - Or change `main.go` by hand: embed the `capabilities` folder, load it with `ipc.LoadCapabilities`, pass the result to `gourirt.WithIPCPolicy`, and remove `protocol.WithLocalFileRoot(...)` for the home and temporary folders.

  `gouri migrate` writes `backend_migrated.go` again each time, so save your work first if you have changed that file. Then check the windows of your application.
- **Pages with file permissions could leave the granted folder.** In all versions up to v0.4.1, such a page could sometimes read or change files outside the granted folder. In builds of `main` after v0.4.1 this also concerned files covered by a deny rule. If you set a policy only on the runtime, plugins now receive its file rules too. *What to do:* update, then review the file permissions in your capability files. `protocol.WithLocalFileRoot` controls files displayed by address, the `fs` rules control file commands; check both.
  - To create, check or list the app data folder itself, grant `$APPDATA` as well as `$APPDATA/**`. The latter grants only the contents. A deny rule ending in `/**` still includes the folder itself.
  - Linux allow rules distinguish upper and lower case, unlike Tauri. Use `*.[jJ][pP][gG]` for every spelling of the JPG extension. Deny rules match both cases of ASCII letters on all three desktop systems. On macOS and Windows, allow rules do too.
  - Removing or renaming a link acts on the link itself. Renaming also requires permission for the target. Directory listings and `lstat` identify links. Use `stat` for target details. Windows junctions follow the same rules. Scoped opener commands receive the resolved path.
  - On Windows, a mapped drive and its network path refer to the same location for allow and deny rules. If the top folder of a mapped drive or share may not be opened, access to folders below it is refused. Windows refuses device prefixes, stream names and names ending in dots or spaces. Avoid reserved device names even with extensions. Test mapped drives, mounted volumes and OneDrive with your deployment before rolling out.
  - If a folder changes during a command, refresh the listing before retrying. On Windows a short interval remains between checking both folders and moving a file between them. On local NTFS this matters if another program running as the same user changes a folder during that interval. Network shares may behave differently.
- **Commands are accepted only from the script Gouri injects.** Other requests to the command addresses, for example from a frame or a link, could run a command. This concerns builds of `main` after v0.4.1; no release has these addresses. The script now sends a random key, new at every start, as in Tauri; requests need the method POST and are judged by the page that sends them, and arguments in the address are ignored. *What to do:* if your page contains its own copy of the bridge script, remove it and use `window.__GOURI__` or `@tauri-apps/api`. The error message says so.
- **Binary handlers, local files and events are for the application's own pages.** In all versions up to v0.4.1 pages of other sites could get them. Pages of other sites, also those a capability allows, no longer get `/binary/` addresses and files of `WithLocalFileRoot`; give them a command instead. They receive events only with `core:event:allow-listen`. Bundled files can still be shown by other pages, but not read. A binary handler must only read, see `docs/security-model.md`.
- **Two policies are now both applied, with the limits of both.** This concerns builds of `main` after v0.4.1. With one policy on the runtime and one on the router, the file and address limits of one of them could be lost, also for nested routers. Paths and addresses that only one of them allows are refused now; `$HOME/**` in one and `$HOME/a` in the other allow nothing. *What to do:* install one policy, or write the same entries in both.

### Added
- `ipc.LoadCapabilities`, `ipc.AllowAll`, `runtime.WithLocalOrigins` and `runtime.IsDevelopment`.
- `app.security.capabilities` and `app.security.declaredCommands` in `gouri.conf.json`. When the second is set, the application's own commands need a permission too; `gouri migrate` fills it from `AppManifest::commands`.
- `gouri init` writes `capabilities/default.json`, and `gouri dev` restarts when a capability file changes.
- `gouri build` and `gouri dev` warn when the finished program contains a Gouri library before v0.5.0. Local copies, forks and newer versions cause no warning.

### Changed
- `gouri build` marks its programs as production builds. They ignore `GOURI_DEV` and `GOURI_DEV_URL` and never open the `devUrl`; `WithDevMode` still switches on the developer tools. A log line says what was ignored.
- When only the runtime or only the router has a policy, it decides for all calls. When both have one, both must allow, as before.

- An application stops at the start, with an error that says what to do, where it used to continue:
  - a misspelt permission of `core`, or an unknown name in `platforms`;
  - a `deny` for something Gouri does not have. This includes Tauri plugins without a counterpart, such as `single-instance` and `localhost`, and your own plugin. Remove the entry. An unknown `allow` permission of a plugin is a warning in the log;
  - a capability file that cannot be read, also in a subfolder, and a linked folder or a broken link below `capabilities`;
  - a list in `app.security.capabilities` together with a policy that `ipc.LoadCapabilities` did not make.
- What counts as an own page is narrower:
  - `about:blank`, also in a frame, is refused. A document loaded with `LoadHTML` counts, but only in the main frame; with a base address it counts as a page of that address. To load modules, files or binary answers it needs the base address `gouri://localhost/`.
  - Pages of a custom protocol need `gourirt.WithLocalOrigins("myapp://localhost")`.
  - `http://gouri.localhost` counts on Windows only, and `ipc.DefaultLocalOrigins` has fewer entries.
  - An address pattern that is not an address, such as `localhost*`, matches nothing.
- A policy set only on the runtime now also limits the files and addresses of the plugins.
- Go code that calls the router with `ipc.WithNativeWindowLabel` and no origin is refused; add `ipc.WithOrigin(ctx, "gouri://localhost")`. Tests that send plugin commands without a policy need `r.SetPolicy(ipc.AllowAll())`.
- A Content-Security-Policy that blocks direct requests no longer breaks large and binary answers; they arrive as messages, which is slower. Keep `gouri:` in `connect-src`.

### Fixed
- **A command could run twice when the page gave up its request.** If a page stopped its own requests, for example with `window.stop()`, at the moment a command finished, the call was sent again as a message and ran again. It now receives the first answer. Two exceptions remain: a message that arrives more than half a second after the command finished can still run it again, and when more than 64 MiB of such answers are waiting, the page gets an error that says that the command ran. This concerns builds of `main` after v0.4.1.
- **Windows: a page could start without the bridge (`pkg/runtime/windows`).** The first page was loaded before WebView2 had registered the start scripts. When `LoadHTML` was called twice in a row, the second document sometimes ran without them and could not call the application. The window now waits for the scripts, as wry does.
- `gouri migrate` listed an existing `go.mod` and `main.go` as if it had written them. It now says that they were kept, and what to do; the JSON report has `filesKept`.
- **macOS: clicking a tray or app menu item after the menu changed could crash (`pkg/plugin/menu`).** Every `append`/`insert`/`remove`/`popup`/`NativeHandle` rebuilt a new `NSMenu` and released the old one together with its click target, while `NSStatusItem`, `NSApp.mainMenu` and open popups kept the old menu whose items' weak target now pointed at freed memory. Menus are now rebuilt in place on one stable `NSMenu`/target, and `Destroy` detaches items before releasing the target.
- **macOS: menu item updates raced with menu rebuilds (`pkg/plugin/menu`).** `setText`/`setEnabled`/`setChecked` read the native item maps off the main thread while a rebuild replaced them, which crashed under concurrent use; the lookup now runs on the main thread.
- **Menu: popping up a `Submenu` detached its items from the installed menu (`pkg/plugin/menu`).** Later `setText`/`setEnabled`/`setChecked` calls on those items silently stopped updating the native menu.
- **macOS: `menu.popup(at)` used screen coordinates (`pkg/plugin/menu`).** The position is now relative to the window content area like Tauri/muda, accepts `Logical`/`Physical` positions, and converts physical pixels with the window scale factor.
- **macOS: tray icons with a menu never emitted `Click` events and ignored `showMenuOnLeftClick: false` (`pkg/plugin/tray`).** The menu was installed permanently on the `NSStatusItem`, so AppKit consumed every click. The menu is now attached only for the click that opens it (as tray-icon does), right click and Control-click always open it, and left click honours `showMenuOnLeftClick` (option and the new `plugin:tray|set_show_menu_on_left_click` command).
- **Tray `Click` events now carry `position` and `rect`** (physical pixels, top-left origin) like Tauri's `TrayIconEvent`, and macOS tray icons keep their aspect ratio (max height 22pt) instead of being squashed to 18x18.
- **macOS: global shortcuts already owned by another app registered "successfully" but never fired (`pkg/plugin/global_shortcut`).** `RegisterEventHotKey` is now called with `kEventHotKeyExclusive` like global-hotkey, and the conflict surfaces as an error wrapping `ErrShortcutAlreadyRegistered`.
- **macOS: global shortcut `Pressed`/`Released` events could arrive out of order or duplicated (`pkg/plugin/global_shortcut`).** Each Carbon event started its own goroutine; events are now delivered in order on one goroutine, repeated presses without a release are dropped, and events that are not Gouri's are passed on with `eventNotHandledErr`.

## [v0.4.1] - 2026-12-08

### Fixed
- **macOS: in-page drag crashed the app (`pkg/runtime/darwin`).** `GouriWKWebView` drag-and-drop overrides forwarded non-file drags (e.g. HTML5 drag of a kanban card) with `purego/objc.SendSuper`, which derives the superclass from the receiver's dynamic class. Cocoa isa-swizzles live web views into runtime subclasses, so the lookup re-entered the override and recursed until the stack overflowed (`SIGSEGV`). Overrides now call `objc_msgSendSuper` with the defining class's superclass (`WKWebView`) through the new `objc.SendSuperUintptrWithID` / `objc.SendSuperBoolWithID` helpers, covered by a dynamic-subclass regression test.
- `gouri version` now reports the current release; the CLI version constant had stayed at `v0.2.0` since v0.2.0.

## [v0.4.0] - 2026-12-08

### Added
- **Per-window and per-origin IPC capabilities (`DisableIPC` + `IPCPolicy`):** IPC isolation enforced at both bridge injection and the native message handlers on all 3 OSes, with window-label, origin/URL pattern, and command allow/deny rules.
- **3-OS WebView hooks:** `OnNavigation` (main-frame and new-window policy), per-window `UserAgent`, `OnPageLoad` (`Started`/`Finished`/`Failed`), and `OnDownload` (`DownloadRequested` with destination override or cancel, `DownloadFinished`).
- **Automatic CSP header delivery** on HTML asset responses from `cfg.App.Security.CSP`, including custom asset providers.
- **`plugin:opener`** (`open_url`, `open_path`, `reveal_item_in_dir`) on all 3 OSes, with JS/TS compat and `gouri migrate` aliasing.
- **Cross-window `event.emit()` / `emitTo()`** routed through Go `plugin:event` IPC, synchronous `onCloseRequested` `preventDefault()`, and the `tauri://destroyed` lifecycle event.
- **Declarative `WindowOptions` and native controls:** `decorations`, `alwaysOnTop`, `skipTaskbar`, `shadow`, `maximizable`, `minimizable`, `center`, `theme`, `trafficLightPosition`, `vibrancy`, `MenuItem.Checked`, `OnWebContentProcessTerminate`, `SetOnWindowFocusChanged`, `RaiseFileDescriptorLimit`, and `single_instance.RegisterAndAcquire`.
- Public `updater.Plugin.AddPending` / `RegisterPending`.
- Built-in `plugin:log`, native macOS `webview.setZoom`, and `Router.SetFallback`.
- Raw binary IPC bodies and request headers, a `dpi` compat subpath, and extended `fs`/`path`/`clipboard`/`dialog`/`notification` parity.

### Changed
- `plugin:shell|open` and `plugin:opener` restrict URLs to `http://`, `https://`, and `mailto:` by default.
- The production entry URL defaults to `gouri://localhost/` with SPA route fallback.
- Real `CGO_ENABLED=0` `clipboard`, `shell`, and `notification` implementations on Windows and Linux replace the remaining `ERR_UNSUPPORTED` stubs.

### Fixed
- `plugin-updater.js` no longer swallows errors silently.
- `gouri migrate` no longer flags `tauri-build` as a native-engine dependency.
- macOS: binary IPC decoding, raw body encoding, and headers are wired in the default internals script.

## [v0.3.0] - 2026-12-08

### Added
- **3-OS runtime parity:** `WithOnWindowCloseRequested`, `WithOnExitRequested`, `WithOnReopen`, `WithOnOpenURLs`, a multi-window registry (`NewWindow`/`Windows`/`GetWindow`), native file drag-and-drop (`tauri://drag-*`), extended `plugin:window|*` methods, and `tauri://focus`/`blur`/`resize`/`move` events on macOS, Windows, and Linux.
- **Built-in Zero-Cgo plugins:** `tray`, `menu`, `global_shortcut`, `autostart`, `window_state`, `deep_link`, `os`, `notification`, `single_instance`, `sql` (`database/sql` bridge), `fs` (`copyFile` and scoped `watch`/`watchImmediate`/`unwatch`), and `pkg/ipc.Channel` streaming.
- **`pkg/plugin/updater`:** Pure Go BLAKE2b-512 + Minisign Ed25519 signature verification with atomic macOS `.app` bundle swap, rollback, and relaunch.
- **`gouri build` release packaging:** `bundle.resources`, `bundle.macOS.infoPlist`, `bundle.macOS.frameworks` (versioned `.dylib` symlinks preserved), Hardened Runtime signing (`--sign-identity`, `--entitlements`, `--hardened-runtime`), `--dmg`, and `--notarize`.
- `gouri migrate` imports `resources`, `frameworks`, `signingIdentity`, `entitlements`, `CFBundleURLTypes`, and updater `pubkey`/`endpoints` from `tauri.conf.json`.
- macOS `SetActivationPolicy`, `SetTrafficLightPosition`, and `plugin:window|set_theme`.
- GitHub Pages landing site and social preview.

### Fixed
- macOS: the main OS thread is locked in package `init()` to prevent a dispatch deadlock before `Run()`.

## [v0.2.0] - 2026-12-07

### Added
- **Zero-Cgo Windows `WebView2` backend (`pkg/runtime/windows`):** Pure-Go Win32 + `WebView2` COM runtime using `syscall.SyscallN` vtable bindings (`ICoreWebView2Environment`, `ICoreWebView2EnvironmentOptions4`, `ICoreWebView2CustomSchemeRegistration`, `ICoreWebView2Controller`, `ICoreWebView2`, `WebResourceRequested`, `WebMessageReceived`, `NavigationCompleted`) with both `WebView2Loader.dll` and direct Evergreen `EmbeddedBrowserWebView.dll` discovery, native Win32 file/message dialogs (`pkg/plugin/dialog_windows.go`), and `gouri://` custom scheme + HTTP `206 Partial Content` Range streaming. Real-hardware verified on Windows `amd64` with Microsoft Edge WebView2 `158.0.4370.61` (`smoke-app.exe --smoke-test` and `gouri.exe dev --smoke-test` in `0.80 s`).
- **Zero-Cgo Linux `WebKitGTK` backend (`pkg/runtime/linux`):** Pure-Go `GTK3` + `WebKitGTK` (`4.1` with `4.0` fallback) runtime loaded dynamically via `ebitengine/purego` (no gcc, no Cgo, no `pkg-config` at build time), native GTK3 file/alert dialogs (`pkg/plugin/dialog_linux.go`), and `gouri://` URI scheme + HTTP `206` Range streaming. Real-hardware verified on Ubuntu `arm64` with WebKitGTK `4.1` and `xvfb-run`.
- **Cross-platform runtime factory & CLI scaffolds:** Platform-neutral `pkg/runtime.NewApp(...)` factory across macOS, Windows, and Linux; unified `gouri init`, `gouri build` (`.app` on macOS, `.exe` + DLL bundling on Windows, ELF + `.desktop` + `.so` bundling on Linux), `gouri dev --smoke-test`, and `gouri migrate` scaffolds.
- **Reproducible benchmarks, 3-OS CI & distribution:** Self-contained `<10 s` benchmark script (`benchmarks/repro/bench.sh`), 3-OS GitHub Actions CI (`macos-latest`, `ubuntu-latest`, `windows-latest`), Homebrew tap (`brew install choism4/tap/gouri`), and POSIX `scripts/install.sh` supporting prebuilt `darwin/arm64`, `linux/amd64`, and `linux/arm64` binaries.

## [0.1.1] - 2026-12-07

### Added
- MIT `LICENSE` and `CHANGELOG.md`.
- Built-in `gouri skill install` and `gouri skill print` commands embedding the `tauri-to-gouri` migration skill directly in the CLI binary.
- Real `WKWebView` end-to-end regression suite (`pkg/runtime/darwin/e2etest`) covering 100-way IPC concurrency, `NaN`/Unicode/`null` edge cases, 4 MiB `gouri://` binary streaming, HTTP `206` Range media playback, path traversal blocking, multi-window `EmitTo`, and built-in plugins.
- Built-in `plugin:fs` (`mkdir`, `remove`, `readDir`), `plugin:path`, and `plugin:window` commands.

### Changed
- `gouri migrate ./your-tauri-app` now defaults to `package main` in `gouri-backend/` with a bootable `main.go` and clear skill guidance.
- Refined `README.md` around Gouri's standalone Pure Go desktop runtime identity.

### Fixed
- `gouri init` now wires local file roots, window controller, default macOS menu bar, and repo paths cleanly outside the repo tree.
- `gouri build` now handles clean freshly initialized modules without an existing `go.sum`.
- Fixed callback ID collisions in `@gouri-apps/tauri-compat/core.js` and `undefined`-vs-`null` IPC normalization.

## [0.1.0] - 2026-12-07

### Added
- Initial public release of Gouri: Pure Go (`CGO_ENABLED=0`, `ebitengine/purego`) macOS `AppKit` + `WKWebView` desktop runtime.
- `gouri://` custom scheme protocol with RFC 7233 HTTP `206 Partial Content` Range streaming, `HEAD`, CORS, and `ArrayBuffer` binary fast-path.
- `gouri init`, `gouri dev --smoke-test`, `gouri build` (`.app` bundling with `.icns` and symlink-preserving `Contents/Frameworks/*.dylib`), and `gouri migrate`.
- `@gouri-apps/api` and `@gouri-apps/tauri-compat` zero-rewrite frontend shims.
