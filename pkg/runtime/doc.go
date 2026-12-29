// Package runtime provides Gouri's platform-neutral desktop application
// factory, functional configuration options, and OS main-thread dispatcher for
// Pure Go (CGO_ENABLED=0) desktop apps.
//
// # Cross-Platform Factory
//
// [NewApp] constructs a [github.com/choism4/gouri/pkg/core.App] backed by the
// target operating system's native Zero-Cgo WebView runtime:
//
//   - macOS (darwin): AppKit + WKWebView via ebitengine/purego ([github.com/choism4/gouri/pkg/runtime/darwin])
//   - Windows (windows): Win32 + WebView2 via pure-Go syscall COM vtables ([github.com/choism4/gouri/pkg/runtime/windows])
//   - Linux (linux): GTK3 + WebKitGTK 4.1 via ebitengine/purego ([github.com/choism4/gouri/pkg/runtime/linux])
//
// # Functional Options & Lifecycle Hooks
//
// Applications wire IPC, custom protocols, native menus, security policies,
// and 3-OS WebView hooks through [AppOption] helpers such as [WithRouter],
// [WithProtocolHandler], [WithAssetProvider], [WithIPCPolicy],
// [WithInitScript], [WithMenu], [WithMenuHandler], [WithAppMenu], [SetAppMenu], [WithOnMenuEvent], [OnMenuEvent],
// [WithOnNavigation],
// [AddTrayIcon], [WithOnTrayIconEvent], [OnTrayIconEvent],
// [WithOnPageLoad], [WithOnDownload], [WithOnWindowCloseRequested],
// [WithRunEvent], [WithOnExitRequested], [WithOnOpenURLs], [WithOnReopen], [WithDevMode], and
// [WithSmokeTest].
//
// # Main-Thread Dispatch
//
// Native GUI toolkits require UI operations on the OS main thread.
// [LockMainThread], [MainThreadDispatch], [MainThreadDispatchSync], and
// [MainThreadDispatcher] coordinate safe goroutine-to-UI-thread execution.
//
// The commands of a page run on goroutines of their own. [WithMainThreadCommands]
// names those that run on the main thread instead, one after the other.
//
// See https://choism4.github.io/gouri/ for runtime architecture and quickstart.
package runtime
