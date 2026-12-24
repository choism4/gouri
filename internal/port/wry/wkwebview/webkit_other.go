// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build !darwin

package wkwebview

// These are nil where there is no backend; tests put a fake in their place.
func nativeWebKit() webkit { return nil }
func nativeAppKit() appkit { return nil }
func nativeUIKit() uikit   { return nil }
