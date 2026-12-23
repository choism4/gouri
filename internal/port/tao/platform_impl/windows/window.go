// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform_impl/windows/window.rs: the methods
// that go through WindowState, and position_on_monitor.

package windows

import (
	"fmt"
	"math"

	"github.com/choism4/gouri/internal/port/tao"
)

// Fullscreen is the tao::window::Fullscreen enum. Exclusive is set for
// Fullscreen::Exclusive; otherwise it is Fullscreen::Borderless with an optional
// monitor (0 is None).
type Fullscreen struct {
	Exclusive *VideoMode
	Monitor   MonitorHandle
}

func (f *Fullscreen) isExclusive() bool { return f != nil && f.Exclusive != nil }

func (f *Fullscreen) isBorderless() bool { return f != nil && f.Exclusive == nil }

func (f *Fullscreen) equal(o *Fullscreen) bool {
	if f == nil || o == nil {
		return f == o
	}
	if f.isExclusive() || o.isExclusive() {
		return f.isExclusive() && o.isExclusive() && f.Exclusive.Equal(o.Exclusive)
	}
	return f.Monitor == o.Monitor
}

// Hooks are the parts of a Window its owner supplies.
type Hooks struct {
	// ExecuteInThread is EventLoopThreadExecutor::execute_in_thread: it runs f on
	// the thread that owns the window, directly when already there.
	ExecuteInThread func(f func())
	// TaskbarMarkFullscreen is taskbar_mark_fullscreen (ITaskbarList2). It is a
	// hook until the COM slice lands.
	TaskbarMarkFullscreen func(hwnd HWND, fullscreen bool)
}

// Window is the state machine around one HWND. The HWND is owned by the caller,
// which also routes messages to the On... methods.
type Window struct {
	hwnd  HWND
	state WindowState
	hooks Hooks
}

// NewWindow wraps hwnd and brings it in line with flags. It is the WindowState
// part of InitData::create_window: hwnd must already have been created with
// flags.ToWindowStyles() and the owner must already route messages to the Window
// for it, so attach runs between construction and the first native call.
// extraStyle holds style bits to keep that no flag describes.
func NewWindow(hwnd HWND, flags WindowFlags, extraStyle uint32, hooks Hooks, attach func(*Window)) *Window {
	w := &Window{hwnd: hwnd, hooks: hooks}
	w.state.extraStyle = extraStyle
	if attach != nil {
		attach(w)
	}
	w.state.SetWindowFlags(hwnd, func(f *WindowFlags) { *f = flags })
	return w
}

// State returns the shared state.
func (w *Window) State() *WindowState { return &w.state }

func (w *Window) setFlag(flag WindowFlags, value bool) {
	w.hooks.ExecuteInThread(func() {
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(flag, value) })
	})
}

func (w *Window) hasFlag(flag WindowFlags) bool { return w.state.WindowFlags().Contains(flag) }

// SetVisible shows or hides the window.
func (w *Window) SetVisible(visible bool) { w.setFlag(Visible, visible) }

// SetFocusable sets whether the window can be activated.
func (w *Window) SetFocusable(focusable bool) { w.setFlag(Focusable, focusable) }

// SetResizable sets whether the user can resize the window.
func (w *Window) SetResizable(resizable bool) { w.setFlag(Resizable, resizable) }

// SetMinimizable enables the minimize button.
func (w *Window) SetMinimizable(minimizable bool) { w.setFlag(Minimizable, minimizable) }

// SetMaximizable enables the maximize button.
func (w *Window) SetMaximizable(maximizable bool) { w.setFlag(Maximizable, maximizable) }

// SetClosable enables the close button.
func (w *Window) SetClosable(closable bool) { w.setFlag(Closable, closable) }

// SetIgnoreCursorEvents makes the window transparent to the mouse.
func (w *Window) SetIgnoreCursorEvents(ignore bool) { w.setFlag(IgnoreCursorEvent, ignore) }

// SetMinimized minimizes or restores the window.
func (w *Window) SetMinimized(minimized bool) {
	isMinimized := w.IsMinimized()

	w.hooks.ExecuteInThread(func() {
		w.state.SetWindowFlagsInPlace(func(f *WindowFlags) { f.Set(Minimized, isMinimized) })
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) { f.Set(Minimized, minimized) })
	})
}

// SetMaximized maximizes or restores the window.
func (w *Window) SetMaximized(maximized bool) { w.setFlag(Maximized, maximized) }

// IsMaximized reports whether the window is maximized.
func (w *Window) IsMaximized() bool { return w.hasFlag(Maximized) }

// IsAlwaysOnTop reports whether the window stays above others.
func (w *Window) IsAlwaysOnTop() bool { return w.hasFlag(AlwaysOnTop) }

// IsMinimized reports whether the window is minimized.
func (w *Window) IsMinimized() bool { return sys.IsIconic(w.hwnd) }

// IsResizable reports whether the user can resize the window.
func (w *Window) IsResizable() bool { return w.hasFlag(Resizable) }

// IsMinimizable reports whether the minimize button is enabled.
func (w *Window) IsMinimizable() bool { return w.hasFlag(Minimizable) }

// IsMaximizable reports whether the maximize button is enabled.
func (w *Window) IsMaximizable() bool { return w.hasFlag(Maximizable) }

// IsClosable reports whether the close button is enabled.
func (w *Window) IsClosable() bool { return w.hasFlag(Closable) }

// IsDecorated reports whether the window has a native frame.
func (w *Window) IsDecorated() bool { return w.hasFlag(MarkerDecorations) }

// Fullscreen returns the fullscreen mode, nil for none.
func (w *Window) Fullscreen() *Fullscreen { return w.state.Fullscreen() }

// SetFullscreen enters, changes or (nil) leaves fullscreen.
//
// Upstream panics when the display mode cannot be changed. Here the previous
// fullscreen state is kept and the error is returned.
func (w *Window) SetFullscreen(fullscreen *Fullscreen) error {
	w.state.mu.Lock()
	oldFullscreen := w.state.fullscreen

	// Return if we already in the same fullscreen mode
	if oldFullscreen.equal(fullscreen) {
		w.state.mu.Unlock()
		return nil
	}
	// Return if saved Borderless(monitor) is the same as current monitor when requested fullscreen is Borderless(None)
	if oldFullscreen.isBorderless() && oldFullscreen.Monitor != 0 &&
		fullscreen.isBorderless() && fullscreen.Monitor == 0 &&
		oldFullscreen.Monitor == currentMonitor(w.hwnd) {
		w.state.mu.Unlock()
		return nil
	}

	w.state.fullscreen = fullscreen
	w.state.mu.Unlock()

	var err error
	w.hooks.ExecuteInThread(func() {
		if err = changeVideoMode(oldFullscreen, fullscreen); err != nil {
			w.state.mu.Lock()
			w.state.fullscreen = oldFullscreen
			w.state.mu.Unlock()
			return
		}

		// There are some scenarios where calling ChangeDisplaySettingsExW takes long
		// enough to execute that the DWM thinks our program has frozen and takes over
		// our program's window. When that happens, the SetWindowPos call below gets
		// eaten and the window doesn't get set to the proper fullscreen position.
		//
		// Calling PeekMessageW here notifies Windows that our process is still running
		// fine, taking control back from the DWM and ensuring that the SetWindowPos call
		// below goes through.
		sys.PeekMessageNoRemove()

		// Update window style
		w.state.SetWindowFlags(w.hwnd, func(f *WindowFlags) {
			f.Set(MarkerExclusiveFullscreen, fullscreen.isExclusive())
			f.Set(MarkerBorderlessFullscreen, fullscreen.isBorderless())
		})

		// Update window bounds
		if fullscreen != nil {
			// Save window bounds before entering fullscreen
			placement, _ := sys.GetWindowPlacement(w.hwnd)
			w.state.mu.Lock()
			w.state.savedWindow = &SavedWindow{Placement: placement}
			w.state.mu.Unlock()

			monitor := fullscreen.Monitor
			switch {
			case fullscreen.isExclusive():
				monitor = fullscreen.Exclusive.Monitor
			case monitor == 0:
				monitor = currentMonitor(w.hwnd)
			}

			position := monitor.Position()
			size := monitor.Size()

			sys.SetWindowPos(w.hwnd, 0, position.X, position.Y, int32(size.Width), int32(size.Height),
				SWP_ASYNCWINDOWPOS|SWP_NOZORDER)
			sys.InvalidateRgn(w.hwnd)
		} else {
			w.state.mu.Lock()
			saved := w.state.savedWindow
			w.state.savedWindow = nil
			w.state.mu.Unlock()
			if saved != nil {
				sys.SetWindowPlacement(w.hwnd, saved.Placement)
				sys.InvalidateRgn(w.hwnd)
			}
		}

		w.hooks.TaskbarMarkFullscreen(w.hwnd, fullscreen != nil)
	})
	return err
}

// changeVideoMode changes the video mode if we're transitioning to or from
// exclusive fullscreen.
func changeVideoMode(old, fullscreen *Fullscreen) error {
	var res int32
	switch {
	case fullscreen.isExclusive():
		mode := fullscreen.Exclusive
		res = sys.ChangeDisplaySettingsEx(mode.Monitor.nativeIdentifier(), &mode.NativeVideoMode, CDS_FULLSCREEN)
	case old.isExclusive():
		res = sys.ChangeDisplaySettingsEx(nil, nil, CDS_FULLSCREEN)
	default:
		return nil
	}
	if res != DISP_CHANGE_SUCCESSFUL {
		return fmt.Errorf("ChangeDisplaySettingsExW failed with code %d", res)
	}
	return nil
}

// SetDecorations shows or hides the native frame.
func (w *Window) SetDecorations(decorations bool) { w.setFlag(MarkerDecorations, decorations) }

// SetAlwaysOnBottom keeps the window below others.
func (w *Window) SetAlwaysOnBottom(alwaysOnBottom bool) { w.setFlag(AlwaysOnBottom, alwaysOnBottom) }

// SetAlwaysOnTop keeps the window above others.
func (w *Window) SetAlwaysOnTop(alwaysOnTop bool) { w.setFlag(AlwaysOnTop, alwaysOnTop) }

// SetRTL mirrors the window layout.
func (w *Window) SetRTL(rtl bool) { w.setFlag(RightToLeftLayout, rtl) }

// positionOnMonitor converts position to physical pixels with the scale factor of
// a monitor and returns it with its distance to the monitor's origin, or false if
// the monitor doesn't contain it.
func positionOnMonitor(position tao.Position, dpi uint32, origin tao.PhysicalPosition, size tao.PhysicalSize, frameThickness int32) (tao.PhysicalPosition, float64, bool) {
	p := position.ToPhysical(dpiToScaleFactor(dpi))
	x, y, width, height := origin.X, origin.Y, int32(size.Width), int32(size.Height)

	// Only the starting position x needs to be accounted
	if x <= p.X+frameThickness && p.X <= x+width && y <= p.Y && p.Y <= y+height {
		dx := float64(p.X-x) * float64(p.X-x)
		dy := float64(p.Y-y) * float64(p.Y-y)
		return p, math.Sqrt(dx + dy), true
	}
	return tao.PhysicalPosition{}, 0, false
}
