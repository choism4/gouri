// Copyright (c) 2014 Alex Crichton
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
// cgo or regexp. It matches toml 1.0.6+spec-1.1.0's exact behavior, including
// TOML 1.1 features enabled by that crate (optional seconds in datetimes,
// trailing commas and newlines in inline tables, \xHH and \e escapes in basic
// strings) and its ASCII bare-key restriction.
package toml
