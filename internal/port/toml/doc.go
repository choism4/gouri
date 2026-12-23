// Copyright (c) Individual contributors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Package toml is a standard-library-only Go translation of the TOML parser,
// value model, ordered table, serde-style typed decoding rules, and serializer
// matching the exact crate versions resolved by tauri-cli 2.12.6 (Cargo.lock)
// and cargo-mobile2 0.22.5 (toml = { version = "1.0", features = ["preserve_order"] }):
//
//   - toml 1.0.6+spec-1.1.0 (feature: preserve_order)
//   - toml_parser 1.0.9+spec-1.1.0
//   - toml_datetime 1.0.0+spec-1.1.0
//   - toml_writer 1.0.6+spec-1.1.0
//
// This package has no build tags, zero external dependencies, and does not use
// cgo or regexp. It tracks toml 1.0.6+spec-1.1.0's behavior, including the
// TOML 1.1 features enabled by that crate (optional seconds in datetimes,
// trailing commas and newlines in inline tables, \xHH and \e escapes in basic
// strings), its ASCII bare-key restriction, and its recursion limit of 80.
// Float formatting breaks exact shortest-decimal ties away from zero to match
// Rust core::num::flt2dec.
//
// Go-only additions:
//   - Reflection-based Decode, Unmarshal, and Marshal in de.go.
//   - Omitted fields in a reused destination struct retain their existing values.
//
// Omissions:
//   - The optional `unbounded` feature flag (recursionLimit = 80 is always enforced).
//   - Custom serde Deserialize/Serialize visitors, tagged/untagged enums, and
//     flatten/alias/rename_all derive attributes (callers can adapt *Table/Entries).
//   - Full error display text parity on invalid inputs (on toml-test 1.5.0 UTF-8
//     failures, 68/353 full error displays match and 351/353 error lines match).
package toml
