// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Translated from cargo-mobile2 0.22.5, src/lib.rs.
//
// Explicitly retired Rust-only M1 modules (no Go replacements invented here):
//   - build.rs (Rust build script; Go embeds templates via //go:embed all:)
//   - src/bin/cargo-{mobile,android,apple}.rs (Rust CLI binaries; Gouri uses cmd/gouri)
//   - src/dot_cargo.rs (Rust .cargo/config.toml generator; Go uses GOOS/GOARCH/CGO_ENABLED in M2/M3)
//   - src/update.rs (cargo-mobile2 self-update via crates.io/git)
//   - src/util/cargo.rs (cargo/rustup invocation; Go toolchain checks belong in M2/M3)

package cargomobile2

// Name mirrors cargo_mobile2::NAME.
const Name = "mobile"
