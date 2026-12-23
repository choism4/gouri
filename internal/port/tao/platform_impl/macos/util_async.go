// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/macos/util/async.rs. MainThreadSafe is not
// needed: a Go function can hold anything.

package macos

import "log/slog"

// execAsync queues fn with a reference to the delegate of its own. It does not run fn if
// cancel has been called, or if the window has been closed by then. The latter departs from
// upstream on purpose: there the messages go to the closed window, and AppKit brings it back in fullscreen, with nobody left who could
// close it. See Departures in port/ARCHITECTURE.md.
func (d *WindowDelegate) execAsync(name string, fn func()) (cancel func(), err error) {
	self := sys.Retain(d.self)
	cancelled := false
	err = sys.ExecAsync(func() {
		defer sys.Release(self)
		defer recoverCallback(name)
		if !d.closed() && !cancelled {
			fn()
		}
	})
	if err != nil {
		sys.Release(self)
	}
	return func() { cancelled = true }, err
}

// toggleFullScreenAsync toggles native fullscreen from the main loop. `toggleFullScreen`
// is thread-safe, but our additional logic to account for window styles isn't.
func toggleFullScreenAsync(d *WindowDelegate, notFullscreen bool) (cancel func(), err error) {
	return d.execAsync("toggle_full_screen_async", func() {
		// `toggleFullScreen` doesn't work if the `StyleMask` is none, so we
		// set a normal style temporarily. The previous state will be
		// restored in `WindowDelegate::window_did_exit_fullscreen`.
		if notFullscreen {
			currMask := sys.WindowStyleMask(d.nsWindow)
			required := NSWindowStyleMaskTitled | NSWindowStyleMaskResizable
			if !currMask.Contains(required) {
				d.setStyleMask(required)
				d.savedStyleMask = &currMask
			}
		}
		// Window level must be restored from `CGShieldingWindowLevel()
		// + 1` back to normal in order for `toggleFullScreen` to do
		// anything
		sys.WindowSetLevel(d.nsWindow, 0)
		if d.closed() {
			return
		}
		sys.WindowToggleFullScreen(d.nsWindow)
	})
}

// setMaximizedAsync zooms the window from the main loop. `setMaximized` is not
// thread-safe.
func setMaximizedAsync(d *WindowDelegate, isZoomed, maximized bool) error {
	_, err := d.execAsync("set_maximized_async", func() {
		if !isZoomed {
			frame := sys.WindowFrame(d.nsWindow)
			d.standardFrame = &frame
		}
		d.maximized = maximized
		if d.fullscreen != nil {
			// Apply the requested state when native fullscreen ends.
			return
		}
		standardFrame := defaultStandardFrame
		if d.standardFrame != nil {
			standardFrame = *d.standardFrame
		}

		required := NSWindowStyleMaskResizable | NSWindowStyleMaskTitled
		if sys.WindowStyleMask(d.nsWindow).Contains(required) {
			if !d.closed() {
				sys.WindowZoom(d.nsWindow)
			}
			return
		}
		frame := standardFrame
		if maximized {
			screen := sys.MainScreen()
			if screen == 0 {
				slog.Error("tao: no screen to maximize the window on")
				return
			}
			frame = sys.ScreenVisibleFrame(screen)
			sys.Release(screen)
		}
		if !d.closed() {
			sys.WindowSetFrameDisplayAnimate(d.nsWindow, frame, false, true)
		}
	})
	return err
}
