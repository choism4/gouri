// SPDX-License-Identifier: Apache-2.0 OR MIT

package desktopadapter

import (
	"errors"
	"fmt"
	"math"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
)

var (
	_ plugin.FullWindowController      = pluginApp{}
	_ plugin.WindowStateController     = pluginApp{}
	_ plugin.WindowMetricsController   = pluginApp{}
	_ plugin.WindowGeometryController  = pluginApp{}
	_ plugin.WindowLifecycleController = pluginApp{}
	_ plugin.WindowFlagsController     = pluginApp{}
	_ plugin.WindowMonitorController   = pluginApp{}
	_ plugin.WindowChromeController    = pluginApp{}
	_ plugin.WindowThemeController     = pluginApp{}
	_ plugin.WebviewZoomController     = pluginApp{}
)

func (p pluginApp) byLabel(label string) (*tauri.Window, error) {
	p.adoptAll()
	p.mu.Lock()
	defer p.mu.Unlock()
	if w := p.window(label); w != nil && !w.closed && w.window != nil {
		return w.window, nil
	}
	return nil, fmt.Errorf("window %q not found", label)
}

func (p pluginApp) WindowExists(label string) bool { _, e := p.byLabel(label); return e == nil }

func (p pluginApp) ListWindows() []string {
	p.adoptAll()
	p.mu.Lock()
	defer p.mu.Unlock()
	labels := make([]string, 0, len(p.windows))
	for _, w := range p.windows {
		if w.window != nil && !w.closed {
			labels = append(labels, w.label)
		}
	}
	return labels
}

func (p pluginApp) apply(label string, action func(*tauri.Window) error) error {
	w, e := p.byLabel(label)
	if e != nil {
		return e
	}
	return action(w)
}

func (p pluginApp) query(label string, read func(*tauri.Window) (bool, error)) (bool, error) {
	w, e := p.byLabel(label)
	if e != nil {
		return false, e
	}
	return read(w)
}

func (p pluginApp) SetWindowTitle(label, title string) error {
	return p.apply(label, func(w *tauri.Window) error { return w.SetTitle(title) })
}

func (p pluginApp) ToggleMaximize(label string) error {
	w, e := p.byLabel(label)
	if e != nil {
		return e
	}
	yes, e := w.IsMaximized()
	if e != nil {
		return e
	}
	if yes {
		return w.Unmaximize()
	}
	return w.Maximize()
}

func (p pluginApp) SetCloseRequestedListener(label string, active bool) error {
	win, e := p.byLabel(label)
	if e != nil {
		return e
	}
	w := p.adopt(win)
	if w == nil {
		return ErrWindowClosed
	}
	if target, ok := any(w).(closeListener); ok {
		target.SetCloseListener(active)
		return nil
	}
	return errors.ErrUnsupported // step 9 owns the close veto
}

func (p pluginApp) SetWindowSize(label string, x, y int) error {
	if x <= 0 || y <= 0 || x > math.MaxInt32 || y > math.MaxInt32 {
		return errors.New("invalid window size")
	}
	return p.apply(label, func(w *tauri.Window) error { return w.SetSize(dpi.PhysicalSize{Width: uint32(x), Height: uint32(y)}) })
}

func (p pluginApp) SetWindowMinSize(label string, x, y int) error {
	if x < 0 || y < 0 || x > math.MaxInt32 || y > math.MaxInt32 {
		return errors.New("invalid minimum size")
	}
	var size dpi.Size
	if x != 0 || y != 0 {
		size = dpi.PhysicalSize{Width: uint32(x), Height: uint32(y)}
	}
	return p.apply(label, func(w *tauri.Window) error { return w.SetMinSize(size) })
}

func (p pluginApp) SetWindowPosition(label string, x, y int) error {
	if x < math.MinInt32 || y < math.MinInt32 || x > math.MaxInt32 || y > math.MaxInt32 {
		return errors.New("invalid window position")
	}
	return p.apply(label, func(w *tauri.Window) error { return w.SetPosition(dpi.PhysicalPosition{X: int32(x), Y: int32(y)}) })
}

func (p pluginApp) SetWindowTheme(label, theme string) error {
	var value *tauriutils.Theme
	if theme != "" {
		v := tauriutils.Theme(theme)
		value = &v
	}
	return p.apply(label, func(w *tauri.Window) error { return w.SetTheme(value) })
}

func (p pluginApp) SetWebviewZoom(label string, factor float64) error {
	win, e := p.byLabel(label)
	if e != nil {
		return e
	}
	if w := p.adopt(win); w != nil {
		if v := w.view(); v != nil {
			return v.SetZoom(factor)
		}
	}
	return ErrWindowClosed
}

func (p pluginApp) WindowOuterSize(label string) (int, int, error) {
	w, e := p.byLabel(label)
	if e != nil {
		return 0, 0, e
	}
	s, e := w.OuterSize()
	return int(s.Width), int(s.Height), e
}

func (p pluginApp) WindowOuterPosition(label string) (int, int, error) {
	w, e := p.byLabel(label)
	if e != nil {
		return 0, 0, e
	}
	s, e := w.OuterPosition()
	return int(s.X), int(s.Y), e
}

func (p pluginApp) WindowInnerPosition(label string) (int, int, error) {
	w, e := p.byLabel(label)
	if e != nil {
		return 0, 0, e
	}
	s, e := w.InnerPosition()
	return int(s.X), int(s.Y), e
}

// port is the application of the port, or nil before it is built.
func (p pluginApp) port() *tauri.App {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.native
}

func (p pluginApp) CursorPosition() (float64, float64, error) {
	native := p.port()
	if native == nil {
		return 0, 0, ErrWindowClosed
	}
	pos, e := native.CursorPosition()
	return pos.X, pos.Y, e
}

func pluginMonitor(m tauri.Monitor) core.MonitorInfo {
	return core.MonitorInfo{Name: m.Name, ScaleFactor: m.ScaleFactor,
		Position: core.MonitorPosition{X: int(m.Position.X), Y: int(m.Position.Y)}, Size: core.MonitorSize{Width: int(m.Size.Width), Height: int(m.Size.Height)},
		WorkArea: core.MonitorWorkArea{Position: core.MonitorPosition{X: int(m.WorkArea.Position.X), Y: int(m.WorkArea.Position.Y)}, Size: core.MonitorSize{Width: int(m.WorkArea.Size.Width), Height: int(m.WorkArea.Size.Height)}}}
}

func (p pluginApp) CurrentMonitor(label string) (*core.MonitorInfo, error) {
	w, e := p.byLabel(label)
	if e != nil {
		return nil, e
	}
	m, e := w.CurrentMonitor()
	if m == nil || e != nil {
		return nil, e
	}
	v := pluginMonitor(*m)
	return &v, nil
}

func (p pluginApp) PrimaryMonitor() (*core.MonitorInfo, error) {
	native := p.port()
	if native == nil {
		return nil, ErrWindowClosed
	}
	m, e := native.PrimaryMonitor()
	if m == nil || e != nil {
		return nil, e
	}
	v := pluginMonitor(tauri.MonitorFromRuntime(*m))
	return &v, nil
}

func (p pluginApp) MonitorFromPoint(x, y float64) (*core.MonitorInfo, error) {
	native := p.port()
	if native == nil {
		return nil, ErrWindowClosed
	}
	m, e := native.MonitorFromPoint(x, y)
	if m == nil || e != nil {
		return nil, e
	}
	v := pluginMonitor(tauri.MonitorFromRuntime(*m))
	return &v, nil
}

func (p pluginApp) AvailableMonitors() ([]core.MonitorInfo, error) {
	native := p.port()
	if native == nil {
		return nil, ErrWindowClosed
	}
	ms, e := native.AvailableMonitors()
	if e != nil {
		return nil, e
	}
	out := make([]core.MonitorInfo, len(ms))
	for i, m := range ms {
		out[i] = pluginMonitor(tauri.MonitorFromRuntime(m))
	}
	return out, nil
}

func (p pluginApp) ShowWindow(label string) error { return p.apply(label, (*tauri.Window).Show) }

func (p pluginApp) HideWindow(label string) error { return p.apply(label, (*tauri.Window).Hide) }

func (p pluginApp) CloseWindow(label string) error { return p.apply(label, (*tauri.Window).Close) }

func (p pluginApp) MinimizeWindow(label string) error {
	return p.apply(label, (*tauri.Window).Minimize)
}

func (p pluginApp) UnminimizeWindow(label string) error {
	return p.apply(label, (*tauri.Window).Unminimize)
}

func (p pluginApp) MaximizeWindow(label string) error {
	return p.apply(label, (*tauri.Window).Maximize)
}

func (p pluginApp) UnmaximizeWindow(label string) error {
	return p.apply(label, (*tauri.Window).Unmaximize)
}

func (p pluginApp) CenterWindow(label string) error { return p.apply(label, (*tauri.Window).Center) }

func (p pluginApp) StartDragging(label string) error {
	return p.apply(label, (*tauri.Window).StartDragging)
}

func (p pluginApp) FocusWindow(label string) error { return p.apply(label, (*tauri.Window).SetFocus) }

func (p pluginApp) IsWindowVisible(label string) (bool, error) {
	return p.query(label, (*tauri.Window).IsVisible)
}

func (p pluginApp) IsWindowMaximized(label string) (bool, error) {
	return p.query(label, (*tauri.Window).IsMaximized)
}

func (p pluginApp) IsWindowMinimized(label string) (bool, error) {
	return p.query(label, (*tauri.Window).IsMinimized)
}

func (p pluginApp) IsWindowFullscreen(label string) (bool, error) {
	return p.query(label, (*tauri.Window).IsFullscreen)
}

func (p pluginApp) IsWindowFocused(label string) (bool, error) {
	return p.query(label, (*tauri.Window).IsFocused)
}

func (p pluginApp) SetWindowAlwaysOnTop(label string, on bool) error {
	return p.apply(label, func(w *tauri.Window) error { return w.SetAlwaysOnTop(on) })
}

func (p pluginApp) SetWindowDecorations(label string, on bool) error {
	return p.apply(label, func(w *tauri.Window) error { return w.SetDecorations(on) })
}

func (p pluginApp) SetWindowResizable(label string, on bool) error {
	return p.apply(label, func(w *tauri.Window) error { return w.SetResizable(on) })
}

func (p pluginApp) SetWindowFullscreen(label string, on bool) error {
	return p.apply(label, func(w *tauri.Window) error { return w.SetFullscreen(on) })
}

func (p pluginApp) WindowFlag(label, flag string) (bool, error) {
	switch flag {
	case plugin.WindowFlagResizable:
		return p.query(label, (*tauri.Window).IsResizable)
	case plugin.WindowFlagDecorated:
		return p.query(label, (*tauri.Window).IsDecorated)
	case plugin.WindowFlagAlwaysOnTop:
		return p.query(label, (*tauri.Window).IsAlwaysOnTop)
	case plugin.WindowFlagMaximizable:
		return p.query(label, (*tauri.Window).IsMaximizable)
	case plugin.WindowFlagMinimizable:
		return p.query(label, (*tauri.Window).IsMinimizable)
	case plugin.WindowFlagClosable:
		return p.query(label, (*tauri.Window).IsClosable)
	case plugin.WindowFlagEnabled:
		return p.query(label, (*tauri.Window).IsEnabled)
	}
	return false, errors.ErrUnsupported
}

func (p pluginApp) SetWindowFlag(label, flag string, on bool) error {
	w, e := p.byLabel(label)
	if e != nil {
		return e
	}
	switch flag {
	case plugin.WindowFlagMaximizable:
		return w.SetMaximizable(on)
	case plugin.WindowFlagMinimizable:
		return w.SetMinimizable(on)
	case plugin.WindowFlagClosable:
		return w.SetClosable(on)
	case plugin.WindowFlagEnabled:
		return w.SetEnabled(on)
	case plugin.WindowFlagFocusable:
		return w.SetFocusable(on)
	case plugin.WindowFlagAlwaysOnBottom:
		return w.SetAlwaysOnBottom(on)
	case plugin.WindowFlagIgnoreCursorEvents:
		return w.SetIgnoreCursorEvents(on)
	case plugin.WindowFlagContentProtected:
		return w.SetContentProtected(on)
	case plugin.WindowFlagSkipTaskbar:
		return w.SetSkipTaskbar(on)
	case plugin.WindowFlagVisibleOnAllWorkspaces:
		return w.SetVisibleOnAllWorkspaces(on)
	}
	return errors.ErrUnsupported
}
