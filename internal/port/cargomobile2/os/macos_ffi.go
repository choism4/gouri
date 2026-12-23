// Copyright cargo-mobile2 contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Placeholder documenting cargo-mobile2 0.22.5, src/os/macos/ffi.rs.
// Upstream declares CoreFoundation / LaunchServices externs
// (LSCopyDefaultApplicationURLForContentType, LSOpenFromURLSpec) to open an
// editor in the user's GUI session. Gouri stays CGO_ENABLED=0 and never opens
// windows from headless CLI setup; editor launch belongs outside M1.

package osutil
