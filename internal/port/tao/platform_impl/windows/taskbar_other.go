// SPDX-License-Identifier: Apache-2.0 OR MIT
//go:build !windows

package windows

// defaultSkipTaskbar returns an empty Taskbar outside Windows (no-op).
func defaultSkipTaskbar() Taskbar { return Taskbar{} }
