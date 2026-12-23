# Moving the public API to the port

This is a migration plan. No public call changes in this pull request. The endpoint is one
`internal/port/tauri.App` on `tauriruntimewry` per running application. Its manager owns
the window and webview registries. Its runtime owns the event loop, native windows and
thread-affine objects. Leave the existing native backends unchanged until step 14. Keep
[PR 199](https://github.com/choism4/gouri/pull/199) unmerged as comparison evidence.
Drop the proposed Windows event loop swap. Neither platform needs an intermediate
runtime replacement inside its current backend.

Keep [the public interfaces](../pkg/core/interfaces.go) byte-for-byte intact, including
`interfaces.sha256`. Keep the public constructors and optional interface assertions working.
Place the conversion code in a private adapter outside `internal/port`. The public factory
and platform constructors may import that adapter. It accepts narrow callbacks for routing,
assets and plugins so it never imports a platform constructor or a package that imports one.
The port has no dependencies on the public facade. See [the runtime contract](ARCHITECTURE.md).

## Ownership and selection

Build the same application twice. Initially the ordinary build selects the current backend
and `-tags gouri_port` selects the adapter at every public entry point. This includes
`pkg/runtime.NewApp` and the direct `NewApp` constructors of `darwin`, `windows` and
`linux`. Android also matches the Linux build constraint and must take the tagged path.
Run the two executables separately with isolated profiles and identical inputs.

All tagged constructors reserve the same process owner in `internal/desktopadapter`.
A second or reentrant attempt returns `runtime.ErrPortOwnerExists`. A failed attempt
releases its reservation. Successful construction owns the process for its lifetime.
Until the adapter is connected, each entry point returns a nil app and
`runtime.ErrPortUnavailable`. Callers can check both errors with `errors.Is`.
A missing platform hook names the missing operation. Never start a second backend
as recovery.

Collect options and validated configuration before building. On the owning OS thread,
materialize the app once at first CreateWindow or Run, whichever comes first. A pre-Run
window must already support setters and return creation errors. Preserve the existing
rule that Run creates the configured windows in order only when none were created. Disable
automatic duplication in the port setup list. Keep Bind live through the router. Specify
late Configure behavior with a public test before freezing settings that cannot be changed;
the decision is in the table of differences.

A public window points to one managed WebviewWindow and its generation. Take a snapshot
before dispatch, drop locks before calling user code and check identity again on return.
Close can reenter, a callback can create a replacement, and a queued function can be
discarded at loop shutdown. Invalidate the old generation on destruction, complete waiting
calls, and release listeners, channel data, resources and menu owners exactly once.
A reused label must never redirect a stale handle or reply.

## Frozen methods and messages

| Public surface | Port destination and observable contract |
| --- | --- |
| App.Configure(cfg) | Validate core.Config and build tauri.Context and Builder inputs. Keep configuration errors at this boundary. |
| App.Bind(command, handler), InvokeHandler | One invoke handler routes the exact command to the existing binding table. Preserve replacement, ignored empty names or nil handlers, context, json.RawMessage and the result/error split. |
| App.BindStruct(receiver) | Keep reflection, signature checks, lower-camel command naming and argument conversion in the public binder. No Rust reflection equivalent. |
| App.Emit(event, payload) | Deliver once per eligible view through the manager. Preserve the DOM CustomEvent named `gouri://<event>` with JSON detail, including nil as null and nil-slice normalization. Tauri listener IDs and event names are a separate subscription API. |
| App.CreateWindow(opts) | WebviewWindowBuilder and Build, one label for both halves. Return the wrapper only after successful attachment. Clean up both halves on failure. |
| App.Run() | Build and use the returning event loop (RunReturn), propagate setup and runtime errors, then clean up. Never exit the host process from the adapter. |
| App.Quit() | Request app exit through AppHandle. Do not ask OnExitRequested, as today; only RequestExit asks. Distinguish restart and drain teardown once. |
| Window.ID() | Label, stable even after close. Native identifiers are separate. |
| Window.SetTitle(title) | Window.SetTitle. Preserve the void signature and report dispatch failures through the logger. |
| Window.SetSize(width,height) | SetSize with physical inner pixels at current scale. Test nonpositive input and rounding. Creation dimensions are logical. |
| Window.Eval(js) | Webview.Eval, returning dispatch errors. No implicit wait for a JavaScript result. |
| Window.LoadURL(url) | Resolve the public URL, parse with port/url and call Navigate through the same navigation policy as page links. |
| Window.Close() | Use Destroy without asking for approval. Preserve idempotence. User clicks and the plugin close command use vetoable Close. |
| AssetProvider.ServeAsset(path) | Protocol adapter returns bytes, MIME and errors. Preserve custom providers, index handling and missing-asset behavior. |
| FSAssetProvider.FS() | Keep fs.FS access for file metadata, seeking and ranges. No direct Tauri asset trait equivalent. |
| InvokeRequest.ID, Cmd, Args | Keep the string request ID and raw arguments on the Gouri wire. Associate a one-shot port resolver with the originating view and request. |
| InvokeResponse.ID, OK, Data, Error | Return the same ID and success/error envelope. Keep binary bodies out of JSON coercion. A Tauri callback number is internal. |
| EventMessage.Event, Payload | Preserve the public envelope and serialization. Translate exactly once at the receiving surface. |

The locked file defines no additional event enum. The event options and optional interfaces
below are also public. The names in the left column refer to [factory fields](../pkg/runtime/factory.go)
and their `With…` options. The hook bundle can also be supplied through
`WithWindowLifecycleHooks` and `SetWindowLifecycleHooks`. Merge non-nil callbacks. The corresponding option names are WithLogger, WithDevMode,
WithRouter, WithDirectIPCHandler, WithAssetProvider, WithProtocolHandler, WithSmokeTest,
WithMenuHandler, WithUserAgent, WithDirectComposition and WithIPCPolicy. Each On… field
has a WithOn… option.

## Factory, events and optional interfaces

| Input or callback | Port operation, including gaps |
| --- | --- |
| Logger, DevMode | Keep slog configuration and dev URL/devtools selection. Development mode confers no permission. |
| InitScripts / WithInitScript | Append in registration order at document start with their original frame scope. Keep Tauri bootstrap, metadata and plugin order intact. Insert the permitted Gouri bridge before dependent user scripts. Test reload and child frames. |
| Router, DirectIPCHandler, WithRawIPCHandler | Adapt the public router, direct and raw response forms at one authorized dispatch boundary. Preserve headers and cancellation. |
| Scheme, AssetProvider, ProtocolHandler, ExtraProtocolHandlers | Register the selected scheme and each extra handler on the builder before creating views. Reject conflicting reserved handlers. Preserve status, headers, body and completion once. |
| SmokeTest, SmokeTimeout | Public watchdog and real webview boot, default 10 seconds. No mock substitution. |
| MenuItems (WithMenu), MenuHandler | Port Menu and MenuEvent. Map MenuItem.ID, Label, Accelerator, Role, Enabled (nil means enabled), Checked and recursive Submenu. Preserve ID callbacks and clone retained handles. |
| OnWindowCloseRequested / OnCloseRequested | CloseRequested for that label. False prevents close. Combine with the port JS listener veto before destruction. |
| OnExitRequested | ExitRequested. False prevents normal exit. Check last-window and explicit Quit separately. |
| OnOpenURLs | Opened, ordered URL strings. Preserve platform availability and delivery at launch. |
| OnReopen | Reopen with hasVisibleWindows. Keep the public bool handling in the macOS adapter, since notification alone cannot express a decision. |
| OnWindowFocusChanged / OnFocused | Focused(bool), one focus or blur per native notification. |
| OnWindowResized / OnResized | Resized, physical inner width and height. Test scale changes with a resize in the same turn. |
| OnWindowDestroyed / OnDestroyed | Destroyed once per generation after detachment. A veto emits none. |
| OnWindowDPIChanged / OnDPIChanged | ScaleFactorChanged, pass the scale separately from the size. |
| OnWindowLiveResize / OnLiveResize | Native begin/end hook required. A stream of Resized events cannot identify both edges. |
| OnWebContentProcessTerminate | Native web process termination hook required. Preserve label and distinguish from window destruction. |
| UserAgent | WebviewBuilder.UserAgent with per-window override. |
| OnNavigation | OnNavigation and OnNewWindow. Forward WindowLabel, URL, IsMainFrame, IsNewWindow and NavigationType. Preserve link_clicked, form_submitted, back_forward, reload, form_resubmitted and other. Native frame/type data needs an extension. False cancels. |
| OnPageLoad | PageLoadStarted and PageLoadFinished with WindowLabel and URL. Preserve PageLoadFailed, Error and ErrorCode through a native failure hook including cancellation filtering. |
| OnDownload | DownloadRequested and DownloadFinished. Keep Kind, WindowLabel, URL, SuggestedFilename, DestinationPath, Success and Error. Apply Cancel and destination before transfer, preserve default Downloads destination. Native error detail needs a hook. |
| DirectComposition, IPCPolicy | Windows controller selection and the policy gate below. Neither is a portable window style. |
| NativeHandle, WindowNativeHandle, WindowWebViewHandle, WindowToplevelHandle | Borrow WindowHandle and WithWebview references on their owner thread. Preserve the distinct native objects and unsupported or closed sentinels. Never transfer ownership through uintptr. |
| WindowIsVisible, WindowBackingScale, Reload | IsVisible, ScaleFactor, Webview.Reload by live generation. |
| AttachNativeChildView, DetachNativeChildView | Native adapter for borrowed children with NativeZOrderAbove or NativeZOrderBelow. Webview.Reparent applies only to managed views. |
| DispatchMainAsync, DispatchMainSync | RunOnMainThread with FIFO scheduling, inline owner-thread sync, panic propagation and shutdown completion. Avoid blocking the event loop on itself. |
| CurrentMonitor, PrimaryMonitor, AvailableMonitors, MonitorFromPoint | Port monitor queries. Return nullable Name, physical Position, Size, WorkArea.Position and WorkArea.Size, ScaleFactor. Test negative coordinates and no match. |

Use a single event translation point. Preserve Tauri setup and plugin order, window ready
before webview ready, and plugin run-event hooks before the application handler. Keep
`tauri://window-created`, `tauri://webview-created`, `tauri://resize`, `tauri://move`,
`tauri://focus`, `tauri://blur`, `tauri://scale-change`, `tauri://theme-changed`,
`tauri://drag-enter`, `tauri://drag-over`, `tauri://drag-drop`, `tauri://drag-leave`,
`tauri://close-requested` and `tauri://destroyed` on the Tauri surface. Do not synthesize
a second Gouri callback when window and view share a label. Record the order of the actual
notifications without inventing an order among independent listeners.

## Configuration and window options

Translate [core.Config](../pkg/core/config.go) after public decoding and platform overlays.
Use typed conversions so absent pointers, explicit false and empty arrays stay distinct.

| Option | Destination or adapter responsibility |
| --- | --- |
| Schema, ProductName, MainBinaryName, Version, Identifier | Retain schema validation and required name and identifier. Populate package metadata and config. MainBinaryName is a build input. Preserve version default 0.1.0. |
| Build.DevURL, FrontendDist, FrontendDistFiles | Pick development URL or packaged assets, default ./dist. Retain file-list semantics. |
| BeforeDevCommand, BeforeBuildCommand with Script, Cwd, Wait | CLI hooks only, never execute a second time in setup. |
| Assets | Wrap fs.FS as a provider for context assets. Keep explicit provider precedence. |
| App.Windows, WithGlobalTauri, MacOSPrivateApi | Ordered configured builders, conditional global bindings and macOS private API selection. Policy can further restrict injection. |
| App.Security.CSP, AssetProtocol.Enable and Scope | Port CSP and scoped asset protocol. Preserve Allow, Deny and RequireLiteralLeadingDot, both scope shapes and base directory resolution. |
| Bundle.Icon, Frameworks, Resources (Source, Dest), ExternalBin, Targets, CreateUpdaterArtifacts | Bundler inputs. Only built icons and resolved resource paths flow into the app. |
| Publisher, Homepage, Copyright, ShortDescription, LongDescription | Preserve bundle metadata in build configuration. |
| Bundle.MacOS.InfoPlist (Path, Values), Frameworks, SigningIdentity, Entitlements, HardenedRuntime | Existing packaging pipeline, no live runtime operation. |
| Bundle.Windows.Wix.UpgradeCode, NSIS.InstallMode, Bundle.Linux.Deb.Depends, Recommends, Section, Priority | Installer and package inputs only. |
| Plugins.Other, Updater.PubKey, Endpoints, RequireSignedVersion, AllowDowngrades, Windows.InstallMode and InstallerArgs | Keep raw per-plugin config and typed updater checks. Transfer to registered plugins at initialization. |
| WindowOptions.Label, Title | Use the label for window and webview. Preserve trimmed labels, main then window-N, duplicate rejection and product title fallback. Reject invalid labels at conversion in the opt-in build, before allocating a window. |
| Width, Height, MinWidth, MinHeight, Center | Logical inner size, constraints and placement via the window builder. Test partial minima and multi-monitor centering. |
| Resizable, Visible, Decorations, Shadow, Maximizable, Minimizable | Corresponding window builder switches. A synthesized default is resizable. A supplied zero Resizable remains false. Nil pointer flags here mean true. |
| Fullscreen, AlwaysOnTop, SkipTaskbar | Corresponding window attributes, subject to native support. |
| TitleBarStyle, HiddenTitle, TrafficLightPosition.X/Y, AcceptFirstMouse | macOS title bar and logical controls on Window, first-mouse behavior on Webview. |
| Transparent, BackgroundColor | Apply to both halves where supported. Keep ParseHexColor RGB, RGBA, RRGGBB and RRGGBBAA expansion and alpha. |
| Theme, Vibrancy | Theme and window effects. Map supported materials by name and identify unsupported combinations explicitly. |
| URL, UserAgent, BackgroundThrottling | Resolve entry or absolute URL, override app user agent and apply the webview throttling policy. |
| DisableIPC, DragDropEnabled | Disable the bridge and command path for that view. Nil drag/drop means enabled, false disables native handling. |

### Platform and transport options

| Existing options | Destination |
| --- | --- |
| WithSchemeHandler, WithIcon | Native scheme registration and app/window icon through the owner. Keep the direct platform constructors as compatibility facades. |
| Darwin WithObjCSchemeHandler, WithActivationPolicy, WithHighRefreshRate | Borrowed Objective-C handler registration, activation policy and native refresh configuration. Refresh and custom native handlers need platform hooks. |
| Windows WithUserDataFolder, WithBrowserExecutableFolder | WebView2 data directory and environment before creating the controller. Preserve the browser override when providing a controller. |
| Linux WithBinaryRegistry, WithLocalFileRoot | Protocol binary registry and scoped local serving, including media streaming. |
| WithDarwinRouter, WithWindowsRouter, WithLinuxRouter | Adapt the router once at construction. Remove their backend dependencies when the facade replaces the old runtimes. |
| protocol.WithAssetProvider, WithCSP, WithBinaryRegistry, WithBinaryHandler, WithStaticBinary | Keep the public routing table and content rules on top of port protocols. |
| WithIPCResponseStore, WithDirectIPCHandler, WithRawIPCHandler, WithIPCRouter | One authorized request path with a public response adapter, including one-shot reads. |
| WithLocalFileRoot, WithLocalAssetPrefix, WithRangeConfig | Preserve path boundaries, GET/HEAD, ranged 206, invalid-range 416 and content headers. |
| WithSPAFallback, WithSubDir, WithIndexFile, WithCacheControl, WithSecurityHeaders, WithHeaders | Keep provider lookup and response metadata upstream of the scheme reply. |
| WithProxyTimeout, WithHTTPClient, WithProxyHeaders | Retain development proxy behavior. The page origin is independent of its upstream HTTP target. |
| ipc.WithWindowLabel, WithNativeWindowLabel, WithOrigin, WithPageURL, WithHeaders | Populate request context from native metadata and keep caller fields separate. |
| WithCommandScope, WithDirectResponseCapture, WithResponseStore | Preserve resolved permissions and response ownership through asynchronous completion. |

The platform SetOn… methods update the same callback slots. SetIPCPolicy replaces the
policy snapshot. EmitTo, WindowByLabel, GetWindow, Windows, NewWindow and CloseWindow
use the same manager registry. Keep AppIdentifier and Logger readable before Run.
Preserve platform availability. Use native dialogs as services on that owner thread. Preserve OpenDialogOptions and
SaveDialogOptions (Title, DefaultPath, Directory, Multiple, Recursive, CanCreateDirectories,
Filters with Name and Extensions where supported), AskDialogOptions and MessageDialogOptions
(Message, Title, Kind, OKLabel and CancelLabel where applicable). These are plugin inputs.

### Plugin boundary

Keep the plugin option types and plugin-specific request structures with their respective
plugins. Register one command adapter per plugin with the port. Injected test backends
remain injectable. The port owns every application window, menu and tray icon even when
the command arrived through an existing alias. Tray Options map ID, Title, Tooltip, Icon,
IconAsTemplate, Menu, MenuOnLeftClick and Visible to the tray builder. Backend selects
the implementation. The following table groups options by their current package. Keeping
a service means it has no direct replacement in the app runtime.

| Package | Public options | Integration |
| --- | --- | --- |
| autostart | WithAppName, WithArgs, WithBackend, WithDir, WithExecutablePath, WithIdentifier | Keep the operating system service and application identity. |
| deep_link | WithAppName, WithApplicationsDir, WithBackend, WithExecutablePath, WithIdentifier, WithSchemes, WithStartupArgs | Route Opened and launch URLs once. |
| global_shortcut | WithBackend | Keep service and one main-loop registration. |
| http | WithBaseTransport, WithDangerousSettings, WithScope, WithScopeRedirects, WithUnsafeHeaders | Keep the HTTP transport and redirect policy. |
| log | WithFile, WithLevel, WithSink, WithWriter | Keep log service and configured sinks. |
| menu | WithBackend, WithOnEvent | Adapt Menu resources and forward one event by ID. |
| notification | WithBackend, WithIdentifier | Keep notification service and application identity. |
| plugin / app | WithAppPluginConfig | Use the validated app configuration. |
| plugin / basedirs | WithBaseDirProductName | Use the same product identity in PathResolver. |
| plugin / clipboard | WithClipboardPluginBackend | Keep the clipboard service on the owner thread as required. |
| plugin / dialog | WithDialogPluginBackend | Keep service and attach dialogs to the current native owner. |
| plugin / event | WithEventPluginEmitter | Use manager listeners and the Gouri event translator. |
| plugin / fs | WithFSAllowedDirs, WithFSBaseDirResolver, WithFSChannelSender, WithFSEventEmitter, WithFSWatchPollInterval | Keep file service and scope checks, bind streams to the invoking view. |
| plugin / opener | WithOpenerPluginAllowFileScheme, WithOpenerPluginAllowedDirs, WithOpenerPluginAllowedSchemes, WithOpenerPluginBackend, WithOpenerPluginBaseDirResolver | Keep service and its path and scheme allowlists. |
| plugin / path | WithPathAppIdentifier, WithPathBaseDirResolver, WithPathExecutableResolver, WithPathGOOS, WithPathProductName, WithPathResourceDir | Use PathResolver with the public resolver overrides. |
| plugin / plugin | WithAllowedDirs, WithAppConfig, WithBaseDirResolver, WithClipboardBackend, WithDialogBackend, WithEventEmitter, WithOpenerAllowFileScheme, WithOpenerAllowedSchemes, WithOpenerBackend, WithProcessBackend, WithResourceDir, WithShellAllowFileScheme, WithShellBackend, WithWindowController | Inject the public service options once. Substitute port-backed window and event adapters. |
| plugin / process | WithProcessPluginBackend | Keep process service and route app exit and restart through AppHandle. |
| plugin / shell | WithShellPluginAllowFileScheme, WithShellPluginBackend | Keep service and its scheme policy. |
| plugin / window | WithWindowPluginController | Resolve the current generation and dispatch through its Window. |
| single_instance | WithArgs, WithCwd, WithDialTimeout, WithDir, WithOnSecondInstance | Use one process registration and deliver to the live app. |
| sql | WithAllowedSchemes, WithBaseDir, WithDriver, WithDriverConfig, WithPreload | Keep database service and release handles during cleanup. |
| store | WithAppDataDir, WithDefaultDeserializeFn, WithDefaultSerializeFn, WithDeserializeFn, WithEmitter, WithIdentifier, WithSerializeFn | Keep storage policy and translate its events once. |
| tray | WithBackend, WithMenuPlugin | Adapt to TrayIconBuilder and the same menu resource table. |
| updater | WithApp, WithBackupSuffix, WithChannelSenderResolver, WithConfig, WithCurrentVersion, WithDownloadDir, WithEndpoints, WithHTTPClient, WithHeaders, WithInstaller, WithInstallerWindowsConfig, WithMinisignPublicKey, WithMinisignSignature, WithProgressCallback, WithPublicKey, WithRelaunchRunner, WithRenameFunc, WithRequireSHA256, WithRequireSignedVersion, WithTarget, WithVersionCheck, WithVersionComparator, WithWindowsConfig, WithoutSignatureVerification | Keep updater policy, channel replies and application restart integration. |
| upload | WithChannelSenderResolver, WithHTTPClient, WithWindowEval | Keep upload service and bind progress to the invoking view. |
| window_state | WithAppIdentifier, WithDefaultFlags, WithDenylist, WithDir, WithFilename, WithWindowController | Use manager snapshots and physical monitor geometry. |

## Origin, policy and response lifetime

The public baseline is [IPC policy](../pkg/ipc/policy.go), [document start](../pkg/ipc/init_scripts.go)
and [direct IPC](../pkg/ipc/direct_ipc.go). Keep the policy snapshot supplied by
WithIPCPolicy. DisableIPC or DisableIPCWindows prevents bridge injection and dispatch.
Run unrelated user scripts in order. WithGlobalTauri remains subject to AllowGlobalBridge
and DisableGlobalBridge. Test the document-start decision again on navigation.

* Authorize the native window identity and committed sender before command dispatch.
  A provisional destination cannot change the caller. Preserve frame origin and explicit
  opaque `null`. Keep empty in-process context separate from a native page request.
* Apply AuthorizeOrigin even without an explicit policy. Preserve LocalOrigins overrides.
  DefaultLocalOrigins includes `gouri://localhost`, HTTP and HTTPS on `gouri.localhost`,
  localhost and 127.0.0.1 development ports, HTTP IPv6 loopback ports and the application
  HTML case for `about:blank`. Adding another URL scheme requires a deliberate mapping.
* Preserve CapabilityRule.ID, Windows, AllowedOrigins, Local, AllowedCommands,
  DeniedCommands and their matching rules. Apply DefaultDeny and AllowLocalAppCommands
  to the same cases as today. With ScopedACL, carry Scopes and GlobalScopes to the handler.
  Retain canonical alias checks, explicit denials and ERR_PERMISSION_DENIED.
* The Tauri transport also requires its per-app invoke key. Use the port-generated key
  at the port boundary and never put it into diagnostics or comparison artifacts.
  Require the port authority and the public policy to agree. The direct, raw, plugin and
  channel paths need equivalent checks. Preserve request cancellation and bind delayed
  replies to the original generation.

## Compatibility decisions and open questions

The [published desktop feature list](../README.md) promises zero-cgo builds, per-window
and per-origin capabilities, automatic CSP, webview hooks on all three systems, cross-window
events and desktop plugins. Treat those as release gates. The default dimensions and
programmatic close timing below also describe existing behavior. They need compatibility
tests and a decision where the public documentation leaves them open.

Prefer Tauri behavior for unspecified details. Keep published contracts on the Gouri
surface. Record an explicit decision and a regression test before changing any of these.

| Observable difference | Proposed winner and decision |
| --- | --- |
| Default empty configuration | Public config supplies main, product title, 1024 × 768 and resizable. Tauri defaults to 800 × 600 and Tauri App. Keep the public defaults at conversion. Reject labels outside the port alphabet in the opt-in build. |
| Page URL and storage | Keep `gouri://localhost/` and platform HTTP(S) origin mappings for existing applications. Tauri normally serves `tauri://localhost/` or HTTP(S) on `tauri.localhost`. Changing origin affects storage, cookies, CSP, relative links and permissions. An application moving from Tauri loses access to its stored page data when the address changes, whichever backend it runs. Profile migration remains an open choice for the application owner and does not gate opt-in. Test development URLs and custom schemes separately. |
| Close and exit | Native close requests use Tauri prevention and ordered teardown. Keep public Window.Close as unconditional Destroy. A user click and the plugin close command request closure and can be refused. Test reentry, repeated Close, Quit, restart and last-window exit. |
| Quit, the last window and the tray | As today, neither `Quit` nor the end of the last window asks `OnExitRequested`. Tauri asks at the end of the last window, and an application in the tray keeps running by preventing that exit. An application of Gouri keeps its window instead: `OnWindowCloseRequested` returns false and hides it, and `Quit` ends the application. The scenes "in the tray" and "the user closes the last window" of `desktopcontract.Lifecycle` play this on the current backends and on the port. |
| Late `Configure` | Works after the first `CreateWindow` or during `Run`, as today, for the windows that are made later. A setting that the port has used by then gives an error with its name if it changes: `identifier`, `version`, `mainBinaryName`, `app.security`, `plugins`, `build.devUrl` in development, and the first `assets`. The log names a change without effect. `TestAdapterConfigureLate`, `TestLateChanges`. |
| Restart | Tauri starts the new process inside the last event of the loop and ends the old one. The adapter starts it when everything is let go, and `Run` returns, with an error if it could not be started. `TestAdapterRestart`, `TestRestartStartsTheProgram`. |
| Smoke test and a plugin that prevents the exit | Open until the native loops are connected. A plugin of the port can prevent `Quit`, as in Tauri. The limit of a smoke test must end the loop in any case and report that a plugin prevented the exit. |
| Events and arguments | Preserve Gouri DOM names, nil as null, normalized nil slices, lower-camel bindings and error strings. Use Tauri validation and payloads on Tauri calls. Decide how to expose an event name the Tauri parser refuses without silently renaming it. |
| Native hooks and sizes | Keep published physical setters, logical creation and veto hooks. Tauri wins for unspecified native ordering. A missing load failure, frame type, live resize, child view or process callback blocks the affected platform until implemented or explicitly deprecated. |
| Transport limits | Preserve the public direct URL default of 4096, 500 ms in-flight grace, response offload above 16 KiB, 30 s TTL, 512 entries and 256 MiB store. Tauri channels use direct execution for JSON below 8192 bytes and raw below 1024 bytes. Keep these independent and test one below, at and above every boundary. |
| Asset ranges | Public RangeConfig defaults to MaxChunkBytes 2 MiB, ReadBufferBytes 256 KiB and MaxFullBodyBytes 0 (disabled). Keep public streaming and media behavior. Use port asset semantics for the Tauri scheme. Test seeking, partial reads and empty files. |
| Reuse of a window label | Decided: as in Tauri. `DestroyWindow` followed by `CreateWindow` with the same label on the main thread works with the current backends, which give the label free at once. The port keeps it until its loop has handled the end of the window. `CreateWindow` waits for that away from the owner thread. On the owner thread nobody else can turn the loop, so it returns `LabelBusyError`. It returns the same without waiting, on every thread, while `OnWindowDestroyed` reports the window that had the label. This also concerns a configured window whose label an application used and closed before `Run`: `Run` fails. The wait ends with an error when the loop ends or the window cannot be destroyed. The public packages have no error value for a label in use, only the text `window "x" already exists`, and every error here starts with it. `CheckLabelReuse` in `internal/desktopcontract` runs on both backends, `TestAdapterLabelAgain` on the port. |
| A closed window and refused addresses | One error for `Eval` and `LoadURL` on every system: `runtime: window is closed`. `SetTitle` and `SetSize` do nothing. `LoadURL` returns the parse error of the port for an address that is relative or malformed. The current backends partly accept or only log it. `TestAdapterWindowPage`. |
| Windows that a page makes | Tauri has one registry, so these windows count for the end of the application, `OnWindowDestroyed` reports them, and `CreateWindow` refuses their label. `TestAdapterPageWindows`. |
| IPC policy | Looked up for each request, by the webview and its present window, never copied into a window. A window has it when it was made before `Run`, by a page or again under an old label. An unknown webview gets an error. A policy or `DisableIPC` without a connected gate is refused at construction, in `Configure` or at creation until step 7 connects one. `DisableIPC` given only to `CreateWindow` ends with that window. `TestAdapterWindowPolicy`. |
| `DisableIPC` in the configuration | Decided: the restriction belongs to the label. A window with the label of a configured window that has `DisableIPC` is blocked, whether a page or `CreateWindow` makes it. The options of a call can add the restriction and never take it away. The current backends go by the options of the call alone, so a `CreateWindow` that leaves the option out gets access there and loses it here. An application that wants the access back removes `disableIpc` from that window in its configuration. A late `Configure` can exclude the label of an open window at once. A window that was made without IPC stays without it. `CheckConfiguredDisableIPC` in `internal/desktopcontract` runs on both backends. |
| Controls and queries of a window | `internal/desktopadapter/controller.go`. A method with a label finds the window that has it now, and an operation belongs to that window. It is done when the call returns, from any goroutine. Unknown labels, sizes, themes and flags have the error texts of the current backends. `CheckWindowControls` in `internal/desktopcontract` runs on both backends. |
| Queries before the first window | Monitors, the cursor and the activation policy need the event loop. The first such call on the main thread builds the application, so what `Configure` can still change after it is as after a first window. |
| `CloseWindow` | It asks as a click does, and the event loop handles it. The current backends ask at once on the main thread. A window is still there when the call returns. |
| Errors of a window that is closed | The methods with a label return `window "x" not found`. The methods of a window that is closed return `runtime: window is closed`. The current getters of a window have no error and return zero, and the facade keeps that. |
| Icons | PNG and ICO, as in Tauri. The current backends read what the library of their system reads. |
| `SetMinSize` | tao enlarges a window that is smaller than its new minimum. The current backends leave that to the next resize. |
| DirectComposition | The port does not host WebView2 in it. `WindowComposition…` returns 0 and `CommitComposition` the error that a window without it has today. Step 13 needs a decision about `WithDirectComposition`, which must be refused until then. |
| Build and compatibility | Keep CGO_ENABLED=0 and platform constructor imports. Decide any loss of optional platform interfaces before changing the default. |

At step 3, validate each normalized label in `internal/desktopadapter/config.go` for both
configured windows and explicit CreateWindow calls. Return an error naming the rejected
label and the allowed characters (alphanumerics plus `-`, `/`, `:` and `_`). Keep the
port's Unicode rules. `TestWindowLabel` in `internal/desktopadapter/config_test.go` must
cover generated labels, Unicode, allowed punctuation and a rejected embedded space or dot.
Check the error before allocating a native object. Leave legacy validation unchanged.

## Optional interfaces and native accessors at step 10

"Connected" means that `internal/desktopadapter` has it on the systems where the current
backend has it. An application finds that out by a type assertion, so `DarwinApp`,
`WindowsApp` and `LinuxApp` each have exactly the methods of their backend. `TestSurface`
reads the sources of the three packages. It fails for a public method of `App` or `Window`
that is neither connected nor listed there with its step or its reason.

| Interface or accessor | macOS | Windows | Linux |
| --- | --- | --- | --- |
| core.NativeWindowProvider, NativeWindowController | connected | connected | connected, the XID on X11 |
| core.WindowReloader, MonitorProvider | connected | connected | connected |
| core.MainThreadDispatcher | connected in step 4 | connected in step 4 | connected in step 4 |
| core.NativeChildHost | connected | connected | not available, as today |
| core.WindowLifecycleHookSetter | step 9 | step 9 | step 9 |
| core.AssetProvider, FSAssetProvider | step 6 | step 6 | step 6 |
| plugin.WindowController and the controllers for drag, list, focus, visibility, geometry, title, cursor, state, metrics, outer position, theme, chrome and flags | connected | connected | connected |
| plugin.WindowEventController | EmitTo in step 9 | EmitTo in step 9 | EmitTo in step 9 |
| plugin.WebviewZoomController | connected | not available, as today | not available, as today |
| Flag `visibleOnAllWorkspaces` | connected | `errors.ErrUnsupported`, as today | connected |
| Flag `contentProtected` | connected | connected | `errors.ErrUnsupported`, as today |
| Flags `maximizable`, `minimizable` | connected | connected | connected on X11, `errors.ErrUnsupported` on Wayland, as today |
| NSView, NSWindow, WKWebView, HWND, WebView HWND, XID, webview offset | connected | connected | connected |
| Background color | connected | connected | no public name, as today |
| Title bar style, traffic lights, activation policy | connected | | |
| Icon of the application, icon of a window | application | connected | connected |
| DirectComposition | | missing | |
| WithObjCSchemeHandler, WithHighRefreshRate | missing | | |
| WebKitABI | | | missing |
| Vibrancy | translated, the half below it that calls AppKit is missing, the log says so | not available, as today | not available, as today |
| Taskbar progress, badge, overlay icon | translated, no public name | translated, no public name | translated, no public name |
| Liquid glass, proxy of a webview, handed-over configuration | translated in [PR 260](https://github.com/choism4/gouri/pull/260), no public name | proxy translated, no public name | proxy translated, no public name |
| SetMenu, dialogs, IPC policy, bindings, schemes, `LoadHTML` | steps 6, 7, 8, 11 and 12 | same | same |

`TestAdapter…` in `internal/port/tauri` tries the connected ones for three systems in
memory. `TestPortRealWindows` in `internal/desktopadapter` opens real windows on the macOS
and Windows machines of the desktop jobs. Linux follows when `tauriruntimewry` has its
webview.

## Pull request sequence and exit criteria

Each numbered step is a merge gate. Split the listed groups into independently revertible
pull requests, one per service or callback family. Repeat native changes separately for
macOS, Windows and Linux. Ship the current default through step 12.

| Step | Change | Evidence needed to proceed |
| --- | --- | --- |
| 1 | Freeze public fixtures, constructor imports, optional type assertions and wire traces. | Verify `shasum -a 256 -c pkg/core/interfaces.sha256` and run existing public tests unmodified. |
| 2 | Add the build selection and adapter factory behind the opt-in tag. | Both builds compile without cgo. A fake counts exactly one owner and rejects unavailable operations. |
| 3 | Convert typed config, window defaults and package metadata. | Golden config cases for both valid and invalid inputs, platform overlays and absent flags. |
| 4 | Connect App build, owner thread, returning loop and shutdown. | Fake traces for setup failure, pre-Run creation, cancellation and queue shutdown. |
| 5 | Connect paired windows, registry and frozen window methods. | Size and DPI, URL, close inside callback and label reuse tests. |
| 6 | Connect assets, schemes and provider metadata. | Static, SPA, dev proxy, streamed ranges and scope tests. |
| 7 | Connect document start, authority and IPCPolicy before exposing commands. | Policy matrix for frames, origins, navigation, disabled views, missing credentials and aliases. |
| 8 | Connect bindings, direct requests and response store. | Public envelope round trips, panic handling, two windows, boundary sizes, cancellation and late responses. |
| 9 | Connect lifecycle, event and browser callbacks. | Ordered startup, veto, teardown, navigation, page failure and download traces. |
| 10 | Implement native extensions and optional controller methods by platform. | Native handle lifetime, dispatcher, monitor, child ordering and platform option tests on appropriate runners. |
| 11 | Switch window and event plugins, then menu, then tray in individual changes. | One event per action and no duplicated registries. Verify menu replacement and icon cleanup. |
| 12 | Connect remaining plugin services in small groups and run the comparison gate. | All fixtures pass with both builds and the port passes the reference scenarios described below. |
| 13 | Invert selection, retaining `-tags gouri_legacy` as a documented temporary rollback. | Run the same matrix again on the default build and the rollback build. Publish decisions and observe a release cycle. |
| 14 | Delete the old native window, webview, event loop and registration implementations and both selection tags. Retain import-compatible wrappers and public services. | Only after the default release passes the gate on every supported desktop and no unresolved regression requires rollback. Verify imports, interface checksum and a single backend per binary again. |

Use the [comparison harness](https://github.com/choism4/gouri/pull/142) with pinned Tauri,
identical real inputs and separate complete recordings for each build. Require every port
run to match a whole reference run. Check the input tokens, required typed observations,
process exit, decoded screenshots and event order. A zero exit status alone cannot approve
a known difference. A missing, blocked, crashed or inconclusive run cannot approve a switch.
Keep a separate public contract suite for deliberate Gouri translations, with each decision
linked to its fixture. Compare the common behavior without erasing a difference in the harness.

Start with launch, window chrome, resize, menu, tray, close prevention and exit. Add coverage
where the harness is silent, including cross-window messages, multiple monitors and DPI,
IME, downloads, dialogs, browser failure, restart, origin changes and rollback with existing
storage. Run native scenarios on dedicated runners. A mock run establishes ordering and
ownership only. It cannot establish OS integration or rendered output.
