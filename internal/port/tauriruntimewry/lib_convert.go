// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-runtime-wry 2.12.5, src/lib.rs: the wrappers that turn the values of one crate
// into those of another. A wrapper type with a From implementation is a function here. The part of
// WindowEventWrapper that needs a window is in lib_events.go.

package tauriruntimewry

import (
	"strconv"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

// orZero is for conversions with the scale factor of tao, which is always valid. Upstream panics for
// one that is not.
func orZero[T any](v T, _ error) T { return v }

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// deviceEventFilter is DeviceEventFilterWrapper.
func deviceEventFilter(item tauriruntime.DeviceEventFilter) tao.DeviceEventFilter {
	switch item {
	case tauriruntime.DeviceEventFilterAlways:
		return tao.DeviceEventFilterAlways
	case tauriruntime.DeviceEventFilterNever:
		return tao.DeviceEventFilterNever
	default:
		return tao.DeviceEventFilterUnfocused
	}
}

// rectToWry is RectWrapper.
func rectToWry(value tauriruntime.Rect) wry.Rect {
	return wry.Rect{Position: positionToWry(value.Position), Size: sizeToWry(value.Size)}
}

// rectFromWry is the conversion of the answer in WebviewMessage::Bounds.
func rectFromWry(value wry.Rect) tauriruntime.Rect {
	return tauriruntime.Rect{Position: positionFromWry(value.Position), Size: sizeFromWry(value.Size)}
}

// These four convert between two translations of dpi::Position and dpi::Size.

func positionToWry(position dpi.Position) tao.Position {
	switch position := position.(type) {
	case dpi.PhysicalPosition:
		return tao.PhysicalPosition(position)
	case dpi.LogicalPosition:
		return tao.LogicalPosition(position)
	default:
		return nil
	}
}

func positionFromWry(position tao.Position) dpi.Position {
	switch position := position.(type) {
	case tao.PhysicalPosition:
		return dpi.PhysicalPosition(position)
	case tao.LogicalPosition:
		return dpi.LogicalPosition(position)
	default:
		return dpi.LogicalPosition{}
	}
}

func sizeToWry(size dpi.Size) wry.Size {
	switch size := size.(type) {
	case dpi.PhysicalSize:
		return wry.PhysicalSize(size)
	case dpi.LogicalSize:
		return wry.LogicalSize(size)
	default:
		return nil
	}
}

func sizeFromWry(size wry.Size) dpi.Size {
	switch size := size.(type) {
	case wry.PhysicalSize:
		return dpi.PhysicalSize(size)
	case wry.LogicalSize:
		return dpi.LogicalSize(size)
	default:
		return dpi.LogicalSize{}
	}
}

// taoIcon is TaoIcon::try_from. The caller owns the icon.
func taoIcon(system System, icon tauriruntime.Icon) (tao.Icon, error) {
	i, err := tao.IconFromRGBA(system.Icons(), icon.RGBA, icon.Width, icon.Height)
	if err != nil {
		return tao.Icon{}, tauriruntime.InvalidIconError{Err: err}
	}
	return i, nil
}

// mapTheme is map_theme.
func mapTheme(theme tao.Theme) tauriutils.Theme {
	if theme == tao.ThemeDark {
		return tauriutils.ThemeDark
	}
	return tauriutils.ThemeLight
}

func toTaoTheme(theme *tauriutils.Theme) *tao.Theme {
	if theme == nil {
		return nil
	}
	var t tao.Theme
	switch *theme {
	case tauriutils.ThemeLight:
		t = tao.ThemeLight
	case tauriutils.ThemeDark:
		t = tao.ThemeDark
	default:
		return nil
	}
	return &t
}

// wryTheme is the match over TaoTheme in handle_event_loop and create_webview.
func wryTheme(theme tao.Theme) wry.Theme {
	if theme == tao.ThemeDark {
		return wry.ThemeDark
	}
	return wry.ThemeLight
}

func toTaoColor(color *tauriutils.Color) *RGBA {
	if color == nil {
		return nil
	}
	c := RGBA(*color)
	return &c
}

// monitor is From<MonitorHandleWrapper> for Monitor.
func (c *Context) monitor(m tao.MonitorHandle) *tauriruntime.Monitor {
	defer closeGTKMonitors(m)
	var name *string
	if n, ok := m.Name(); ok {
		name = &n
	}
	return &tauriruntime.Monitor{
		Name:        name,
		Position:    m.Position(),
		Size:        m.Size(),
		WorkArea:    c.system.WorkArea(m, c.monitorLayout),
		ScaleFactor: m.ScaleFactor(),
	}
}

// monitorIf is Option::map over a lookup.
func (c *Context) monitorIf(m tao.MonitorHandle, ok bool) *tauriruntime.Monitor {
	if !ok {
		return nil
	}
	return c.monitor(m)
}

func (c *Context) monitors(handles []tao.MonitorHandle) []tauriruntime.Monitor {
	monitors := make([]tauriruntime.Monitor, len(handles))
	for i, m := range handles {
		monitors[i] = *c.monitor(m)
	}
	return monitors
}

// findMonitorForPosition is find_monitor_for_position. The position is in the pixels of each monitor.
func findMonitorForPosition(monitors []tao.MonitorHandle, windowPosition dpi.Position) (tao.MonitorHandle, bool) {
	for _, m := range monitors {
		pos, size := m.Position(), m.Size()
		position := orZero(windowPosition.ToPhysicalI32(m.ScaleFactor()))
		if pos.X <= position.X && position.X < pos.X+int32(size.Width) &&
			pos.Y <= position.Y && position.Y < pos.Y+int32(size.Height) {
			return m, true
		}
	}
	return tao.MonitorHandle{}, false
}

// userAttentionType is UserAttentionTypeWrapper.
func userAttentionType(requestType tauriruntime.UserAttentionType) tao.UserAttentionType {
	if requestType == tauriruntime.UserAttentionTypeCritical {
		return tao.UserAttentionTypeCritical
	}
	return tao.UserAttentionTypeInformational
}

// cursorIcon is CursorIconWrapper. Both enums have the same variants in the same order.
func cursorIcon(icon tauriruntime.CursorIcon) tao.CursorIcon {
	if icon < tauriruntime.CursorIconDefault || icon > tauriruntime.CursorIconRowResize {
		return tao.CursorIconDefault
	}
	return tao.CursorIcon(icon)
}

// resizeDirection is the match in WindowMessage::ResizeDragWindow, between equal enums too.
func resizeDirection(direction tauriruntime.ResizeDirection) tao.ResizeDirection {
	return tao.ResizeDirection(direction)
}

// progressState is ProgressStateWrapper.
func progressState(status tauriruntime.ProgressBarStatus) tao.ProgressState {
	switch status {
	case tauriruntime.ProgressBarStatusNormal:
		return tao.ProgressStateNormal
	case tauriruntime.ProgressBarStatusIndeterminate:
		return tao.ProgressStateIndeterminate
	case tauriruntime.ProgressBarStatusPaused:
		return tao.ProgressStatePaused
	case tauriruntime.ProgressBarStatusError:
		return tao.ProgressStateError
	default:
		return tao.ProgressStateNone
	}
}

// progressBarState is ProgressBarStateWrapper.
func progressBarState(state tauriruntime.ProgressBarState) tao.ProgressBarState {
	out := tao.ProgressBarState{Progress: state.Progress, DesktopFilename: state.DesktopFilename}
	if state.Status != nil {
		s := progressState(*state.Status)
		out.State = &s
	}
	return out
}

func taoSizeConstraints(c tauriruntime.WindowSizeConstraints) tao.WindowSizeConstraints {
	return tao.WindowSizeConstraints{MinWidth: c.MinWidth, MinHeight: c.MinHeight, MaxWidth: c.MaxWidth, MaxHeight: c.MaxHeight}
}

// synthesizedWindowEvent is From<SynthesizedWindowEvent> for WindowEventWrapper.
func synthesizedWindowEvent(event SynthesizedWindowEvent) (tauriruntime.WindowEvent, bool) {
	switch event := event.(type) {
	case SynthesizedWindowEventFocused:
		return tauriruntime.WindowEventFocused{Focused: event.Focused}, true
	case SynthesizedWindowEventDragDrop:
		return tauriruntime.WindowEventDragDrop{Event: event.Event}, true
	default:
		return nil, false
	}
}

// parseProxyURL is parse_proxy_url.
func parseProxyURL(u *url.URL) (wry.ProxyConfig, error) {
	var endpoint wry.ProxyEndpoint
	if host, ok := u.Host(); ok {
		endpoint.Host = host.String()
	}
	if port, ok := u.Port(); ok {
		endpoint.Port = strconv.Itoa(int(port))
	}
	switch u.Scheme() {
	case "http":
		return wry.ProxyConfigHTTP{Endpoint: endpoint}, nil
	case "socks5":
		return wry.ProxyConfigSocks5{Endpoint: endpoint}, nil
	default:
		return nil, tauriruntime.InvalidProxyURLError{}
	}
}
