// Package linux implements Gouri's Pure Go (CGO_ENABLED=0) Linux desktop
// runtime over native GTK3 and WebKitGTK (4.1 and 4.0) using
// github.com/ebitengine/purego.
//
// No gcc, pkg-config, GTK development headers, or Cgo toolchain is required at
// build time. At runtime, the package resolves system libgtk-3 and
// libwebkit2gtk-4.1 (falling back to 4.0) via dynamic loading ([CoreLibrarySpecs],
// [WebKitCandidateGroups]).
//
// # Features
//
//   - Native gouri:// custom URI scheme registration with auto-CSP headers,
//     raw binary streaming, and loopback RFC 7233 HTTP 206 Range media support.
//   - Per-window DisableIPC and IPCPolicy enforcement, GTK3 native menus and
//     file/message dialogs, drag-and-drop, window state/monitor tracking,
//     navigation/download/load lifecycle hooks, and xvfb-compatible
//     --smoke-test verification.
//
// Application code normally constructs this runtime through
// [github.com/choism4/gouri/pkg/runtime.NewApp]. See
// https://choism4.github.io/gouri/ for Linux runtime and .deb/.AppImage docs.
package linux
