// Package plugin implements Gouri's built-in Pure Go (CGO_ENABLED=0) desktop
// plugins with Tauri v2-compatible IPC command names (plugin:<name>|<cmd>)
// across macOS, Windows, and Linux.
//
// # Built-In Core Plugins
//
// Register the core plugin suite on an [github.com/choism4/gouri/pkg/ipc.Router]
// with [RegisterAllOnRouter] or [BuiltinPlugins]:
//
//   - window & event: multi-window management, chrome/DPI/monitor controls,
//     synchronous close guards, and cross-window event.emit() / emitTo().
//   - opener: scheme-validated openUrl, openPath, and revealItemInDir
//     (@tauri-apps/plugin-opener compatible).
//   - fs: capability-scoped filesystem read/write/metadata operations plus
//     recursive, debounced, and immediate file watching.
//   - dialog, clipboard, shell, path, app, process, os: native 3-OS desktop
//     primitives (NSPasteboard/Win32/Wayland+X11 clipboard, native file/message
//     dialogs, OS base directories, and process/OS metadata).
//
// # Modular Plugin Subpackages
//
// Additional Zero-Cgo Tauri v2-compatible plugins live in focused subpackages:
//
//   - [github.com/choism4/gouri/pkg/plugin/autostart]
//   - [github.com/choism4/gouri/pkg/plugin/deep_link]
//   - [github.com/choism4/gouri/pkg/plugin/global_shortcut]
//   - [github.com/choism4/gouri/pkg/plugin/http]
//   - [github.com/choism4/gouri/pkg/plugin/log]
//   - [github.com/choism4/gouri/pkg/plugin/menu]
//   - [github.com/choism4/gouri/pkg/plugin/notification]
//   - [github.com/choism4/gouri/pkg/plugin/single_instance]
//   - [github.com/choism4/gouri/pkg/plugin/sql]
//   - [github.com/choism4/gouri/pkg/plugin/store]
//   - [github.com/choism4/gouri/pkg/plugin/tray]
//   - [github.com/choism4/gouri/pkg/plugin/updater] (Minisign Ed25519 verified)
//   - [github.com/choism4/gouri/pkg/plugin/upload]
//   - [github.com/choism4/gouri/pkg/plugin/window_state]
//
// See https://choism4.github.io/gouri/ for plugin configuration and JS/TS APIs.
package plugin
