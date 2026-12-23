// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Go translation of the shared, platform-independent modules of muda 0.20.0.

// Package muda translates the platform-independent parts of muda 0.20.0:
// accelerators, menu IDs, events, icons, about metadata, items, predefined
// items, builders, menus, submenus, context menus, state cells, and snapshots.
//
// Platform backends (Windows, macOS, GTK) are later slices and implement the
// PlatformBackend, PlatformMenu, PlatformMenuItem, and PlatformIcon interfaces.
package muda
