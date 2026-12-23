// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

// Package tauricli is a Go translation of tauri-cli 2.12.6 mobile project setup
// (slice C1):
//   - src/helpers/template.rs -> helpers/template.go
//   - src/helpers/fs.rs       -> helpers/fs.go
//   - src/mobile/mod.rs       -> mobile/mod.go
//   - src/mobile/init.rs      -> mobile/init.go
//
// Android and iOS init/dev/build commands (src/mobile/android/* and
// src/mobile/ios/*) are later slices (C2-C7). No user-facing command is exposed.
package tauricli
