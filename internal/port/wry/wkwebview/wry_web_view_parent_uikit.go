// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view_parent.rs, iOS.

package wkwebview

// The UIView subclass has no additional selectors on iOS. The constructor
// exists upstream but ordinary injection uses the supplied UIView directly.
func newUIKitParent() Owned { return NewOwned(newWryWebViewParent()) }
