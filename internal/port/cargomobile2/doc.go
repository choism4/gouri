// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package cargomobile2 is a Go translation of the subset of cargo-mobile2 0.22.5
// used by tauri-cli 2.12.6 src/mobile/mod.rs, src/mobile/init.rs, and the mobile
// template context structures.
//
// Translated files:
//   - src/opts.rs                 -> opts.go
//   - src/target.rs               -> target.go
//   - src/reserved_names/mod.rs   -> reserved_names/mod.go
//   - src/util/mod.rs             -> util/mod.go
//   - src/util/path.rs            -> util/path.go
//   - src/config/app/identifier.rs -> config/app/identifier.go
//   - src/config/app/name.rs      -> config/app/name.go
//   - src/config/app/lib_name.rs  -> config/app/lib_name.go
//   - src/config/app/raw.rs       -> config/app/raw.go
//   - src/config/app/mod.rs       -> config/app/mod.go
//   - src/android/target.rs       -> android/target.go
//   - src/android/config.rs       -> android/config.go
//   - src/apple/target.rs         -> apple/target.go
//   - src/apple/config/raw.rs     -> apple/config/raw.go
//   - src/apple/config/mod.rs     -> apple/config/mod.go
//   - src/os/mod.rs               -> os/mod.go (replace_path_separator)
//
// Not translated: adb, emulator, ndk, jnilibs, apk, aab, bundletool, device,
// teams, deps, system_profile, bicycle, templating, doctor, update, git, prompt,
// cli, ln, dot_cargo, bin/*.
package cargomobile2
