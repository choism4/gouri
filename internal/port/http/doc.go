// Copyright (c) 2017 http-rs authors
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go translation of the http crate, version 1.5.0 (locked by wry 0.57.4).

// Package http is the Go translation of Rust's http 1.5.0 crate used by wry,
// tauri-runtime-wry, and tauri.
//
// This package does not import or wrap net/http or net/url, whose parsing,
// canonicalization, and normalization rules differ from http 1.5.0.
// All files are untagged and use only the Go standard library.
//
// Items from http 1.5.0 intentionally left out:
//   - byte_str.rs / bytes::Bytes zero-copy storage (Go uses immutable string
//     and defensively copied []byte).
//   - convert.rs trait-plumbing modules (replaced by explicit typed functions).
//   - header/map.rs internal Robin Hood / FNV hash table, StandardHeader enum
//     fast-path, Danger state, Drain, Entry / OccupiedEntry / VacantEntry APIs,
//     and capacity preallocation hints. HeaderMap uses a Go map while enforcing
//     MAX_SIZE = 32768 (usable key limit 24576), reserve-before-lookup on both
//     insert and append, and per-key insertion order.
//   - method.rs InlineExtension / AllocatedExtension representation split
//     (same observable behavior via Go string).
//   - Rust trait plumbing (TryFrom, FromStr, AsRef, PartialOrd/Ord/Hash
//     overloads, From<Infallible>).
//   - HeaderMap <-> net/http.Header boundary helpers (kept in internal/port/wry
//     so this package never imports net/http or net/url).
//   - Request/Response HeaderMap::from_iter and HeaderMap index operator panic
//     helpers.
package http
