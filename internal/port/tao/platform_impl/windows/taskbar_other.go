// SPDX-License-Identifier: Apache-2.0 OR MIT
//go:build !windows

package windows

// nativeSetSkipTaskbar is a no-op outside Windows.
func nativeSetSkipTaskbar(HWND, bool) error { return nil }
