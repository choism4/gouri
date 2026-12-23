// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Package tauriutils translates the configuration, parsing, and platform
// helpers of tauri-utils 2.10.4 (plus the json5 0.4.1 and json-patch 4.2.0
// crates locked by tauri-cli 2.12.6 Cargo.lock) into pure Go using only the
// Go standard library and internal/port/toml.
//
// Pinned upstream crate versions and crates.io SHA-256 checksums:
//
//   - tauri-utils 2.10.4  (sha256: 28d1d33d4453c5df0bf1672dbc7ada69d8ed74f56a4316d964a4aa73d4ecd3ad)
//   - json5 0.4.1         (sha256: 96b0db21af676c1ce64250b5f40f3ce2cf27e4e47cb91ed91eb6fe9350b430c1)
//   - json-patch 4.2.0    (sha256: 7421438de105a0827e44fadd05377727847d717c80ce29a229f85fd04c427b72)
//   - toml 1.0.6+spec-1.1.0 via internal/port/toml (sha256: 399b1124a3c9e16766831c6bba21e50192572cdd98706ea114f9502509686ffc)
//
// Reference versions from tauri-cli 2.12.6 Cargo.lock for validated fields:
//
//   - serde_json 1.0.154  (float_roundtrip enabled)
//   - url 2.5.8
//   - semver 1.0.28
//   - uuid 1.11.0
//
// Scope notes:
//
//   - acl/ and build.go belong to other port slices and are not created here.
//     The small subset of acl types referenced by config.rs (Identifier,
//     Scopes, ACLValue, Capability, CapabilityRemote, PermissionEntry) is
//     defined inline in config_security.go until the acl slice lands.
//   - Files in this package carry no build tags and zero external Go
//     dependencies (CGO_ENABLED=0).
package tauriutils
