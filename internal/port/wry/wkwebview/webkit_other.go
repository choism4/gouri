// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build !darwin || ios

package wkwebview

// nativeWebKit and nativeAppKit are nil where there is no backend; tests put a fake in their place.
// Slice I4 adds the one for iOS.
func nativeWebKit() webkit { return nil }
func nativeAppKit() appkit { return nil }
