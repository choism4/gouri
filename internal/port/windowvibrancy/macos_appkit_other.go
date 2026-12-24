// SPDX-License-Identifier: Apache-2.0 OR MIT

//go:build !darwin || ios

package windowvibrancy

// NativeLiquidGlass is nil: only macOS has AppKit.
func NativeLiquidGlass() MacOSLiquidGlassSys { return nil }

// NativeVibrancy is nil: only macOS has AppKit.
func NativeVibrancy() MacOSVibrancySys { return nil }
