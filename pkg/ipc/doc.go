// Package ipc implements Gouri's Pure Go (CGO_ENABLED=0) WebView-to-Go IPC
// router, reflection command binder, capability policy enforcement, typed
// streaming channels, raw binary registry, and TypeScript declaration generator.
//
// # Command Routing & Struct Binding
//
// [Router] dispatches frontend invoke calls (both native Gouri and Tauri v2
// plugin:<name>|<cmd> commands) to Go handlers. [BindStruct] reflects exported
// Go struct methods onto a [Router] with automatic camelCase/snake_case
// parameter decoding, context propagation, and error formatting. [GenerateDTS]
// emits matching TypeScript .d.ts definitions directly from bound Go structs.
//
// # Per-Window & Per-Origin Capabilities
//
// [IPCPolicy] enforces fail-closed, Tauri v2-compatible capability rules
// (CapabilityRule matching Windows, AllowedOrigins, AllowedCommands,
// DeniedCommands, DefaultDeny, and DisableIPCWindows) at both WebView bridge
// injection ([DocumentStartScripts]) and [Router] dispatch. Capability files in
// both JSON and TOML formats are supported alongside upstream Tauri permission
// sets.
//
// # Streaming Channels & Binary Payloads
//
//   - [BinaryRegistry] serves raw []byte payloads over gouri://*/binary/* so
//     large buffers flow straight into ArrayBuffer without JSON or base64 overhead.
//   - [Channel] provides typed server-to-frontend event streaming compatible with
//     Tauri v2 ipc.Channel<T>, including binary frames.
//   - Single-hop direct custom-scheme fetch IPC ([DirectIPCHost]) and
//     [ResponseStore] accelerate large payloads without JS string escaping.
//   - [BridgeScript] and [GlobalTauriScript] inject the Gouri IPC bridge and
//     optional window.__TAURI__ compatibility surface.
//
// See https://choism4.github.io/gouri/ for IPC and capability security guides.
package ipc
