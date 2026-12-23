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
// Items from http 1.5.0 intentionally left out or represented differently:
//   - byte_str.rs / bytes::Bytes zero-copy storage and zero-copy constructors
//     (Go uses immutable string and defensively copied []byte).
//   - convert.rs trait-plumbing modules and conversion macros (replaced by
//     explicit typed functions).
//   - header/map.rs internal Robin Hood / FNV hash table, StandardHeader enum
//     fast-path, Danger state, Drain, Entry / OccupiedEntry / VacantEntry APIs,
//     preallocation hints, generic value types (specialized to HeaderValue),
//     clear, keys/values/value iterators, mutable iteration, extend, map
//     equality, and consuming iteration. HeaderMap maintains a Vec<Bucket>-style slice with swap-remove
//     matching Rust's deterministic cross-key order, preserves repeated values
//     grouped in insertion order, reserves capacity before lookup at
//     MAX_SIZE = 32768 (usable key limit 24576), and provides SetFirst/SetFirstStr
//     for mutating the first value in place (like *map.get_mut(key)).
//   - header/name.rs public standard HeaderName constants, strict lowercase
//     parsing, and from_static panic checks.
//   - header/value.rs name-to-value and numeric conversions, and redacting
//     Debug formatting for sensitive values (do not assume Go %+v redacts).
//   - method.rs InlineExtension / AllocatedExtension representation split.
//   - uri static panic constructors and merged URI/Authority overloads.
//     PathAndQuery string comparisons use AsStr explicitly. URIBuilder retains
//     its receiver rather than consuming self (returned URI fields are value copies).
//   - request.rs convenience constructors (get/post/put/delete/head/options/
//     connect/patch/trace), builder ref accessors beyond HeadersMut, explicit
//     into_body/accessor methods, and Request/Response clone methods. Zero
//     values of Version, URI, Method, and StatusCode are not upstream defaults;
//     use constructors and typed setters with validated values.
//   - extensions.rs get_mut, get_or_insert variants, remove, clear, is_empty,
//     len, extend, per-value Clone (Clone copies only the type map), and
//     Rust Clone/Send/Sync bounds on extension values.
//   - error.rs uses Go Unwrap instead of Rust Error::source delegation; header
//     errors use sentinel values (the exported InvalidHeaderName struct is not
//     returned); InvalidURIParts adds Unwrap. Debug/panic strings are not
//     generally reproduced.
//   - Rust trait plumbing (TryFrom, FromStr, AsRef, PartialOrd/Ord/Hash
//     overloads, From<Infallible>), HeaderMap::from_iter, and index-operator
//     panic helpers.
//   - Go-only additions: IsValid helpers, MustParseHeaderName, *Str lookup
//     helpers, nil-receiver safety, mutable package variables standing in for
//     constants, and explicit typed setter variants.
//   - HeaderMap <-> net/http.Header boundary helpers live in internal/port/wry
//     so this package never imports net/http or net/url.
package http
