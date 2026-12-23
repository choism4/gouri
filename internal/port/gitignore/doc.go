// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Package gitignore is a standard-library-only Go translation of the gitignore
// matcher and glob compiler matching the exact crate versions resolved by
// tauri-cli 2.12.6 (Cargo.lock) and cargo-mobile2 0.22.5 (ignore = "0.4"):
//
//   - ignore 0.4.33 (src/gitignore.rs)
//   - globset 0.4.20 (src/glob.rs)
//
// This package has no build tags, zero external dependencies, and does not use
// cgo or regexp. Globs are parsed into the exact globset Token AST and matched
// with a memoized matcher (O(tokens * len(path)) worst case).
//
// Note on Windows separators: callers pass WindowsSeparators(true) on the
// Builder to treat `\` as a path separator in candidate paths and root paths
// (matching ignore on Windows).
package gitignore
