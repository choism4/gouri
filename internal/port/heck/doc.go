// Copyright heck contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package heck is a Go translation of heck 0.5.0 (the case conversions used by
// tauri-cli 2.12.6 and cargo-mobile2 0.22.5).
//
// Translated files:
//   - src/lib.rs -> lib.go
//   - src/snake.rs -> snake.go
//   - src/lower_camel.rs -> lower_camel.go
//   - src/kebab.rs -> kebab.go
//   - src/title.rs -> title.go
//
// Not translated: shouty_kebab, shouty_snake, train, upper_camel
// (not called by tauri-cli mobile mod.rs/init.rs or the cargo-mobile2 subset).
package heck
