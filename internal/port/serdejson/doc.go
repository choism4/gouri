// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package serdejson implements the serde_json 1.0.154 conventions used by the
// port (float_roundtrip, without arbitrary_precision).
//
//   - Parse validates a whole document, retaining repeated Object.Pairs.
//     Generic converts that tree to Value semantics (last key wins).
//   - DecodeStruct skips unknown fields as IgnoredAny. Struct matches fields
//     on an already buffered object or positional sequence. MatchFields is
//     the lower-level matcher for types with their own defaults and aliases.
//   - Tagged selects an internally tagged variant from a Parse result.
//     Untagged tries decoders in order. VariantFields matches named struct
//     variants of an untagged enum. Use String to
//     require a string. A present null is distinct from a missing field.
//   - ValidateIgnoreOverflow checks syntax and strings while allowing large
//     exponents in a separate validation pass before typed decoding.
//   - Marshal returns JSON text. Use it directly for scripts and IPC.
//     A subsequent encoding/json.Marshal can escape HTML and line separators.
package serdejson
