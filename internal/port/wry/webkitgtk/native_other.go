//go:build !linux || android

// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream.

package webkitgtk

import "errors"

// Load fails: there is no WebKitGTK here.
func Load() error { return errors.New("webkitgtk: only on Linux") }
