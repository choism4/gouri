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
// cgo or regexp. Globs are parsed into the globset Token AST and compiled into
// a byte-level Thompson NFA matching globset's `(?-u)` regex semantics: one `?`
// or character class matches one byte, case folding is ASCII-only, empty
// alternations are dropped while retaining surrounding tokens, and alternatives
// share a single continuation state for O(states * len(path)) worst-case time
// and O(states) memory.
//
// Go-only additions:
//   - MatchedPathOrAnyParentsChecked returns ErrPathNotUnderRoot instead of panicking.
//   - Builder.WindowsSeparators(bool) accepts Windows separators as a parameter.
//   - Builder.AddReader accepts any io.Reader.
//
// Omissions:
//   - Global Git config / core.excludesfile discovery (ignore::Gitignore::global).
//   - Recursive directory walker and override/types layers (ignore::Walk, overrides, types).
//   - Multi-pattern GlobSet automaton and regex-string export (globset::GlobSet, Regex).
//   - Path-extension / literal-optimization fast paths (semantics match the NFA).
//
// Note on Windows separators: callers pass WindowsSeparators(true) on the
// Builder to treat `\` as a path separator and drive prefixes as rooted in
// candidate paths and root paths (matching ignore on Windows).
package gitignore
