// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/badge.rs.

package macos

// setBadgeLabel shows label on the Dock icon, nothing for nil.
func setBadgeLabel(label *string) { sys.AppSetDockBadgeLabel(label) }
