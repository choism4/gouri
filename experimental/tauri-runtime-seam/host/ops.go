//go:build darwin || windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/choism4/gouri/pkg/core"
)

// nativeApp is the part of the darwin and windows App used here. Both satisfy it
// through appAdapter, which adds the few calls whose shape differs per OS.
type nativeApp interface {
	core.MonitorProvider
	Run() error
	Quit()
	DispatchMainAsync(fn func())
	CreateWindow(opts core.WindowOptions) (core.Window, error)
	ListWindows() []string
	DestroyWindow(label string) error
	ShowWindow(label string) error
	HideWindow(label string) error
	FocusWindow(label string) error
	CenterWindow(label string) error
	MinimizeWindow(label string) error
	UnminimizeWindow(label string) error
	MaximizeWindow(label string) error
	UnmaximizeWindow(label string) error
	StartDragging(label string) error
	ReloadWindow(label string) error
	SetWindowTitle(label, title string) error
	SetWindowTheme(label, theme string) error
	SetWindowSize(label string, width, height int) error
	SetWindowMinSize(label string, width, height int) error
	SetWindowPosition(label string, x, y int) error
	SetWindowResizable(label string, on bool) error
	SetWindowDecorations(label string, on bool) error
	SetWindowAlwaysOnTop(label string, on bool) error
	SetWindowFullscreen(label string, on bool) error
	SetWindowBackgroundColor(label string, r, g, b, a float64) error
	SetWindowFlag(label, flag string, on bool) error
	WindowFlag(label, flag string) (bool, error)
	IsWindowFullscreen(label string) (bool, error)
	IsWindowMinimized(label string) (bool, error)
	IsWindowMaximized(label string) (bool, error)
	IsWindowFocused(label string) (bool, error)
	IsWindowVisible(label string) (bool, error)
	WindowTitle(label string) (string, error)
	WindowTheme(label string) (string, error)
	WindowURL(label string) (string, error)
	WindowScaleFactor(label string) (float64, error)
	WindowInnerSize(label string) (int, int, error)
	WindowOuterSize(label string) (int, int, error)
	WindowInnerPosition(label string) (int, int, error)
	WindowOuterPosition(label string) (int, int, error)
	CursorPosition() (float64, float64, error)
	WindowNativeHandle(label string) uintptr

	window(label string) (core.Window, bool)
	registerScheme(scheme string, start func(schemeTask))
	setZoom(label string, factor float64) error
	setIcon(label string, rgba []byte, width, height int) error
	setActivationPolicy(policy int) error
	setAppHidden(hidden bool) error
	// nativeWebview returns what with_webview needs, or zeros until it exists.
	nativeWebview(label string) (webview, owner uintptr)
}

type operation struct {
	Op       string             `json:"op"`
	Label    string             `json:"label"`
	Text     string             `json:"text"`
	On       bool               `json:"on"`
	X        float64            `json:"x"`
	Y        float64            `json:"y"`
	Logical  bool               `json:"logical"`
	Color    [4]float64         `json:"color"`
	RGBA     []uint16           `json:"rgba"` // not []byte: that would decode base64
	Options  core.WindowOptions `json:"options"`
	Flags    map[string]bool    `json:"flags"`
	Position *core.Position     `json:"position"`
	Max      bool               `json:"maximized"`
	Scripts  []string           `json:"scripts"`
	Schemes  []string           `json:"schemes"`
}

type pair map[string]any

func xy[N int | float64](x, y N, err error) (any, error) { return pair{"x": x, "y": y}, err }
func wh(width, height int, err error) (any, error) {
	return pair{"width": width, "height": height}, err
}
func value[V any](v V, err error) (any, error) { return v, err }

// perform runs one operation for Rust, on the main thread.
func (h *host) perform(raw []byte) ([]byte, error) {
	if tid := currentThreadID(); tid != h.mainTID {
		return nil, fmt.Errorf("host call on thread %d, main is %d", tid, h.mainTID)
	}
	var op operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return nil, err
	}
	result, err := h.dispatch(op)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (h *host) dispatch(op operation) (any, error) {
	app, label := h.app, op.Label
	switch op.Op {
	case "create_window":
		return h.createWindow(op)
	case "destroy":
		return nil, app.DestroyWindow(label)
	case "quit":
		h.stopping.Store(true)
		app.Quit()
		return nil, nil
	case "show":
		return nil, app.ShowWindow(label)
	case "hide":
		return nil, app.HideWindow(label)
	case "focus":
		return nil, app.FocusWindow(label)
	case "center":
		return nil, app.CenterWindow(label)
	case "minimize":
		return nil, app.MinimizeWindow(label)
	case "unminimize":
		return nil, app.UnminimizeWindow(label)
	case "maximize":
		return nil, app.MaximizeWindow(label)
	case "unmaximize":
		return nil, app.UnmaximizeWindow(label)
	case "start_dragging":
		return nil, app.StartDragging(label)
	case "reload":
		return nil, app.ReloadWindow(label)
	case "set_title":
		return nil, app.SetWindowTitle(label, op.Text)
	case "set_theme":
		return nil, app.SetWindowTheme(label, op.Text)
	case "set_app_theme":
		var errs []error
		for _, l := range app.ListWindows() {
			errs = append(errs, app.SetWindowTheme(l, op.Text))
		}
		return nil, errors.Join(errs...)
	case "set_size", "set_min_size", "set_position":
		x, y, err := h.physical(op)
		if err != nil {
			return nil, err
		}
		switch op.Op {
		case "set_size":
			return nil, app.SetWindowSize(label, x, y)
		case "set_min_size":
			return nil, app.SetWindowMinSize(label, x, y)
		}
		return nil, app.SetWindowPosition(label, x, y)
	case "set_resizable":
		return nil, app.SetWindowResizable(label, op.On)
	case "set_decorations":
		return nil, app.SetWindowDecorations(label, op.On)
	case "set_always_on_top":
		return nil, app.SetWindowAlwaysOnTop(label, op.On)
	case "set_fullscreen":
		return nil, app.SetWindowFullscreen(label, op.On)
	case "set_flag":
		return nil, app.SetWindowFlag(label, op.Text, op.On)
	case "set_background_color":
		return nil, app.SetWindowBackgroundColor(label, op.Color[0], op.Color[1], op.Color[2], op.Color[3])
	case "set_zoom":
		return nil, app.setZoom(label, op.X)
	case "set_icon":
		rgba := make([]byte, len(op.RGBA))
		for i, v := range op.RGBA {
			rgba[i] = byte(v)
		}
		return nil, app.setIcon(label, rgba, int(op.X), int(op.Y))
	case "set_activation_policy":
		return nil, app.setActivationPolicy(int(op.X))
	case "show_app":
		return nil, app.setAppHidden(false)
	case "hide_app":
		return nil, app.setAppHidden(true)
	case "get_flag":
		return value(app.WindowFlag(label, op.Text))
	case "is_fullscreen":
		return value(app.IsWindowFullscreen(label))
	case "is_minimized":
		return value(app.IsWindowMinimized(label))
	case "is_maximized":
		return value(app.IsWindowMaximized(label))
	case "is_focused":
		return value(app.IsWindowFocused(label))
	case "is_visible":
		return value(app.IsWindowVisible(label))
	case "title":
		return value(app.WindowTitle(label))
	case "theme":
		return value(app.WindowTheme(label))
	case "url":
		return value(app.WindowURL(label))
	case "scale_factor":
		return value(app.WindowScaleFactor(label))
	case "inner_size":
		return wh(app.WindowInnerSize(label))
	case "outer_size":
		return wh(app.WindowOuterSize(label))
	case "inner_position":
		return xy(app.WindowInnerPosition(label))
	case "outer_position":
		return xy(app.WindowOuterPosition(label))
	case "cursor_position":
		return xy(app.CursorPosition())
	case "current_monitor":
		return value(app.CurrentMonitor(label))
	case "primary_monitor":
		return value(app.PrimaryMonitor())
	case "monitor_from_point":
		return value(app.MonitorFromPoint(op.X, op.Y))
	case "available_monitors":
		return value(app.AvailableMonitors())
	case "window_handle":
		handle := app.WindowNativeHandle(label)
		if handle == 0 {
			return nil, fmt.Errorf("window %q not found", label)
		}
		return handle, nil
	case "native_webview":
		if _, ok := app.window(label); !ok {
			return nil, fmt.Errorf("window %q not found", label)
		}
		webview, owner := app.nativeWebview(label)
		return pair{"webview": webview, "owner": owner}, nil
	case "eval", "navigate":
		w, ok := app.window(label)
		if !ok {
			return nil, fmt.Errorf("window %q not found", label)
		}
		if op.Op == "eval" {
			return nil, w.Eval(op.Text)
		}
		return nil, w.LoadURL(op.Text)
	}
	return nil, fmt.Errorf("operation %q is not implemented by the Go host", op.Op)
}

func (h *host) physical(op operation) (int, int, error) {
	scale := 1.0
	if op.Logical {
		s, err := h.app.WindowScaleFactor(op.Label)
		if err != nil {
			return 0, 0, err
		}
		scale = s
	}
	return int(math.Round(op.X * scale)), int(math.Round(op.Y * scale)), nil
}

func (h *host) createWindow(op operation) (any, error) {
	for _, scheme := range op.Schemes {
		if !h.schemes[scheme] {
			h.schemes[scheme] = true
			h.app.registerScheme(scheme, func(task schemeTask) { h.startScheme(scheme, task) })
		}
	}
	opts := op.Options
	opts.InitScripts = op.Scripts
	// Tauri's own IPC scripts and protocols serve the page; Gouri's bridge stays out.
	opts.DisableIPC = true
	visible := opts.IsVisible()
	if op.Position != nil {
		hidden := false
		opts.Visible = &hidden // place it before the first frame
	}
	if _, err := h.app.CreateWindow(opts); err != nil {
		return nil, err
	}
	var errs []error
	if op.Position != nil {
		errs = append(errs, func() error {
			x, y, err := h.physical(operation{Label: opts.Label, X: op.Position.X, Y: op.Position.Y, Logical: true})
			if err != nil {
				return err
			}
			return h.app.SetWindowPosition(opts.Label, x, y)
		}())
		if visible {
			errs = append(errs, h.app.ShowWindow(opts.Label))
		}
	}
	for flag, on := range op.Flags {
		errs = append(errs, h.app.SetWindowFlag(opts.Label, flag, on))
	}
	if op.Max {
		errs = append(errs, h.app.MaximizeWindow(opts.Label))
	}
	if err := errors.Join(errs...); err != nil {
		_ = h.app.DestroyWindow(opts.Label)
		return nil, err
	}
	return pair{"handle": h.app.WindowNativeHandle(opts.Label)}, nil
}
