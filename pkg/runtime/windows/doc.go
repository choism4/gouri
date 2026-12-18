// Package windows implements Gouri's Pure Go (CGO_ENABLED=0) Windows desktop
// runtime over native Win32 APIs and Microsoft Edge WebView2 using pure-Go
// syscall COM vtables.
//
// No MSVC, MinGW, gcc, or Cgo toolchain is required at build time. At runtime,
// the package loads WebView2 dynamically and implements COM interfaces
// (ICoreWebView2, WebResourceRequested, WebMessageReceived,
// NavigationStarting, DownloadStarting, NewWindowRequested, and
// DirectComposition hosting) directly from Go.
//
// # Features
//
//   - Custom gouri:// scheme routing via WebResourceRequested and virtual host
//     mapping with auto-CSP delivery, RFC 7233 HTTP 206 Range responses, and
//     raw binary streaming.
//   - Per-window DisableIPC and IPCPolicy isolation, Win32 native menus with
//     accelerator tables, file/message dialogs, native drag-and-drop, DPI/focus
//     events, synchronous close-requested guards, and --smoke-test support.
//
// Application code normally constructs this runtime through
// [github.com/choism4/gouri/pkg/runtime.NewApp]. See
// https://choism4.github.io/gouri/ for Windows runtime and installer guides.
package windows
