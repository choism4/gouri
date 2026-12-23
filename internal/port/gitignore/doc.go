// Copyright (c) 2015 Andrew Gallant
// SPDX-License-Identifier: MIT
//
// Package gitignore is a standard-library-only Go translation of the gitignore
// matcher and glob compiler matching the exact crate versions resolved by
// tauri-cli 2.12.6 (Cargo.lock) and cargo-mobile2 0.22.5 (ignore = "0.4"):
//
//   - ignore 0.4.33 (src/gitignore.rs)
//   - globset 0.4.20 (src/glob.rs, src/lib.rs)
//
// This package has no build tags, zero external dependencies, and does not use
// cgo or regexp. Globs are parsed into the globset Token AST and compiled into
// a byte-level Thompson NFA matching globset's `(?-u)` regex semantics: one `?`
// or character class matches one byte, case folding is ASCII-only, empty
// alternations are dropped while retaining surrounding tokens, and alternatives
// share a single continuation state for O(states * len(path)) worst-case time
// and O(states) memory. Compilation uses an arena-backed singly-linked patch
// list so nested alternatives compile in O(tokens) time and memory.
//
// Fail-closed build limits:
//   - Generated regex AST nesting depth (counting outer wrappers, groups,
//     alternation, concatenation, repetition, and classes) above 100 returns
//     ErrRegexNestLimit from Build() and stops compiling further rules.
//   - Combined pre-compile cost above 10 MiB (1024 bytes per rule plus
//     per-operator weights measured at >= 2x ignore 0.4.33 / globset 0.4.20's
//     implied NFA bytes) returns ErrNFASizeLimit from Build() and stops
//     compiling further rules. Because Go does not link regex-automata, this
//     is a conservative upper bound verified against measured single-operator,
//     two-operator mixture, and randomized near-limit rule sets rather than an
//     exact simulation of regex-automata's byte layout; it refuses early on
//     very large sets (preserving existing files).
//   - Both errors cause Builder.Build() and New() to return an empty matcher
//     with zero rules, matching ignore 0.4.33 (src/gitignore.rs:103-117).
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
// Builder to treat `\` as a path separator and `X:/` (not drive-relative `X:`)
// as rooted in candidate paths and root paths (matching Rust on Windows).
package gitignore
