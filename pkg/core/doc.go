// Package core defines the locked platform-neutral contracts, configuration
// schema, WebView lifecycle hooks, and dynamic library resolution helpers for
// Gouri Pure Go (CGO_ENABLED=0) desktop applications.
//
// # Core Contracts
//
// [App], [Window], [WindowOptions], [AssetProvider], and [InvokeHandler] form
// the stable cross-platform boundary implemented by Gouri's Zero-Cgo OS
// runtimes (macOS AppKit/WKWebView, Windows Win32/WebView2, and Linux
// GTK3/WebKitGTK). WindowOptions supports declarative desktop chrome and
// security controls including DisableIPC, UserAgent, Vibrancy,
// TrafficLightPosition, TitleBarStyle, Decorations, AlwaysOnTop, SkipTaskbar,
// Transparent, Shadow, and Theme.
//
// # Configuration & Platform Overlays
//
// [Config], [LoadConfig], [LoadConfigForTarget], and [LoadConfigWithOverrides]
// parse gouri.conf.json together with OS-specific overlays
// (gouri.macos.conf.json, gouri.windows.conf.json, gouri.linux.conf.json) and
// CLI --config JSON merge patches, covering build hooks, app security/CSP,
// asset protocol scopes, window definitions, and bundle/installer targets.
//
// # WebView & App Hooks
//
// [NavigationHandler], [PageLoadHandler], and [DownloadHandler] expose uniform
// navigation filtering, page load lifecycle events, and download interception
// across all three desktop runtimes. [ResolveFramework] locates bundled C-ABI
// dynamic libraries for hybrid purego.Dlopen integrations.
//
// See https://choism4.github.io/gouri/ for architecture and configuration docs.
package core
