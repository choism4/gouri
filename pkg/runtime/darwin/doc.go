//go:build darwin

// Package darwin implements Gouri's Pure Go (CGO_ENABLED=0) macOS desktop
// runtime over native AppKit and WebKit (WKWebView) using
// github.com/ebitengine/purego.
//
// No Xcode, Objective-C compiler, or Cgo toolchain is required at build time.
// Dynamic calls into Cocoa (NSApplication, NSWindow, NSMenu,
// NSVisualEffectView vibrancy) and WebKit (WKWebView, WKURLSchemeHandler,
// WKScriptMessageHandler, WKNavigationDelegate, WKUIDelegate,
// WKDownloadDelegate) are marshaled through the Zero-Cgo Objective-C runtime
// bindings in [github.com/choism4/gouri/pkg/runtime/darwin/objc].
//
// # Features
//
//   - Native gouri:// custom URL scheme handling via WKURLSchemeHandler for
//     embedded assets, auto-CSP delivery, RFC 7233 HTTP 206 Range streaming,
//     and raw binary ArrayBuffer transfers.
//   - Per-window DisableIPC and IPCPolicy enforcement during document-start
//     script injection and message dispatch.
//   - Synchronous close-requested guards, native drag-and-drop
//     (tauri://drag-drop), monitor/DPI events, custom traffic-light positions,
//     macOS vibrancy, native menus, and headless --smoke-test verification.
//
// Application code normally constructs this runtime through
// [github.com/choism4/gouri/pkg/runtime.NewApp]. See
// https://choism4.github.io/gouri/ for platform notes and packaging guides.
package darwin
