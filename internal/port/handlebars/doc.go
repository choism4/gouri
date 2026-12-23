// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT

// Package handlebars is a Go translation of the subset of handlebars 6.3.0
// (handlebars-rust) used by tauri-cli 2.12.6 mobile templates and
// src/mobile/init.rs.
//
// In Rust, all modules of a crate may mutually reference each other; Go forbids
// import cycles, so src/json/{value,path}.rs and src/helpers/helper_{if,each}.rs
// live in this single package while keeping one Go file per Rust file:
//   - src/support.rs            -> support.go
//   - src/error.rs              -> error.go
//   - src/json/value.rs         -> value.go
//   - src/json/path.rs          -> path.go
//   - src/context.rs            -> context.go
//   - src/template.rs           -> template.go
//   - src/helpers/mod.rs        -> helpers.go
//   - src/helpers/helper_if.rs  -> helper_if.go
//   - src/helpers/helper_each.rs -> helper_each.go
//   - src/render.rs             -> render.go
//   - src/registry.rs           -> registry.go
//
// Not translated (not used by any tauri-cli mobile template or init.rs):
// decorators, partials, raw blocks ({{{{raw}}}}), helper_log, helper_lookup,
// helper_raw, helper_with, helper_extras, scripting (rhai), string_helpers,
// dir_source, dev_mode, cli, and pest-specific grammar error formatting.
package handlebars
