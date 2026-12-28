// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package serdejson implements serde_json conventions for Tauri. Parse uses
// float_roundtrip. Features selects the application's Value representation.
//
//   - Parse validates a whole document, retaining repeated Object.Pairs.
//     Generic converts that tree to Value semantics (last key wins).
//   - DecodeStruct skips unknown fields as IgnoredAny. Struct matches fields
//     on an already buffered object or positional sequence. MatchFields is
//     the lower-level matcher for types with their own defaults and aliases.
//   - ParseSelected follows nested struct fields and container elements
//     while skipping unknown members with IgnoredAny semantics.
//   - DecodeNamedStruct adds a struct name to sequence diagnostics.
//     Optional permits omission from a map. Default permits omission
//     from a map or sequence. Callers supply the actual defaults.
//   - Tagged selects an internally tagged variant from a Parse result.
//     Untagged tries decoders in order. VariantFields matches named struct
//     variants of an untagged enum. Use String to
//     require a string. A present null is distinct from a missing field.
//   - ValidateIgnoreOverflow checks syntax and strings while allowing large
//     exponents in a separate validation pass before typed decoding.
//   - Marshal returns JSON text. Use it directly for scripts and IPC.
//     A subsequent encoding/json.Marshal can escape HTML and line separators.
//
// Callers check every known field's type after parsing. For any wrong
// type the original source position is lost, and a later syntax error or
// duplicate field can take precedence. Buffered MatchFields also lacks
// positions for unknown and duplicate keys.
// DecodeStruct skips unknown top-level values but
// buffers each known value, including nested fields. Parse uses Value
// numbers. Enable ArbitraryPrecision to retain tokens for typed i128, u128
// and direct f32 rounding. Map keys carry the original text in either mode.
package serdejson
