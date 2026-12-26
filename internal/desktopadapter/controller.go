package desktopadapter

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
)

// The optional interfaces of pkg/core and the controller interfaces of pkg/plugin that an
// application has on every system. What only some systems have is in platform.go.
//
// An operation belongs to one NativeWindow. The method of App with a label finds the window that has
// the label now. Both wait until the owner thread has done the operation, as in the current backends.

// do runs f on the owner thread with the window of the port.
func (w *NativeWindow) do(f func(*tauri.Window) error) error {
	if w.live() == nil {
		return ErrWindowClosed
	}
	err := ErrWindowClosed
	if e := w.app.Call(func() {
		if window := w.live(); window != nil {
			err = f(window)
		}
	}); e != nil {
		return e
	}
	return err
}

// read is do for a question.
func read[T any](w *NativeWindow, f func(*tauri.Window) (T, error)) (v T, err error) {
	err = w.do(func(window *tauri.Window) error {
		var err error
		v, err = f(window)
		return err
	})
	return v, err
}

// open is the window with this label.
func (a *App) open(label string) (*NativeWindow, error) {
	a.adoptAll()
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.window(label); w != nil && !w.closed && w.window != nil {
		return w, nil
	}
	return nil, fmt.Errorf("window %q not found", label)
}

// target is open for the operations that take no label for the main window, or the first one.
func (a *App) target(label string) (*NativeWindow, error) {
	if label = strings.TrimSpace(label); label != "" {
		return a.open(label)
	}
	w, err := a.open(core.DefaultWindowLabel)
	if err != nil {
		if all := a.Windows(); len(all) > 0 {
			return all[0], nil
		}
	}
	return w, err
}

// window finds the entry for a label. It needs the lock.
func (a *App) window(label string) *NativeWindow {
	for _, w := range a.windows {
		if w.label == label {
			return w
		}
	}
	return nil
}

func (a *App) on(label string, f func(*NativeWindow) error) error {
	w, err := a.open(label)
	if err != nil {
		return err
	}
	return f(w)
}

func from[T any](a *App, label string, f func(*NativeWindow) (T, error)) (T, error) {
	w, err := a.open(label)
	if err != nil {
		var none T
		return none, err
	}
	return f(w)
}

// Windows are the open windows in the order of their creation.
func (a *App) Windows() []*NativeWindow {
	a.adoptAll()
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(a.windows), func(w *NativeWindow) bool { return w.closed || w.window == nil })
}

// ListWindows has the labels of Windows.
func (a *App) ListWindows() []string {
	all := a.Windows()
	labels := make([]string, len(all))
	for i, w := range all {
		labels[i] = w.label
	}
	return labels
}

func (a *App) WindowByLabel(label string) (*NativeWindow, bool) {
	w, err := a.open(label)
	return w, err == nil
}

func (a *App) WindowExists(label string) bool {
	_, ok := a.WindowByLabel(label)
	return ok
}

// DestroyWindow closes the window with this label without asking.
func (a *App) DestroyWindow(label string) error { return a.on(label, (*NativeWindow).Close) }

// SetCloseRequestedListener records whether a page of the window decides on closing it.
func (a *App) SetCloseRequestedListener(label string, active bool) error {
	return a.on(label, func(w *NativeWindow) error {
		w.SetCloseListener(active)
		return nil
	})
}

// RequestClose asks first, like a click of the user on the close button. The event loop handles it.
func (w *NativeWindow) RequestClose() error { return w.do((*tauri.Window).Close) }
func (a *App) CloseWindow(label string) error {
	return a.on(label, (*NativeWindow).RequestClose)
}

func (w *NativeWindow) Show() error              { return w.do((*tauri.Window).Show) }
func (a *App) ShowWindow(label string) error     { return a.on(label, (*NativeWindow).Show) }
func (w *NativeWindow) Hide() error              { return w.do((*tauri.Window).Hide) }
func (a *App) HideWindow(label string) error     { return a.on(label, (*NativeWindow).Hide) }
func (w *NativeWindow) IsVisible() (bool, error) { return read(w, (*tauri.Window).IsVisible) }
func (a *App) IsWindowVisible(label string) (bool, error) {
	return from(a, label, (*NativeWindow).IsVisible)
}

// Focus activates the window, but not in a smoke test, which leaves the keyboard to the user. A
// hidden or minimized window stays as it is, except with GTK, which shows it.
func (w *NativeWindow) Focus() error {
	return w.do(func(window *tauri.Window) error {
		if w.app.opts.Settings.SmokeTest {
			return nil
		}
		if w.app.opts.Settings.GOOS != "linux" {
			return window.SetFocus()
		}
		if err := errors.Join(window.Show(), window.SetFocus()); err != nil {
			return err
		}
		if view := w.view(); view != nil {
			return view.SetFocus()
		}
		return nil
	})
}
func (a *App) FocusWindow(label string) error { return a.on(label, (*NativeWindow).Focus) }

// IsFocused says whether the window is the active one. On Windows Tauri says no while the page has the keyboard,
// because WebView2 has a window of its own, and that is what a page gets from @tauri-apps/api.
func (w *NativeWindow) IsFocused() (bool, error) {
	return read(w, func(window *tauri.Window) (bool, error) {
		foreground := w.app.opts.Native.Foreground
		if foreground == nil {
			return window.IsFocused()
		}
		handle, err := w.toplevel(window)
		return err == nil && handle != 0 && foreground(handle), err
	})
}
func (a *App) IsWindowFocused(label string) (bool, error) {
	return from(a, label, (*NativeWindow).IsFocused)
}

func (w *NativeWindow) Minimize() error            { return w.do((*tauri.Window).Minimize) }
func (a *App) MinimizeWindow(label string) error   { return a.on(label, (*NativeWindow).Minimize) }
func (w *NativeWindow) Unminimize() error          { return w.do((*tauri.Window).Unminimize) }
func (a *App) UnminimizeWindow(label string) error { return a.on(label, (*NativeWindow).Unminimize) }
func (w *NativeWindow) IsMinimized() (bool, error) { return read(w, (*tauri.Window).IsMinimized) }
func (a *App) IsWindowMinimized(label string) (bool, error) {
	return from(a, label, (*NativeWindow).IsMinimized)
}

func (w *NativeWindow) Maximize() error            { return w.do((*tauri.Window).Maximize) }
func (a *App) MaximizeWindow(label string) error   { return a.on(label, (*NativeWindow).Maximize) }
func (w *NativeWindow) Unmaximize() error          { return w.do((*tauri.Window).Unmaximize) }
func (a *App) UnmaximizeWindow(label string) error { return a.on(label, (*NativeWindow).Unmaximize) }
func (w *NativeWindow) IsMaximized() (bool, error) { return read(w, (*tauri.Window).IsMaximized) }
func (a *App) IsWindowMaximized(label string) (bool, error) {
	return from(a, label, (*NativeWindow).IsMaximized)
}

func (w *NativeWindow) ToggleMaximize() error {
	return w.do(func(window *tauri.Window) error {
		maximized, err := window.IsMaximized()
		if err != nil {
			return err
		}
		if maximized {
			return window.Unmaximize()
		}
		return window.Maximize()
	})
}

// ToggleMaximize takes the main or first window for an empty label, and so does StartDragging.
func (a *App) ToggleMaximize(label string) error {
	w, err := a.target(label)
	if err != nil {
		return err
	}
	return w.ToggleMaximize()
}

func (w *NativeWindow) StartDragging() error { return w.do((*tauri.Window).StartDragging) }
func (a *App) StartDragging(label string) error {
	w, err := a.target(label)
	if err != nil {
		return err
	}
	return w.StartDragging()
}

func (w *NativeWindow) SetFullscreen(on bool) error {
	return w.do(func(window *tauri.Window) error { return window.SetFullscreen(on) })
}
func (a *App) SetWindowFullscreen(label string, on bool) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetFullscreen(on) })
}
func (w *NativeWindow) IsFullscreen() (bool, error) { return read(w, (*tauri.Window).IsFullscreen) }
func (a *App) IsWindowFullscreen(label string) (bool, error) {
	return from(a, label, (*NativeWindow).IsFullscreen)
}

func (w *NativeWindow) Title() (string, error)          { return read(w, (*tauri.Window).Title) }
func (a *App) WindowTitle(label string) (string, error) { return from(a, label, (*NativeWindow).Title) }
func (a *App) SetWindowTitle(label, title string) error {
	return a.on(label, func(w *NativeWindow) error {
		return w.do(func(window *tauri.Window) error { return window.SetTitle(title) })
	})
}

// Sizes and positions are in physical pixels.

func (w *NativeWindow) InnerSize() (width, height int, err error) {
	size, err := read(w, (*tauri.Window).InnerSize)
	return int(size.Width), int(size.Height), err
}

// WindowInnerSize is the size of the page.
func (a *App) WindowInnerSize(label string) (width, height int, err error) {
	return pairFrom(a, label, (*NativeWindow).InnerSize)
}

// OuterSize is the size with the frame. GTK knows the frame when the window has been shown, and until then tao says
// 0x0, so this is the size without one.
func (w *NativeWindow) OuterSize() (width, height int, err error) {
	size, err := read(w, (*tauri.Window).OuterSize)
	if err == nil && size.Width == 0 && size.Height == 0 {
		return w.InnerSize()
	}
	return int(size.Width), int(size.Height), err
}
func (a *App) WindowOuterSize(label string) (width, height int, err error) {
	return pairFrom(a, label, (*NativeWindow).OuterSize)
}

func (w *NativeWindow) InnerPosition() (x, y int, err error) {
	p, err := read(w, (*tauri.Window).InnerPosition)
	return int(p.X), int(p.Y), err
}
func (a *App) WindowInnerPosition(label string) (x, y int, err error) {
	return pairFrom(a, label, (*NativeWindow).InnerPosition)
}

func (w *NativeWindow) OuterPosition() (x, y int, err error) {
	p, err := read(w, (*tauri.Window).OuterPosition)
	return int(p.X), int(p.Y), err
}
func (a *App) WindowOuterPosition(label string) (x, y int, err error) {
	return pairFrom(a, label, (*NativeWindow).OuterPosition)
}

func pairFrom(a *App, label string, f func(*NativeWindow) (int, int, error)) (int, int, error) {
	w, err := a.open(label)
	if err != nil {
		return 0, 0, err
	}
	return f(w)
}

// SetWindowSize ignores a size that is not positive, as SetSize does.
func (a *App) SetWindowSize(label string, width, height int) error {
	return a.on(label, func(w *NativeWindow) error {
		size, ok := physicalSize(width, height)
		if !ok || width == 0 || height == 0 {
			return nil
		}
		return w.do(func(window *tauri.Window) error { return window.SetSize(size) })
	})
}

func physicalSize(width, height int) (dpi.PhysicalSize, bool) {
	ok := width >= 0 && height >= 0 && int64(width) <= math.MaxInt32 && int64(height) <= math.MaxInt32
	return dpi.PhysicalSize{Width: uint32(width), Height: uint32(height)}, ok
}

// SetMinSize limits the size of the page. Zero stands for no limit.
func (w *NativeWindow) SetMinSize(width, height int) error {
	size, ok := physicalSize(width, height)
	if !ok {
		return fmt.Errorf("%s: min size must be non-negative (%d, %d)", w.app.opts.Settings.GOOS, width, height)
	}
	return w.do(func(window *tauri.Window) error { return window.SetMinSize(size) })
}
func (a *App) SetWindowMinSize(label string, width, height int) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetMinSize(width, height) })
}

// SetPosition moves the outer edge of the window, from the top left corner of the main monitor.
func (w *NativeWindow) SetPosition(x, y int) error {
	p := dpi.PhysicalPosition{X: clamp(x), Y: clamp(y)}
	return w.do(func(window *tauri.Window) error { return window.SetPosition(p) })
}
func (a *App) SetWindowPosition(label string, x, y int) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetPosition(x, y) })
}

func clamp(v int) int32 { return int32(max(math.MinInt32, min(math.MaxInt32, int64(v)))) }

func (w *NativeWindow) Center() error          { return w.do((*tauri.Window).Center) }
func (a *App) CenterWindow(label string) error { return a.on(label, (*NativeWindow).Center) }

func (w *NativeWindow) ScaleFactor() (float64, error) { return read(w, (*tauri.Window).ScaleFactor) }

// WindowScaleFactor is the number of physical pixels for a logical one.
func (a *App) WindowScaleFactor(label string) (float64, error) {
	return from(a, label, (*NativeWindow).ScaleFactor)
}

func (w *NativeWindow) SetResizable(on bool) error {
	return w.do(func(window *tauri.Window) error { return window.SetResizable(on) })
}
func (a *App) SetWindowResizable(label string, on bool) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetResizable(on) })
}
func (w *NativeWindow) SetAlwaysOnTop(on bool) error {
	return w.do(func(window *tauri.Window) error { return window.SetAlwaysOnTop(on) })
}
func (a *App) SetWindowAlwaysOnTop(label string, on bool) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetAlwaysOnTop(on) })
}
func (w *NativeWindow) SetDecorations(on bool) error {
	return w.do(func(window *tauri.Window) error { return window.SetDecorations(on) })
}
func (a *App) SetWindowDecorations(label string, on bool) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetDecorations(on) })
}

// SetTheme takes "dark", "light", or nothing for the theme of the system.
func (w *NativeWindow) SetTheme(theme string) error {
	v, err := themeOf(w.app.opts.Settings.GOOS, theme)
	if err != nil {
		return err
	}
	return w.do(func(window *tauri.Window) error { return window.SetTheme(v) })
}
func (a *App) SetWindowTheme(label, theme string) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetTheme(theme) })
}

// themeOf knows what each current backend takes: macOS ignores an unknown name.
func themeOf(goos, theme string) (*tauriutils.Theme, error) {
	v := tauriutils.Theme(strings.ToLower(strings.TrimSpace(theme)))
	switch v {
	case tauriutils.ThemeDark, tauriutils.ThemeLight:
		return &v, nil
	case "":
		return nil, nil
	}
	switch {
	case goos == "linux":
		return nil, fmt.Errorf(`linux: invalid window theme %q (want "dark", "light", or "")`, theme)
	case goos == "windows" && v != "auto" && v != "system":
		return nil, fmt.Errorf(`windows: invalid window theme %q (want "dark", "light", "auto", "system", or "")`, theme)
	}
	return nil, nil
}

// Reload loads the page again. It does not wait for it.
func (w *NativeWindow) Reload() error {
	return w.do(func(*tauri.Window) error {
		if view := w.view(); view != nil {
			return view.Reload()
		}
		return ErrWindowClosed
	})
}
func (a *App) ReloadWindow(label string) error { return a.on(label, (*NativeWindow).Reload) }

// The flags of plugin.WindowFlagsController.

var flagGetters = map[string]func(*tauri.Window) (bool, error){
	"resizable":   (*tauri.Window).IsResizable,
	"decorated":   (*tauri.Window).IsDecorated,
	"alwaysOnTop": (*tauri.Window).IsAlwaysOnTop,
	"maximizable": (*tauri.Window).IsMaximizable,
	"minimizable": (*tauri.Window).IsMinimizable,
	"closable":    (*tauri.Window).IsClosable,
	"enabled":     (*tauri.Window).IsEnabled,
}

var flagSetters = map[string]func(*tauri.Window, bool) error{
	"maximizable":            (*tauri.Window).SetMaximizable,
	"minimizable":            (*tauri.Window).SetMinimizable,
	"closable":               (*tauri.Window).SetClosable,
	"enabled":                (*tauri.Window).SetEnabled,
	"focusable":              (*tauri.Window).SetFocusable,
	"alwaysOnBottom":         (*tauri.Window).SetAlwaysOnBottom,
	"ignoreCursorEvents":     (*tauri.Window).SetIgnoreCursorEvents,
	"contentProtected":       (*tauri.Window).SetContentProtected,
	"skipTaskbar":            (*tauri.Window).SetSkipTaskbar,
	"visibleOnAllWorkspaces": (*tauri.Window).SetVisibleOnAllWorkspaces,
}

// Flag reads a flag by the name that pkg/plugin gives it.
func (w *NativeWindow) Flag(flag string) (bool, error) {
	goos := w.app.opts.Settings.GOOS
	get := flagGetters[flag]
	if get == nil {
		return false, fmt.Errorf("%s: unknown window flag %q", goos, flag)
	}
	return read(w, func(window *tauri.Window) (bool, error) {
		// tao knows neither on Linux and always says yes.
		switch {
		case goos == "linux" && flag == "maximizable":
			return !w.noMaximize, nil
		case goos == "linux" && flag == "minimizable":
			return !w.noMinimize, nil
		}
		return get(window)
	})
}
func (a *App) WindowFlag(label, flag string) (bool, error) {
	return from(a, label, func(w *NativeWindow) (bool, error) { return w.Flag(flag) })
}

// SetFlag changes a flag. What the system cannot do is an error that wraps errors.ErrUnsupported,
// where tao says nothing.
func (w *NativeWindow) SetFlag(flag string, on bool) error {
	goos := w.app.opts.Settings.GOOS
	set := flagSetters[flag]
	if set == nil {
		return fmt.Errorf("%s: window flag %q has no setter", goos, flag)
	}
	return w.do(func(window *tauri.Window) error {
		switch {
		case goos == "windows" && flag == "visibleOnAllWorkspaces":
			if on {
				return fmt.Errorf("windows: a window cannot be shown on all virtual desktops: %w", errors.ErrUnsupported)
			}
			return nil // as every window is
		case goos == "linux" && flag == "contentProtected":
			if on {
				return fmt.Errorf("linux: no display server API excludes a window from capture: %w", errors.ErrUnsupported)
			}
			return nil
		case goos == "linux" && flag == "maximizable":
			return w.setButtons(window, !on, w.noMinimize)
		case goos == "linux" && flag == "minimizable":
			return w.setButtons(window, w.noMaximize, !on)
		case goos == "linux" && flag == "closable" && w.app.opts.Native.SetButtons != nil:
			// tao asks GTK for it later, and IsClosable says the old value until then.
			if err := w.setAllButtons(window, w.noMaximize, w.noMinimize, on); err != nil {
				return err
			}
			return set(window, on)
		}
		if err := set(window, on); err != nil || goos != "linux" {
			return err
		}
		if flag == "enabled" && on {
			// GTK takes the focus from the page of a window that is disabled and does not return it.
			if focused, err := window.IsFocused(); err != nil || !focused {
				return err
			}
			if view := w.view(); view != nil {
				return view.SetFocus()
			}
		}
		return nil
	})
}
func (a *App) SetWindowFlag(label, flag string, on bool) error {
	return a.on(label, func(w *NativeWindow) error { return w.SetFlag(flag, on) })
}

// The queries below need no window. They build the application, as they need its event loop.

func (a *App) ask(f func(*tauri.AppHandle) error) error {
	var err error
	if e := a.Call(func() {
		if err = a.build(); err != nil {
			return
		}
		a.mu.Lock()
		native := a.native
		a.mu.Unlock()
		err = f(native.Handle())
	}); e != nil {
		return e
	}
	return err
}

// CursorPosition is in physical pixels from the top left corner of the main monitor.
func (a *App) CursorPosition() (x, y float64, err error) {
	err = a.ask(func(h *tauri.AppHandle) error {
		p, err := h.CursorPosition()
		x, y = p.X, p.Y
		return err
	})
	return x, y, err
}

// CurrentMonitor is the monitor with the window, or the main one if the system does not know it.
func (a *App) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	w, err := a.target(label)
	if err != nil {
		return nil, err
	}
	m, err := read(w, (*tauri.Window).CurrentMonitor)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return a.PrimaryMonitor()
	}
	info := monitorInfo(tauriruntime.Monitor(*m))
	return &info, nil
}

// PrimaryMonitor is the first monitor if none is the main one, and nil if there is no monitor.
func (a *App) PrimaryMonitor() (info *core.MonitorInfo, err error) {
	err = a.ask(func(h *tauri.AppHandle) error {
		m, err := h.PrimaryMonitor()
		if err != nil {
			return err
		}
		if m == nil {
			all, err := h.AvailableMonitors()
			if err != nil || len(all) == 0 {
				return err
			}
			m = &all[0]
		}
		v := monitorInfo(*m)
		info = &v
		return nil
	})
	return info, err
}

func (a *App) AvailableMonitors() (monitors []core.MonitorInfo, err error) {
	err = a.ask(func(h *tauri.AppHandle) error {
		all, err := h.AvailableMonitors()
		monitors = make([]core.MonitorInfo, len(all))
		for i, m := range all {
			monitors[i] = monitorInfo(m)
		}
		return err
	})
	return monitors, err
}

// MonitorFromPoint is nil if no monitor has the point. The right and lower edge do not belong to a
// monitor.
func (a *App) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	all, err := a.AvailableMonitors()
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		left, top := float64(m.Position.X), float64(m.Position.Y)
		if x >= left && x < left+float64(m.Size.Width) && y >= top && y < top+float64(m.Size.Height) {
			return &m, nil
		}
	}
	return nil, nil
}

func monitorInfo(m tauriruntime.Monitor) core.MonitorInfo {
	position := func(p dpi.PhysicalPosition) core.MonitorPosition {
		return core.MonitorPosition{X: int(p.X), Y: int(p.Y)}
	}
	size := func(s dpi.PhysicalSize) core.MonitorSize {
		return core.MonitorSize{Width: int(s.Width), Height: int(s.Height)}
	}
	return core.MonitorInfo{
		Name:        m.Name,
		Position:    position(m.Position),
		Size:        size(m.Size),
		WorkArea:    core.MonitorWorkArea{Position: position(m.WorkArea.Position), Size: size(m.WorkArea.Size)},
		ScaleFactor: m.ScaleFactor,
	}
}
