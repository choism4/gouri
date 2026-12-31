# Moving the public API to the port

The public packages of `pkg/` run on the port: one `internal/port/tauri.App` on `tauriruntimewry` per running
application, on macOS, Windows and Linux, without a build tag. Its manager owns the window and webview registries. Its
runtime owns the event loop, native windows and thread-affine objects. This document has the contracts between both,
the decisions about them, and how the change was made.

**The switch.** Steps 13 and 14 of [the sequence](#pull-request-sequence-and-exit-criteria) were made in one, and there is
no `gouri_legacy` tag. The old window code answered neither `useTauriOrigin` nor the transport of `@tauri-apps/api`, and
it differed from Tauri in about 185 places of every scenario of the comparison. A second runtime under a tag would have
needed every fix, also those of security, a second time, while no test compared it with anything. Who has to go back pins
the module at v0.5.0. In this repository `git revert` of the one commit does it.

Keep [the public interfaces](../pkg/core/interfaces.go) byte-for-byte intact, including
`interfaces.sha256`. Keep the public constructors and optional interface assertions working.
The conversion code is in private packages outside `internal/port`: `internal/desktopadapter`, and
`internal/desktopapp` with the App of all three platform packages. It accepts narrow callbacks for routing,
assets and plugins so it never imports a platform constructor or a package that imports one.
The port has no dependencies on the public facade. See [the runtime contract](ARCHITECTURE.md).

## Ownership and selection

There is one backend per binary. `pkg/runtime.NewApp` and the `NewApp` of `darwin`, `windows` and `linux` make the same
`internal/desktopapp.App`. Android also matches the Linux build constraint and keeps its own preview, with the tag
`gouri_mobile`.

All constructors reserve the same process owner in `internal/desktopowner`. A second or reentrant attempt returns
`runtime.ErrPortOwnerExists`. A failed attempt releases its reservation. Successful construction owns the process for
its lifetime. An option that the runtime cannot do returns `runtime.ErrPortUnavailable` with its name. Callers can check
both errors with `errors.Is`.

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
| App.Run() | Build and use the returning event loop (RunReturn), propagate setup and runtime errors, then clean up. The adapter never exits the process. `Run` of `pkg/runtime` does if the application asked for an exit code other than zero, see "Exit code" below. |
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
| WithAppMenu / WithOnMenuEvent | Install the native menu before windows are created. Preserve item IDs, check marks, predefined roles and the item channel. Register Tauri menu listeners in order. |
| SetAppMenu / OnMenuEvent | Replace the menu or add listeners in setup after startup windows exist. All app builder listeners run before the app setup listeners. |
| WebviewWindowBuilder.Menu / WebviewWindow.SetMenu | Assign a menu to one window. OnMenuEvent on the builder or window sets one listener per window label. |
| WithOnWindowEvent / WebviewWindow.OnWindowEvent | Builder handlers follow the manager's page dispatch. Window listeners stay on their original dispatcher. PreventClose uses the current request's sender. |
| OnWindowCloseRequested / OnCloseRequested | CloseRequested for that label. False prevents close. Combine with the port JS listener veto before destruction. |
| OnExitRequested | ExitRequested. False prevents normal exit. Check last-window and explicit Quit separately. |
| OnOpenURLs | Opened, ordered URL strings. Preserve platform availability and delivery at launch. |
| OnReopen | Reopen with hasVisibleWindows. Keep the public bool handling in the macOS adapter, since notification alone cannot express a decision. |
| OnWindowFocusChanged / OnFocused | Focused(bool), one focus or blur per native notification. |
| OnWindowResized / OnResized | Resized, physical inner width and height. Test scale changes with a resize in the same turn. |
| OnWindowMoved / OnMoved | Moved, signed x and y in physical pixels. Forward zero and negative coordinates for displays to the left or above the primary display. |
| OnWindowDestroyed / OnDestroyed | Destroyed once per generation after detachment. A veto emits none. |
| OnWindowDPIChanged / OnDPIChanged | ScaleFactorChanged, pass the scale separately from the size. |
| OnWindowLiveResize / OnLiveResize | A native hook tells begin and end, because a stream of Resized events cannot identify both edges. |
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
| Width, Height, MinWidth, MinHeight, Center | Logical inner size, constraints and placement via the window builder. Test partial minima and multi-monitor centering. Visible change: the backends of v0.5.0 center every window regardless of `center`, while the new backend follows `center` (so apps that omit `center` get the OS/Tauri default placement instead of centered). |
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

#### What each plugin takes from the native layer

This is the state of the default build. The groups are: **0** nothing, **1** only the public
interfaces of `pkg/core` and `pkg/plugin`, **2** a native window handle, **3** the event loop or its
thread, **4** a hook of its own in the backend of v0.5.0. A plugin has the highest group that it needs on
any desktop system.

| Plugin or service | Takes today | Group | Connected by |
| --- | --- | --- | --- |
| app, basedirs, path, os, opener, shell | Bind. Files, environment and processes of the system. | 0 | 8 |
| autostart, http, sql | Bind. | 0 | 8 |
| `pkg/ipc`, `protocol.Router` | The routers have no native part. | 0 | 6, 8 |
| fs, log, store | Bind and Emit. The fs channel sender is the Eval of a window. | 1 | 8, 9 |
| upload | Bind and the Eval of the window that the application resolves. | 1 | 5, 8 |
| updater | Bind, Emit and a channel sender. On Windows and Linux it ends the process itself after it has started the installer or the new version. | 1 | 8, 9, exit in 12 |
| process | Bind. Without a backend of the application it goes through `desktopowner.ProcessService`. Without an application it calls `os.Exit` and starts the program itself. | 1 | 8, exit in 12 |
| deep_link | Bind and Emit. The application passes the addresses of `OnOpenURLs` on. | 1 | 8, 9 |
| single_instance | Emit and `desktopowner.OnCleanup`. It has its own socket or pipe. | 1 | 9 |
| window, event | The optional window interfaces of `pkg/plugin`, Emit and EmitTo. | 1 | 11 |
| window_state | The same window interfaces. It saves only when it is told to. | 1 | 10, 12 |
| clipboard | Linux: its own X11 connection or tools. Windows: `OpenClipboard` without a window. macOS: the main thread. | 3 | 12 |
| notification | Linux and Windows: tools of the system, and `AppIdentifier` if the application has it. macOS: the main thread. | 3 | 12 |
| global_shortcut | Linux: only a hook of the application. Windows: the thread of `winui`, which belongs to no application. macOS: the main thread, whose loop delivers the keys. | 3 | 12 |
| dialog | Linux: GTK on the main thread, which it finds through the loop of the application. Windows: the foreground window of the process as the owner. macOS: the main thread. | 2, 3 on Linux and macOS | 12 |
| menu | macOS: the main thread. Windows: `winui` and the window hooks of the application. Linux: only a hook of the application. | 4 | 11 |
| tray | macOS: the main thread. Windows: the thread of `winui`. Linux: only a hook of the application. | 3 | 11 |
| protocol `AttachDarwin`, `AttachWindows`, `AttachLinux` | They take the App type of a platform package. | 4 | 6, constructors |

On macOS the main thread is reached through the main queue of the process, on Linux through
`linux.DispatchMainSync`, which asks the running application. The thread of `winui` belongs to no application.

`window_state` also asks for `IsWindowDecorated` and `SetWindowDecorated`. No backend has methods with
these names, so `FlagDecorated` has no effect on the default build either.

The packages `winui`, `pkg/runtime/windows` and `pkg/runtime/linux` keep the native dialogs and the Windows menu and
tray thread, beside the constructors.

#### What the existing tests show

`go test ./pkg/plugin/... ./pkg/ipc` runs the public plugin tests, on every system in CI. The tests register the commands on an `ipc.Router` or on an application of
their own. The adapter of step 8 answers through the same `ipc.Router`, so they cover the handlers but not the
way from a document to them, nor Emit. Step 12 needs one test for that on the finished adapter: every
command of every plugin arrives with its arguments as a message and as a direct request, and a policy
that does not list it refuses both.

#### Accessors for step 12

All of it is built. A plugin can be made before there is an application, so it
finds the adapter as the menus do, through a value in `internal/desktopowner`: `ProcessService` has `Exit`, `Restart`
and `Cleanup`, `DialogService` has `Call` and `Parent`. `desktopadapter.New` sets both, and without an application
they are nil. The process plugin, the updater on Windows and Linux, and the dialogs there use them.
`OnCleanup` is a function of the package, because an application can take the lock of single_instance before it calls
`NewApp`. `TestAdapterProcessAndDialogServices`, `TestCleanup`, `TestCleanupReleasesTheLock`.

| Accessor | Needed by | The official plugin uses | Smallest form |
| --- | --- | --- | --- |
| Run on the owner thread | dialog on Linux | `run_on_main_thread` | `Call(func()) error`, which the adapter has. The dialog runs in it as a whole, and its own dispatch is then inline on the right thread. An error if the application has ended, never a call on another thread. |
| Parent window | dialog, optional | `set_parent(&window)` for the window that sent the command. Not for the open dialog on Linux. | `Parent(label string) uintptr`, borrowed, only inside `Call`, 0 if the window is gone. Without it a dialog keeps what it has today: the foreground window on Windows and no parent elsewhere. |
| Exit | process | `app.exit(code)` | `Exit(code int) error` |
| Restart | process | `app.request_restart()` | `Restart() error` |
| Clean up before the process ends | updater on Windows and Linux | `cleanup_before_exit()`, then the process ends itself | `Cleanup()`. The updater keeps its own exit. |
| Something to do at the end | single_instance, so that the new process of a restart does not find the old one | an entry in `resources_table`, dropped by `cleanup_before_exit` | `OnCleanup(io.Closer)`, closed once, on the owner thread, by an entry of the adapter in `resources_table`, so before a restart starts the new process. `Forget` for what is closed earlier. |

clipboard, notification and global_shortcut need none of these. The official versions of store, window_state,
shell and clipboard also save or clean up at `RunEvent::Exit`. The public ones leave that to the
application today. `OnCleanup` allows it later, as a separate decision.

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
  HTML case for `about:blank`. Tauri treats a page of an application-registered scheme as local.
  The public policy still requires the application to list its origin in
  `LocalOrigins` for local access. Registering a handler alone gives no grant.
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

Step 7 installs `desktopadapter.ConnectIPC` before building the application.
The owner supplies the resolved runtime authority, configured disabled labels,
a live lookup for programmatic views and a cancellable document context.
`SetIPCPolicy` replaces the policy atomically for subsequent calls and new
script installations. Already evaluated JavaScript stays in the document.
The marked transport script remains separate, in the top frame. The public
SDK delegates to that transport. A disabled view receives only unrelated
user scripts, in their original order and frame scope.

* The native sender, Tauri authority and public policy must all agree. The
  public local defaults still apply. They cannot grant a native call from
  an opaque document such as `about:blank` when the port needs a host.
  Missing or mismatched credentials follow Tauri's transport decision.
  Public policy errors retain `ERR_PERMISSION_DENIED` and the policy text.
* A known child frame is refused. An unknown frame is a separate state
  reserved for WebKitGTK with a top-frame key and a live document. A scheme
  POST requires Origin and checks it against any committed address supplied
  by the engine. Script messages depend on the runtime's committed sender
  and document identity. The adapter never infers identity from a navigation
  target. Live engine coverage of Linux message delivery remains pending.
* Only the exact channel transport command `plugin:__TAURI_CHANNEL__|fetch`
  skips the command list. The sender, key, origin, window, view and document
  checks still apply. Command dispatch must preserve exact handler names.
* Direct requests and stored replies take their sender from the value of the
  document, as described in [ARCHITECTURE.md](ARCHITECTURE.md). An extension on
  the request does not count. A request whose document is not known gets the
  status 412 before anything runs or is consumed, and the key script sends it
  once more with a new value. A sender that is known but no longer live gets
  403. The stored replies of a document are removed when it ends.
* On a runtime without a document generation check (`IsCurrent`), the captured
  page address identifies the caller but a context looked up later by label
  can belong to a subsequent page. Mobile engines need that check before the
  public response path can rely on document identity.
* The public policy matches aliases with its normal rules. For a renamed
  plugin call, both the transmitted name and the canonical command must
  have Tauri access. Explicit denials remain binding. Scoped calls carry
  independent copies of command and global scope data. An approved call
  belongs to one view in one window and does not run if the view is in another
  window by then. Once it has run, its reply goes to the page that asked, also
  if the view has moved, as in Tauri. The end of the document or the view, and
  cancellation, invalidate the reply. A scheme request then gets 403.
* Step 7 installs the gates and registers no application commands. Step 8
  must use the same gates before dispatching direct requests or returning
  stored responses. A direct request requires both Origin and the invoke key.

For implicit `Config.Assets`, keep the macOS extensionless route fallback on
all three desktops. Windows and Linux previously returned a missing-file
response on these routes. A directory with its own index uses that index,
as in Tauri. The public router still rejects invalid path components before
lookup. Explicit handlers override implicit assets. For configured files, /binary/ falls back to the file when the name has no registered resource. A registered handler keeps its own error and the binary host stays reserved. Keep desktop binary MIME
defaults for unknown dot files and extensionless files, and desktop headers
on full and partial responses. Explicit providers retain their own metadata.

Outside development mode the owner thread serializes public handlers. A
stopped page load has no corresponding cancellation event in this runtime.
Window shutdown still cancels the owner's request context. Step 8 connects
`gouri://localhost/__ipc__/` and `/__ipc_res__/` before asset lookup.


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
| Page URL and storage | Keep `gouri://localhost/` and platform HTTP(S) origin mappings for existing applications. Applications may opt into Tauri's address via `app.useTauriOrigin` (design below). On Windows wry knows only `http://gouri.localhost/`; the schemes of the application are registered with WebView2 as in v0.5.0 (`wry.Extension.Schemes`), and the profile stays in `%LOCALAPPDATA%\Gouri\<identifier>\WebView2`, except with `app.useTauriOrigin`, which has the directory of Tauri. `TestSchemes`, `TestDataDirectory`; `e2e/upgrade/run.sh` builds one application with v0.5.0 and with this tree and fails if the second does not find what the first stored. |
| Close and exit | Native close requests use Tauri prevention and ordered teardown. Keep public Window.Close as unconditional Destroy. A user click and the plugin close command request closure and can be refused. Test reentry, repeated Close, Quit, restart and last-window exit. |
| Quit, the last window and the tray | As today, neither `Quit` nor the end of the last window asks `OnExitRequested`. Tauri asks at the end of the last window, and an application in the tray keeps running by preventing that exit. An application of Gouri keeps its window instead: `OnWindowCloseRequested` returns false and hides it, and `Quit` ends the application. A plugin of the port decides as in Tauri: at the end of the last window it gets one request without a code, after the window is destroyed, and if it prevents that the application stays. `TestAdapterLastWindow`. The scenes "in the tray" and "the user closes the last window" of `desktopcontract.Lifecycle` play this on the backends of v0.5.0 and on the port. |
| Late `Configure` | Works after the first `CreateWindow` or during `Run`, as today, for the windows that are made later. A setting that the port has used by then gives an error with its name if it changes: `identifier`, `version`, `mainBinaryName`, `app.security`, `plugins`, `build.devUrl` in development, and the first `assets`. The log names a change without effect. `TestAdapterConfigureLate`, `TestLateChanges`. |
| Restart | Decided: as in Tauri, the new process starts inside the last event of the loop (`RunEventExit`), after the callback and `CleanupBeforeExit`, once, while the windows are still there. Tauri ends the old process there. The adapter never does: it goes on with the teardown, and `Run` returns, with an error if the new process could not be started, where Tauri only writes to the log. The application ends its process when `Run` has returned. An earlier version started the new process after the teardown. As in Tauri it uses the arguments and the AppImage of the time when the application was built. An exit that is asked for meanwhile has no effect: `App.Exit` and `App.Restart` say so with an error, and `AppHandle.Exit` returns none, as in Tauri. The cleanup gives back the lock of the public single_instance plugin (`OnCleanup` above), as the entry of the official one in `resources_table` does, so the new process does not find the old one. From the last event of any exit on, another instance can start. On macOS the path of the program comes from `_NSGetExecutablePath`, as in Rust; `os.Executable` has none if a library took a variable out of the environment before `main`. `TestAdapterRestart`, `TestAdapterRestartEnvironment`, `TestRestartStartsTheProgram`, `TestStartingBinaryAfterUnsetenvInAConstructor`. |
| Exit code | Decided: if the application asks for an exit code other than zero, which `plugin:process\|exit` does, `Run` of `pkg/runtime` ends the process with it, as `run` of tao does (`process::exit(exit_code)`, tao 0.37.3 `platform_impl/*/event_loop.rs`). `RunEventExit`, `OnWindowDestroyed` and the cleanup come before. Functions that the caller of `Run` has deferred do not run, as nothing after `run` does in Tauri; what must happen at an exit belongs in a hook. With the code zero, and after a restart, `Run` returns, a departure from Tauri: applications check a result after `Run`, and `main` then ends with zero by itself. An application that needs the exit status can use `runtime.RunReturn(app)`, which receives the same events, cleans up and returns the requested code. `WithRunEvent` handles the native exit request, including the last window's `nil` code. `PreventExit` has no effect on a restart. The error `desktopadapter.ExitError` stays inside. `TestPortOwner` in `pkg/runtime`. |
| Windows that are open at an exit | Decided: on macOS they stay open until the process ends, as in Tauri, so `NSWindowWillClose`, `DidResignMain` and `DidResignKey` do not come after the last event. In Tauri nothing drops them, neither in `run` nor in `run_return`: the event handler goes in both, but the IPC handler of each webview has a `Context`, which refers to the windows. The port lets go of its own state, drops the queued messages and closes the event loop, and `OnWindowDestroyed` has reported these windows in the last event, as before. So a window can be seen until the process ends, and an application must not do long work between `Run` and the end of `main`. On Windows and Linux the port still closes them before `Run` returns, a departure from Tauri that the comparison does not see. A runtime that never ran, a setup that fails and any other panic close everything on every system. That is a departure too, on macOS as well, because the same reference keeps the windows in Tauri: here the process may go on, and nobody else could close them. `TestExitLeavesTheWindowsOfMacOS`, `TestOtherEndsCloseTheWindows`. |
| Smoke test and a plugin that prevents the exit | Not reachable today: a plugin of the port could prevent `Quit`, as in Tauri, but no public option adds one. Who adds such an option has to end the loop at the limit of a smoke test in any case. |
| Events and arguments | Preserve Gouri DOM names, nil as null, normalized nil slices, lower-camel bindings and error strings. Use Tauri validation and payloads on Tauri calls. Decide how to expose an event name the Tauri parser refuses without silently renaming it. |
| Native hooks and sizes | Keep published physical setters, logical creation and veto hooks. Tauri wins for unspecified native ordering. A missing load failure, frame type, live resize, child view or process callback blocks the affected platform until implemented or explicitly deprecated. |
| Plugin commands with two shapes | Decided: every command goes through the handler and the routers of the application first, as in v0.5.0, so that they decide about it, may change its arguments and see its result. If it comes over `window.__TAURI_INTERNALS__`, the plugin of the port takes the place of the handler that a plugin of `pkg/plugin` has bound, with Tauri's arguments and answers. A handler that the application has bound itself stays. If the command comes over `window.__GOURI__` or Gouri's JavaScript package, which mark it with the header `X-Gouri-Contract`, the plugin of `pkg/plugin` answers as in v0.5.0. Where no router has a handler, the port carries the command out when the application returns the router's answer unchanged. It does not if a router has refused or answered the command, or if two were asked with different arguments. Exempt are the three commands for dragging, and `plugin:event\|listen` and `unlisten` over `__TAURI_INTERNALS__`, which the page served itself in v0.5.0. The permission is checked before, and is the same for both. A handler on the main thread gets the result as well: there, the port does nothing beside it (`InvokeResolver.AtOnce`), but for the two commands about data stores, which wait for the event loop and give an error. `internal/portcommand`; `TestPluginBridgePrecedenceACLAndFallback`, `routers_test.go` and the macOS end-to-end tests of v0.5.0 check it. |
| Names of arguments in another case | Decided: refused, a departure from Tauri, which ignores them. A handler in Go in front of the port reads `Label` as `label`, so the two could judge and carry out different values. `TestOneNameHasOneMeaning`. |
| Command execution | Decided: every command of the application runs on a goroutine of its own, as before the switch, so that one that waits does not stop the windows. `WithMainThreadCommands` names those that run on the main thread in the order of the calls, as a Tauri command that is not async. A page cannot change this choice. The scene `commands` plays both. A public router returns a captured reply or a recognized JSON envelope. The adapter never evaluates arbitrary router JavaScript. |
| Response lifetime | The adapter reserves both IPC paths ahead of assets. Each read repeats authorization for the original command and requires the same live view, window, origin and document. Without a document generation it replies inline. GET and HEAD consume once. The SDK uses POST with an explicit read header so the engine supplies Origin. Document context cancellation releases its receipts. A timer expires unread replies even when the queue is idle. |
| Transport limits | Preserve the public direct URL default of 4096, 500 ms in-flight grace on transports with abort handoff, response offload above 16 KiB, 30 s TTL, 512 entries and 256 MiB store. Tauri channels use direct execution for JSON below 8192 bytes and raw below 1024 bytes. Keep these independent and test one below, at and above every boundary. The port has no per-load abort signal yet. A rejected direct fetch falls back to the Tauri transport. If the network fails after dispatch, the repeat gets the first answer within the grace period and an error after it. The command does not run again. If the repeat overtakes its direct request, the repeat runs the command and the request does not. A received error response is final. The handoff timer waits for the abort signal. |
| Asset ranges | Public RangeConfig defaults to MaxChunkBytes 2 MiB, ReadBufferBytes 256 KiB and MaxFullBodyBytes 0 (disabled). Keep public streaming and media behavior. Use port asset semantics for the Tauri scheme. Test seeking, partial reads and empty files. |
| Reuse of a window label | Decided: as in Tauri. `DestroyWindow` followed by `CreateWindow` with the same label on the main thread works with the backends of v0.5.0, which give the label free at once. The port keeps it until its loop has handled the end of the window. `CreateWindow` waits for that away from the owner thread. On the owner thread nobody else can turn the loop, so it returns `LabelBusyError`. It returns the same without waiting, on every thread, while `OnWindowDestroyed` reports the window that had the label. This also concerns a configured window whose label an application used and closed before `Run`: `Run` fails. The wait ends with an error when the loop ends or the window cannot be destroyed. The public packages have no error value for a label in use, only the text `window "x" already exists`, and every error here starts with it. `CheckLabelReuse` in `internal/desktopcontract` runs on both backends, `TestAdapterLabelAgain` on the port. |
| A closed window and refused addresses | One error for `Eval` and `LoadURL` on every system: `runtime: window is closed`. `SetTitle` and `SetSize` do nothing. `LoadURL` returns the parse error of the port for an address that is relative or malformed. The backends of v0.5.0 partly accept or only log it. `TestAdapterWindowPage`. |
| Windows that a page makes | Tauri has one registry, so these windows count for the end of the application, `OnWindowDestroyed` reports them, and `CreateWindow` refuses their label. `TestAdapterPageWindows`. |
| IPC policy | Looked up for each request, by the webview and its present window, never copied into a window. A window has it when it was made before `Run`, by a page or again under an old label. An unknown webview gets an error. A policy or `DisableIPC` without a connected gate is refused at construction, in `Configure` or at creation until step 7 connects one. `DisableIPC` given only to `CreateWindow` ends with that window. `TestAdapterWindowPolicy`. |
| `DisableIPC` in the configuration | Decided: the restriction belongs to the label. A window with the label of a configured window that has `DisableIPC` is blocked, whether a page or `CreateWindow` makes it. The options of a call can add the restriction and never take it away. The backends of v0.5.0 go by the options of the call alone, so a `CreateWindow` that leaves the option out gets access there and loses it here. An application that wants the access back removes `disableIpc` from that window in its configuration. A late `Configure` can exclude the label of an open window at once. A window that was made without IPC stays without it. `CheckConfiguredDisableIPC` in `internal/desktopcontract` runs on both backends. |
| Menu keys on Windows | Open until the owner has seen it. Tauri: with the focus in the page, the page gets the key of a menu item and the item is not reported. Gouri: the item is reported once, and the page gets the modifiers and all keyup events but no keydown of the key itself, so a page that handles the same key itself does not see it. `Options.MenuKeysFromPage` applies only to a current public Go menu bar. The first such bar enables the WebView2 callback. Menus installed directly through Tauri keep Tauri's page behavior. `attachMenuKeys` in `internal/desktopadapter/menukeys_windows.go` is the only place, and the translated layers stay as they are. `port/reference/menu-adapter` runs both positions. |
| Predefined menu items | As in Tauri, on every system: the item does its action natively and sends no event. The current Windows backend reports an event with the ID of the item and does nothing else. A disabled one becomes an ordinary disabled item with the same text. `TestAdapterMenuItems`. |
| Menu bars | A bar on screen changes when its menu changes. On Windows each window has a native menu of its own, because Windows destroys a bar with its window. `SetAsAppMenu` replaces the bars of all windows, also those with a menu of their own, as today. Linux shows menus, where the backend of v0.5.0 has none. `TestAdapterMenuPerWindow`. |
| Context menus | A popup needs a window (`ErrNoWindow`). A menu that is open as a context menu changes, is replaced or is destroyed only after it is closed, because the port refuses changes meanwhile. The call that asks for the change returns at once then. `TestAdapterMenuOpen`. |
| Tray icons | The events keep their names, fields and order. On Windows they have the place of the mouse and of the icon now, which the backend of v0.5.0 leaves out, and come in the order in which they happened. Each icon has a native menu of its own that follows the public one, also after `Menu.Destroy`. A hidden icon is made and then hidden, because Tauri has no option for it. On Linux an icon with a hook from `SetLinuxHook` belongs to the hook, and without one the port shows it, where the backend of v0.5.0 has none; the indicator keeps its first menu, so `SetMenu(nil)` empties it. `TestAdapterTray*`, `TestPortTray*`. |
| Images of tray icons | As today: PNG, JPEG and GIF, on macOS also what AppKit reads (as pixels, so a PDF loses its sharpness), and on Windows the stock icon of an application if there is none, which Tauri does not have. An image that cannot be read is an error on every system; the current macOS backend ignores it. `TestAdapterTray`, `TestStockTrayImage`, `TestTrayImageOfAppKit`. |
| Controls and queries of a window | `internal/desktopadapter/controller.go`. A method with a label finds the window that has it now, and an operation belongs to that window. It is done when the call returns, from any goroutine. Unknown labels, sizes, themes and flags have the error texts of the backends of v0.5.0. `CheckWindowControls` in `internal/desktopcontract` runs on both backends. |
| Queries before the first window | Monitors, the cursor and the activation policy need the event loop. The first such call on the main thread builds the application, so what `Configure` can still change after it is as after a first window. |
| `CloseWindow` | It asks as a click does, and the event loop handles it. The backends of v0.5.0 ask at once on the main thread. A window is still there when the call returns. |
| Errors of a window that is closed | The methods with a label return `window "x" not found`. The methods of a window that is closed return `runtime: window is closed`. The current getters of a window have no error and return zero, and the facade keeps that. |
| Icons | PNG and ICO, as in Tauri. The backends of v0.5.0 read what the library of their system reads. |
| `SetMinSize` | tao enlarges a window that is smaller than its new minimum. The backends of v0.5.0 leave that to the next resize. |
| DirectComposition | The port does not host WebView2 in it. `WindowComposition…` returns 0 and `CommitComposition` the error that a window without it has today. On Windows `NewApp` refuses `WithDirectComposition(true)` with an error that names it and is `ErrPortUnavailable`; elsewhere the option does nothing, as documented. Step 13 needs a decision about it. `TestPortRefusesDirectComposition`, `TestPortConstructors`. |
| Quit from the system | Decided: a departure from Tauri. AppKit asks `OnExitRequested` through `applicationShouldTerminate:` for the Quit item of the menu, Cmd+Q, the Dock and a logout, as the public contract says. tao does not implement that method, so in Tauri nobody can refuse there. After a yes AppKit ends the process: the port reports the windows that are left, and `Run` does not return. Inside a callback `terminate:` gives not even `RunEventExit`, so cleanup there is not promised. `TestDarwinTerminateHonoursExitRequested`, `TestShouldTerminate`. |
| `Run` after one turn | `Run` ends after its first turn if the loop was already told to exit in `RunIteration`, because tao keeps the exit code. Tauri does the same. No public method of `core.App` reaches it. |
| Answer of `OnReopen` | The callback runs, its answer has no effect. The event of Tauri comes when AppKit already has its answer. Without a callback the first window comes back, as today. `TestAdapterOpenAndReopen`. |
| Opened addresses | `OnOpenURLs` works on macOS, where Tauri has the event. On Windows and Linux nothing in the system calls it, as in v0.5.0; the application calls `DispatchOpenURLs` with what a second instance hands over. The pages get the same addresses as `gouri://open-urls`. `TestAdapterOpenAndReopen`. |
| Refusing to close | The application is asked before the page, once for each request, and the page hears `{"blocked": true}` if it refused. This is today's order; Tauri asks the page first. A page with a close listener keeps the window open and destroys it itself. `NativeWindow.Close` asks nobody. `TestAdapterCloseVeto`. |
| A callback that panics | The panic goes to the log under the name it has today, and the answer is to allow, so that a broken callback cannot make a window that nobody closes. Only `OnDownload` then refuses, as v0.5.0 did on Windows and Linux. In Tauri the panic ends the process. `TestAdapterCallbacksDoAnything`, `TestADownloadHookThatPanicsRefuses`. |
| Details of a navigation | wry says only the address. Subframe, new window and the kind of navigation, a failed load, the reason of a failed download and the end of a web process on Windows and Linux come through `wry.Extension`, which the three engines fill. |
| `OnWindowLiveResize` | macOS and Windows, as in v0.5.0, through `Native.LiveResize` of the adapter. Windows cannot tell a move from a resize before its end, so it tells about both. Linux has nothing that tells it. |
| Addresses that the port cannot read | Tauri lets such a navigation through without a question. The callback gets the text of the address and may refuse. `TestAdapterNavigation`. |
| New windows of a page | `OnNavigation` is asked. If it agrees, macOS and Linux open nothing and Windows opens the window of WebView2, all as today. Tauri refuses on every system without a handler. |
| Download and process handlers | They are connected only if the callback is set when the webview is made, because with a handler WebKit also saves files that it shows today. A callback set later through the lifecycle setter does not concern these two. |
| Downloads in a shared context | Decided for the public API: each window hears of its own downloads, as in v0.5.0, through `webkit_download_get_web_view` (`wry.Extension.OwnDownloads`, `TestOwnDownloads`). In Tauri the first webview of a data directory decides about the downloads of all, also after it has closed; the port does so without the extension. |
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
| Vibrancy | connected | not available, as today | not available, as today |
| Taskbar progress, badge, overlay icon | translated, no public name | translated, no public name | translated, no public name |
| Liquid glass, proxy of a webview, handed-over configuration | translated in [PR 260](https://github.com/choism4/gouri/pull/260), no public name | proxy translated, no public name | proxy translated, no public name |
| SetMenu, dialogs, IPC policy, bindings, schemes, `LoadHTML` | steps 6, 7, 8, 11 and 12 | same | same |

`TestAdapter…` in `internal/port/tauri` tries the connected ones for three systems in
memory. `TestPortRealWindows` in `internal/desktopadapter` opens real windows on the macOS
and Windows machines of the desktop jobs. Linux follows when `tauriruntimewry` has its
webview.

### Page URL and storage

Existing Gouri applications keep `gouri://localhost/` (and `http(s)://gouri.localhost`) so
storage, cookies, CSP, CORS, and permissions do not move unexpectedly. An application can
opt into Tauri's address so pages get what Tauri serves on each OS (`tauri://localhost` on
macOS, iOS and Linux; `http://tauri.localhost` or `https://tauri.localhost` with
`useHttpsScheme` on Windows and Android), together with storage, cookies, CORS, CSP,
policy origin rules, and the `tauri` custom scheme. Nothing in `pkg/core/interfaces.go`
changes.

**Setting (name and place)**

- `app.useTauriOrigin` (`bool`, JSON `"useTauriOrigin,omitempty"`, default `false`) on
  `core.AppConfig` (`pkg/core/config.go:586`), next to `withGlobalTauri` and
  `macOSPrivateApi`.
- `useHttpsScheme` (`bool`, JSON `"useHttpsScheme,omitempty"`, default `false`) on
  `core.WindowOptions` (`pkg/core/config.go:668`), matching Tauri's per-window field
  (already aliased in `pkg/migrate/tauri_aliases.go:135` and present on
  `tauriutils.WindowConfig`).
- Both config parsers call `DisallowUnknownFields()` (`pkg/core/config.go:486, 563`), so
  both fields live directly on `core.AppConfig` / `core.WindowOptions`.
- The comparison app (`e2e/parity/app/gouri.conf.json`) sets `"useTauriOrigin": true`,
  turning `M28` and `W10` into ordinary differences that must disappear.

**What `gouri migrate` writes**

- Leaves `app.useTauriOrigin` out, so a migrated application has the origin of Gouri. One that
  wants to keep the origin of Tauri, and with it the stored page data (WebKit/WebView2
  `localStorage`, IndexedDB, cookies on `tauri.localhost`), sets it to `true` by hand.
- Preserves each window's `useHttpsScheme` boolean rather than dropping it.
- Keeps Tauri origins (`tauri:`, `http://tauri.localhost`, `https://tauri.localhost`) in
  `app.security.csp` (`pkg/migrate/config.go:1063`) and skips `ensureGouriSchemeInCSP`
  (`pkg/migrate/config.go:887, 937`) when `useTauriOrigin` is `true`, so `gouri:` is not
  injected into migrated policies.
- Emits a warning only if the migrated configuration or CSP explicitly references
  `gouri://` or `gouri.localhost`.
- Note: matching the origin alone does not recover an existing Tauri profile unless the
  data store matches too (macOS bundle identifier, Windows user data folder; see
  `internal/port/wry/wkwebview/ORIGIN.md`).

> **Storage warning when enabling `app.useTauriOrigin` on an existing Gouri app:**
> Browser storage (`localStorage`, `sessionStorage`, IndexedDB, Cache API, cookies, service
> workers, and origin-scoped permissions) is partitioned by page origin. Turning
> `app.useTauriOrigin: true` on moves the app from `gouri://localhost` (or
> `http(s)://gouri.localhost`) to `tauri://localhost` (or `http(s)://tauri.localhost`), so
> the app opens with a new, empty origin. Existing data stored under the old origin is not
> deleted and not migrated automatically, and is not readable from the new origin. Turning
> the switch back off restores access to the old origin's data, not data written while it
> was enabled. On Windows and Android, changing a window's `useHttpsScheme` similarly
> switches between two separate origins (`http://tauri.localhost` and
> `https://tauri.localhost`). Existing Gouri apps with user data should leave
> `useTauriOrigin` off or migrate origin-scoped storage explicitly before enabling it.

**Already implemented in the translated layer**

- `internal/port/tauri/protocol/mod.go:121` — `Origin(scheme, useHTTPS, isWindowsOrAndroid)`
  computes `http(s)://<scheme>.localhost` or `<scheme>://localhost`.
- `internal/port/tauri/manager_mod.go:104-113` — `AppManager.AppURL(https)` returns
  `devUrl` in dev, `frontendDist` when it is a URL, or `protocol.Origin("tauri", https, ...)`.
- `internal/port/tauri/manager_mod.go:198-315` — `ConfiguredSecurityHeaders`, `GetAsset`,
  and `setCSP` attach security headers, CSP nonces/hashes, and isolation `default-src`
  via `FormatRealSchema` (`internal/port/tauri/pattern.go:143-156`).
- `internal/port/tauri/manager_webview.go:65-151, 348-401` — `initializationScripts`,
  `windowOrigin`, and `resolveURL` resolve `WebviewUrlApp` against `m.AppURL`, set
  `__TEMPLATE_protocol_scheme__`, and register `tauri` (`protocol.GetTauriResponse`,
  `internal/port/tauri/protocol/tauri.go:39`), `asset` (`protocol.GetAssetResponse`,
  `internal/port/tauri/protocol/asset.go:114`), isolation (`protocol.GetIsolationResponse`,
  `internal/port/tauri/protocol/isolation.go:64`), and `ipc` (`transport.Get()`) with the
  single computed `windowOrigin`.
- `internal/port/tauri/webview_mod.go:170, 330, 365, 414, 429-472` — `UseHTTPSScheme`,
  `IsLocalURL`, `localURL`, and `origin` map the active Tauri origin (plus `m.AppURL` and
  `<protocol>.localhost`) to `ipc.LocalOrigin()`.
- `internal/port/tauriruntimewry/lib_create.go:254` — passes
  `builder.WithHTTPSScheme(attributes.UseHTTPSScheme)` on Windows and Android.
- `internal/port/wry/webview2/mod.go:675-720` and `handlers.go:354-501` — select
  `httpOrHTTPS` from `platformAttributes.UseHTTPS`, register `<httpOrHTTPS>://<name>.localhost/*`
  filters, and translate URLs via `wry.ApplyURIWorkAround` / `IsWorkAroundURI` /
  `RevertURIWorkAround`. On macOS, iOS and Linux, WKWebView and WebKitGTK pass the scheme
  through without rewriting (`internal/port/wry/wkwebview/ORIGIN.md`).
- `internal/port/tauri/ipc/protocol.go:205-295` — `hasSenderOrigin`, `sameSenderOrigin`,
  `senderURL`, and `Authorize` corroborate the transport `Origin` against the committed
  main-frame native sender URL before calling `view.IsLocalURL` and `IPCPolicy.Authorize`.

**Places in `pkg/` and `internal/desktopadapter/` that fix `gouri://localhost` today**

- `internal/desktopadapter/config.go:18, 27-29, 244-275` (`appBaseURL`,
  `Settings.AppScheme`, `windowURL` — never emits `WebviewUrlApp` or `UseHTTPSScheme`).
- `internal/desktopadapter/assets.go:17` (`staticAssets` already backs `tauri://` with
  exact static lookup and no SPA shadowing).
- `internal/desktopadapter/publicassets/connect.go:49-51` (`Options.AppScheme()`).
- `pkg/ipc/policy.go:70-87` (`DefaultLocalOrigins` lists only `gouri://localhost` and
  `http(s)://gouri.localhost`).
- `pkg/ipc/direct_ipc.go:19, 177-207` (`extractDirectIPCPathSegment`) and
  `pkg/ipc/response_store.go:39, 444-478` (`ParseIPCResponseToken`).
- `pkg/ipc/bridge.js:8, 109-126, 264-275, 291` and
  `pkg/ipc/transport_codec.go:89-97, 222-232` (IPC, response-store, and binary base URLs;
  note that `gouri://` in `bridge.js:427`, `global_tauri.js:474`, `router.go:262`, and
  `tauri_internals.js:110, 120` is the JS `CustomEvent` channel prefix, not the page
  origin).
- `pkg/ipc/binary.go:21, 28, 152` and `pkg/protocol/router.go:165-287, 788-789`.
- `pkg/migrate/config.go:887, 937-985` (`ensureGouriSchemeInCSP`).

**What origin checks must refuse**

1. **Dual-origin union**: when `useTauriOrigin` is `true`, only the selected Tauri origin
   is local (refuse `gouri://localhost` and `http(s)://gouri.localhost`); when `false`,
   only the Gouri origin is local (refuse `tauri://localhost` and `http(s)://tauri.localhost`).
2. **Wrong OS scheme or HTTP downgrade**: on macOS, iOS and Linux, refuse
   `http(s)://tauri.localhost`. On Windows and Android, refuse `tauri://localhost` and
   refuse the unselected HTTP scheme (`https://tauri.localhost` when `useHttpsScheme` is
   `false`; `http://tauri.localhost` when `useHttpsScheme` is `true`).
3. **Ports and lookalike hosts**: refuse non-default ports (`tauri://localhost:1234`,
   `http://tauri.localhost:8080`), subdomains (`http://evil.tauri.localhost`), and
   suffix lookalikes (`http://tauri.localhost.evil.com`). Require exact host and port.
4. **Sender mismatch and opaque origins**: require `sameSenderOrigin` between native
   main-frame URL and transport `Origin`; refuse subframes, unattested unknown frames,
   `data:`, `blob:`, `about:srcdoc`, and `null`. Do not carry `about:blank` from
   `DefaultLocalOrigins` (`pkg/ipc/policy.go:84`) into `useTauriOrigin` mode for IPC
   authorization.
5. **Cross-scheme IPC/response/asset fallback**: refuse `gouri://__ipc__`,
   `gouri://__ipc_res__`, and `http(s)://gouri.localhost` when `useTauriOrigin` is `true`,
   and refuse `tauri://` / `http(s)://tauri.localhost` when `false`.
6. **Non-static backing or CORS reflection**: `tauri://` and `http(s)://tauri.localhost`
   serve only `staticAssets`, never a dev proxy or arbitrary file handler.
   `Access-Control-Allow-Origin` emits the single configured `windowOrigin` (never `*`,
   never echoing an untrusted `Origin` header).
7. **Silent scheme privilege leak**: custom schemes (`<name>://localhost` or
   `http(s)://<name>.localhost`) do not gain `tauri` asset or IPC access unless
   explicitly permitted by `RuntimeAuthority` and `IPCPolicy`.

## Pull request sequence and exit criteria

Each numbered step is a merge gate. Split the listed groups into independently revertible
pull requests, one per service or callback family. Repeat native changes separately for
macOS, Windows and Linux. Steps 13 and 14 were one change in the end; see the start of this document.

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
| 13 | Make the port the default, without a tag for the backend of v0.5.0. | Run the same matrix again on the default build. Publish decisions. |
| 14 | Delete the old native window, webview, event loop and registration implementations and the selection tag. Retain import-compatible wrappers and public services. | `TestAPIOfV050` compares the exported names with v0.5.0 and lists what went. Verify imports, interface checksum and a single backend per binary again. |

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
