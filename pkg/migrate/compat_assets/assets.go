// Package compatassets embeds the @gouri-apps/tauri-compat package: a copy of
// js/@gouri-apps/tauri-compat that pkg/migrate's
// TestEmbeddedCompatMatchesCanonical keeps byte-identical to the canonical
// sources (go:embed cannot reach outside a package directory).
package compatassets

import "embed"

// Modules holds the ES modules (*.js), from which pkg/ipc builds
// window.__TAURI__.
//
//go:embed *.js
var Modules embed.FS

// Files holds everything a migrated app receives: the modules, their .d.ts
// declarations and package.json.
//
//go:embed *.js *.d.ts package.json
var Files embed.FS
