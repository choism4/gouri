package plugin_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type extendedWindowMock struct {
	exists      map[string]bool
	minimized   map[string]bool
	maximized   map[string]bool
	fullscreen  map[string]bool
	focused     map[string]bool
	resizable   map[string]bool
	centered    []string
	minWidth    map[string]int
	minHeight   map[string]int
	theme       map[string]string
	alwaysOnTop map[string]bool
	decorations map[string]bool
	zoom        map[string]float64
	innerW      int
	innerH      int
	outerW      int
	outerH      int
	innerX      int
	innerY      int
	outerX      int
	outerY      int
	scale       float64
}

func newExtendedWindowMock(labels ...string) *extendedWindowMock {
	m := &extendedWindowMock{
		exists:      make(map[string]bool),
		minimized:   make(map[string]bool),
		maximized:   make(map[string]bool),
		fullscreen:  make(map[string]bool),
		focused:     make(map[string]bool),
		resizable:   make(map[string]bool),
		minWidth:    make(map[string]int),
		minHeight:   make(map[string]int),
		theme:       make(map[string]string),
		alwaysOnTop: make(map[string]bool),
		decorations: make(map[string]bool),
		zoom:        make(map[string]float64),
		innerW:      1024,
		innerH:      768,
		outerW:      1024,
		outerH:      796,
		innerX:      100,
		innerY:      200,
		outerX:      100,
		outerY:      172,
		scale:       2.0,
	}
	for _, lbl := range labels {
		m.exists[lbl] = true
		m.focused[lbl] = true
		m.resizable[lbl] = true
	}
	return m
}

func (m *extendedWindowMock) check(label string) error {
	if !m.exists[label] {
		return fmt.Errorf("window %q not found", label)
	}
	return nil
}

func (m *extendedWindowMock) WindowExists(label string) bool       { return m.exists[label] }
func (m *extendedWindowMock) SetWindowTitle(label, _ string) error { return m.check(label) }
func (m *extendedWindowMock) ShowWindow(label string) error        { return m.check(label) }
func (m *extendedWindowMock) HideWindow(label string) error        { return m.check(label) }
func (m *extendedWindowMock) CloseWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	delete(m.exists, label)
	return nil
}

func (m *extendedWindowMock) MinimizeWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.minimized[label] = true
	return nil
}
func (m *extendedWindowMock) UnminimizeWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.minimized[label] = false
	return nil
}
func (m *extendedWindowMock) MaximizeWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.maximized[label] = true
	return nil
}
func (m *extendedWindowMock) UnmaximizeWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.maximized[label] = false
	return nil
}
func (m *extendedWindowMock) IsWindowMaximized(label string) (bool, error) {
	if err := m.check(label); err != nil {
		return false, err
	}
	return m.maximized[label], nil
}
func (m *extendedWindowMock) IsWindowMinimized(label string) (bool, error) {
	if err := m.check(label); err != nil {
		return false, err
	}
	return m.minimized[label], nil
}
func (m *extendedWindowMock) IsWindowFullscreen(label string) (bool, error) {
	if err := m.check(label); err != nil {
		return false, err
	}
	return m.fullscreen[label], nil
}
func (m *extendedWindowMock) SetWindowFullscreen(label string, fs bool) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.fullscreen[label] = fs
	return nil
}
func (m *extendedWindowMock) IsWindowFocused(label string) (bool, error) {
	if err := m.check(label); err != nil {
		return false, err
	}
	return m.focused[label], nil
}
func (m *extendedWindowMock) CenterWindow(label string) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.centered = append(m.centered, label)
	return nil
}
func (m *extendedWindowMock) SetWindowResizable(label string, resizable bool) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.resizable[label] = resizable
	return nil
}
func (m *extendedWindowMock) SetWindowMinSize(label string, w, h int) error {
	if err := m.check(label); err != nil {
		return err
	}
	m.minWidth[label] = w
	m.minHeight[label] = h
	return nil
}
func (m *extendedWindowMock) WindowInnerSize(label string) (int, int, error) {
	if err := m.check(label); err != nil {
		return 0, 0, err
	}
	return m.innerW, m.innerH, nil
}
func (m *extendedWindowMock) WindowOuterSize(label string) (int, int, error) {
	if err := m.check(label); err != nil {
		return 0, 0, err
	}
	return m.outerW, m.outerH, nil
}
func (m *extendedWindowMock) WindowInnerPosition(label string) (int, int, error) {
	if err := m.check(label); err != nil {
		return 0, 0, err
	}
	return m.innerX, m.innerY, nil
}
func (m *extendedWindowMock) WindowOuterPosition(label string) (int, int, error) {
	if err := m.check(label); err != nil {
		return 0, 0, err
	}
	return m.outerX, m.outerY, nil
}
func (m *extendedWindowMock) WindowScaleFactor(label string) (float64, error) {
	if err := m.check(label); err != nil {
		return 0, err
	}
	return m.scale, nil
}

func TestWindowPluginExtendedCommands(t *testing.T) {
	var _ plugin.WindowStateController = (*extendedWindowMock)(nil)
	var _ plugin.WindowMetricsController = (*extendedWindowMock)(nil)
	var _ plugin.WindowOuterPositionController = (*extendedWindowMock)(nil)

	ctrl := newExtendedWindowMock("main")
	r := ipc.NewRouter()
	wp := plugin.NewWindowPlugin(plugin.WithWindowPluginController(ctrl))
	if err := wp.RegisterOnRouter(r); err != nil {
		t.Fatalf("RegisterOnRouter() error: %v", err)
	}

	call := func(cmd string, args string) core.InvokeResponse {
		t.Helper()
		return r.Handle(context.Background(), core.InvokeRequest{
			ID:   "req",
			Cmd:  cmd,
			Args: json.RawMessage(args),
		})
	}

	if resp := call(plugin.CmdWindowMinimize, `{"label":"main"}`); !resp.OK {
		t.Fatalf("minimize failed: %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsMinimized, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("is_minimized = %+v, want true", resp)
	}
	if resp := call(plugin.CmdWindowUnminimize, `{}`); !resp.OK {
		t.Fatalf("unminimize failed: %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsMinimized, `{}`); !resp.OK || resp.Data != false {
		t.Fatalf("is_minimized after unminimize = %+v, want false", resp)
	}

	if resp := call(plugin.CmdWindowMaximize, `{}`); !resp.OK {
		t.Fatalf("maximize failed: %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsMaximized, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("is_maximized = %+v, want true", resp)
	}
	if resp := call(plugin.CmdWindowUnmaximize, `{}`); !resp.OK {
		t.Fatalf("unmaximize failed: %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsMaximized, `{}`); !resp.OK || resp.Data != false {
		t.Fatalf("is_maximized after unmaximize = %+v, want false", resp)
	}

	if resp := call(plugin.CmdWindowSetFullscreen, `{"fullscreen":true}`); !resp.OK {
		t.Fatalf("set_fullscreen failed: %+v", resp)
	}
	if resp := call(plugin.CmdWindowIsFullscreen, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("is_fullscreen = %+v, want true", resp)
	}
	if resp := call(plugin.CmdWindowSetFullscreen, `{}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS when set_fullscreen missing bool, got %+v", resp)
	}

	if resp := call(plugin.CmdWindowIsFocused, `{}`); !resp.OK || resp.Data != true {
		t.Fatalf("is_focused = %+v, want true", resp)
	}

	if resp := call(plugin.CmdWindowInnerSize, `{}`); !resp.OK || resp.Data != (plugin.WindowSize{Width: 1024, Height: 768}) {
		t.Fatalf("inner_size = %+v", resp)
	}
	if resp := call(plugin.CmdWindowOuterSize, `{}`); !resp.OK || resp.Data != (plugin.WindowSize{Width: 1024, Height: 796}) {
		t.Fatalf("outer_size = %+v", resp)
	}
	if resp := call(plugin.CmdWindowInnerPosition, `{}`); !resp.OK || resp.Data != (plugin.WindowPosition{X: 100, Y: 200}) {
		t.Fatalf("inner_position = %+v", resp)
	}
	if resp := call(plugin.CmdWindowOuterPosition, `{}`); !resp.OK || resp.Data != (plugin.WindowPosition{X: 100, Y: 172}) {
		t.Fatalf("outer_position = %+v", resp)
	}
	if resp := call(plugin.CmdWindowScaleFactor, `{}`); !resp.OK || resp.Data != 2.0 {
		t.Fatalf("scale_factor = %+v, want 2.0", resp)
	}

	if resp := call(plugin.CmdWindowCenter, `{}`); !resp.OK || len(ctrl.centered) != 1 {
		t.Fatalf("center = %+v, centered=%v", resp, ctrl.centered)
	}

	if resp := call(plugin.CmdWindowSetResizable, `{"resizable":false}`); !resp.OK || ctrl.resizable["main"] {
		t.Fatalf("set_resizable = %+v, resizable=%v", resp, ctrl.resizable["main"])
	}
	if resp := call(plugin.CmdWindowSetResizable, `{"value":true}`); !resp.OK || !ctrl.resizable["main"] {
		t.Fatalf("set_resizable(value) = %+v, resizable=%v", resp, ctrl.resizable["main"])
	}

	// Untyped legacy values are logical: scale factor 2.
	if resp := call(plugin.CmdWindowSetMinSize, `{"size":{"width":640,"height":480}}`); !resp.OK || ctrl.minWidth["main"] != 1280 || ctrl.minHeight["main"] != 960 {
		t.Fatalf("set_min_size(nested) = %+v, min=(%d,%d)", resp, ctrl.minWidth["main"], ctrl.minHeight["main"])
	}
	if resp := call(plugin.CmdWindowSetMinSize, `{"size":null}`); !resp.OK || ctrl.minWidth["main"] != 0 || ctrl.minHeight["main"] != 0 {
		t.Fatalf("set_min_size(clear) = %+v, min=(%d,%d)", resp, ctrl.minWidth["main"], ctrl.minHeight["main"])
	}
	if resp := call(plugin.CmdWindowSetMinSize, `{"width":-1,"height":100}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS for negative min size, got %+v", resp)
	}

	if resp := call(plugin.CmdWindowSetTheme, `{"theme":"dark"}`); !resp.OK || ctrl.theme["main"] != "dark" {
		t.Fatalf("set_theme(dark) = %+v, theme=%q", resp, ctrl.theme["main"])
	}
	if resp := call(plugin.CmdWindowSetTheme, `{"theme":null}`); !resp.OK || ctrl.theme["main"] != "" {
		t.Fatalf("set_theme(null) = %+v, theme=%q", resp, ctrl.theme["main"])
	}
	if resp := call(plugin.CmdWindowSetTheme, `{"theme":"neon"}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS for invalid theme, got %+v", resp)
	}

	if resp := call(plugin.CmdWindowSetAlwaysOnTop, `{"alwaysOnTop":true}`); !resp.OK || !ctrl.alwaysOnTop["main"] {
		t.Fatalf("set_always_on_top(true) = %+v, alwaysOnTop=%v", resp, ctrl.alwaysOnTop["main"])
	}
	if resp := call(plugin.CmdWindowSetAlwaysOnTop, `{"value":false}`); !resp.OK || ctrl.alwaysOnTop["main"] {
		t.Fatalf("set_always_on_top(false) = %+v, alwaysOnTop=%v", resp, ctrl.alwaysOnTop["main"])
	}
	if resp := call(plugin.CmdWindowSetAlwaysOnTop, `{}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS for missing alwaysOnTop bool, got %+v", resp)
	}

	if resp := call(plugin.CmdWindowSetDecorations, `{"decorations":false}`); !resp.OK || ctrl.decorations["main"] {
		t.Fatalf("set_decorations(false) = %+v, decorations=%v", resp, ctrl.decorations["main"])
	}
	if resp := call(plugin.CmdWindowSetDecorations, `{"value":true}`); !resp.OK || !ctrl.decorations["main"] {
		t.Fatalf("set_decorations(true) = %+v, decorations=%v", resp, ctrl.decorations["main"])
	}
	if resp := call(plugin.CmdWindowSetDecorations, `{}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS for missing decorations bool, got %+v", resp)
	}

	// Webview zoom
	if resp := call(plugin.CmdWebviewSetZoom, `{"value":1.25}`); !resp.OK || ctrl.zoom["main"] != 1.25 {
		t.Fatalf("set_webview_zoom(1.25) = %+v, zoom=%v", resp, ctrl.zoom["main"])
	}
	if resp := call(plugin.CmdWebviewSetZoom, `{"scaleFactor":0.9}`); !resp.OK || ctrl.zoom["main"] != 0.9 {
		t.Fatalf("set_webview_zoom(0.9) = %+v, zoom=%v", resp, ctrl.zoom["main"])
	}
	if resp := call(plugin.CmdWebviewSetZoom, `{"value":0}`); resp.OK || !strings.Contains(resp.Error, plugin.ErrCodeInvalidArgs) {
		t.Fatalf("expected ERR_INVALID_ARGS for non-positive zoom, got %+v", resp)
	}
}

func (m *extendedWindowMock) SetWindowTheme(label, theme string) error {
	if !m.exists[label] {
		return fmt.Errorf("window %q not found", label)
	}
	m.theme[label] = theme
	return nil
}

func (m *extendedWindowMock) SetWindowAlwaysOnTop(label string, alwaysOnTop bool) error {
	if !m.exists[label] {
		return fmt.Errorf("window %q not found", label)
	}
	m.alwaysOnTop[label] = alwaysOnTop
	return nil
}

func (m *extendedWindowMock) SetWindowDecorations(label string, decorations bool) error {
	if !m.exists[label] {
		return fmt.Errorf("window %q not found", label)
	}
	m.decorations[label] = decorations
	return nil
}

func (m *extendedWindowMock) SetWebviewZoom(label string, factor float64) error {
	if !m.exists[label] {
		return fmt.Errorf("window %q not found", label)
	}
	m.zoom[label] = factor
	return nil
}

func TestWindowLifecycleDestroyAndCloseListenerIPC(t *testing.T) {
	ctrl := newMockWindowController("main", "editor")
	r := ipc.NewRouter()
	if err := plugin.RegisterAllOnRouter(r, plugin.WithWindowController(ctrl)); err != nil {
		t.Fatalf("RegisterAllOnRouter() error: %v", err)
	}

	resp := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cl_on",
		Cmd:  plugin.CmdWindowSetCloseListener,
		Args: json.RawMessage(`{"label":"editor","enabled":true}`),
	})
	if !resp.OK || !ctrl.closeListenerState["editor"] {
		t.Fatalf("set_close_listener(true) failed: %+v state=%v", resp, ctrl.closeListenerState)
	}

	respOff := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "cl_off",
		Cmd:  plugin.CmdWindowSetCloseListener,
		Args: json.RawMessage(`{"label":"editor","enabled":false}`),
	})
	if !respOff.OK || ctrl.closeListenerState["editor"] {
		t.Fatalf("set_close_listener(false) failed: %+v state=%v", respOff, ctrl.closeListenerState)
	}

	respDestroy := r.Handle(context.Background(), core.InvokeRequest{
		ID:   "destroy_1",
		Cmd:  plugin.CmdWindowDestroy,
		Args: json.RawMessage(`{"label":"editor"}`),
	})
	if !respDestroy.OK || len(ctrl.destroyCalls) != 1 || ctrl.destroyCalls[0] != "editor" {
		t.Fatalf("destroy failed: %+v calls=%v", respDestroy, ctrl.destroyCalls)
	}
}
