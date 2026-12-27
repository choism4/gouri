// Package migrate implements Gouri's automated Tauri v2 to Pure Go
// (CGO_ENABLED=0) migration toolkit used by "gouri migrate".
//
// It inspects an existing Rust Tauri project without rewriting the frontend
// web UI and generates a bootable Pure Go desktop backend:
//
//   - Config & overlay translation ([TranslateConfig], [TranslateConfigWithJSON]):
//     Parses tauri.conf.json / tauri.conf.json5 and platform overlays into
//     gouri.conf.json while reporting any unmapped keys.
//   - Capability sync ([ScanCapabilities], [SyncCapabilities]):
//     Copies the capability files Tauri reads, subfolders included, and carries
//     over app.security.capabilities and the declared application commands.
//   - Rust command & menu scanning ([ScanRustDir], [ScanRustMenus],
//     [ParseRustSource]): Extracts #[tauri::command] signatures, Rust structs,
//     and native menu definitions.
//   - Go code generation ([GenerateBackendGo], [GenerateMainGoWithConfig],
//     [BindMigratedStruct], [EnsureGoMod]): Emits Go bindings, legacy command
//     aliases, unit test scaffolds, and a bootable package main.
//   - Optional frontend shim ([ExtractCompatShim], [TauriCompatAliases]):
//     Unpacks @gouri-apps/tauri-compat. The native desktop bridge accepts
//     the original Tauri API and translated plugin packages directly.
//   - Hybrid detection ([DetectNativeEngineSignalsInDir]): Flags native C/Rust
//     domain engines suitable for Rung 2 purego.Dlopen cdylib bridging.
//
// See https://choism4.github.io/gouri/ for step-by-step Tauri v2 migration
// guides and public showcase repositories.
package migrate
