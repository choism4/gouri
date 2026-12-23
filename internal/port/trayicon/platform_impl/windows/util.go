// Copyright 2022-2022 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tray-icon 0.25.1, src/platform_impl/windows/util.rs.
//
// Left out: get_window_long and set_window_long, which are Sys.GetWindowLongPtrW and SetWindowLongPtrW,
// and get_instance_handle, which is Sys.GetInstanceHandle.

package windows

import "unicode/utf16"

func encodeWide(s string) []uint16 { return append(utf16.Encode([]rune(s)), 0) }
