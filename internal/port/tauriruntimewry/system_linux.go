//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"errors"
	"sync"
	"syscall"

	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/choism4/gouri/internal/port/wry"
)

// NativeSystem supports bare GTK windows. Supply the WebKitGTK backend
// and factory through linuxSystem when that slice is available.
func NativeSystem() System { return linuxSystem(nil, nil) }

// linuxSystem injects the WebKitGTK implementation without changing wry globals.
func linuxSystem(backend wry.WebViewBackend, factory wry.WebContextFactory) System {
	if backend == nil {
		backend = unavailableGTK{}
	}
	return &systemLinux{thread: func() uint64 { return uint64(syscall.Gettid()) }, load: loadRuntimeGTK, backend: backend, factory: factory}
}

type unavailableGTK struct{}

func (unavailableGTK) WebViewVersion() (string, error) {
	return "", errors.New("WebKitGTK backend not configured")
}
func (u unavailableGTK) New(wry.HasWindowHandle, *wry.WebViewAttributes, *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	_, err := u.WebViewVersion()
	return nil, err
}
func (u unavailableGTK) NewAsChild(h wry.HasWindowHandle, a *wry.WebViewAttributes, p *wry.PlatformSpecificWebViewAttributes) (wry.InnerWebView, error) {
	return u.New(h, a, p)
}

var loadRuntimeGTK = sync.OnceValues(func() (*gtkRuntime, error) {
	o, err := gobject.Load()
	if err != nil {
		return nil, err
	}
	g := &gtkRuntime{ref: o.Ref, unref: o.Unref, connect: o.ConnectEvent}
	err = gobject.Bind("libgtk-3.so.0", map[string]any{
		"gtk_widget_set_sensitive":                &g.setSensitive,
		"gtk_widget_is_sensitive":                 &g.isSensitive,
		"gdk_monitor_get_workarea":                &g.workarea,
		"gtk_widget_add_events":                   &g.addEvents,
		"gtk_widget_get_toplevel":                 &g.toplevel,
		"gtk_window_get_type":                     &g.windowType,
		"g_type_check_instance_is_a":              &g.isA,
		"gtk_window_get_decorated":                &g.decorated,
		"gtk_window_get_resizable":                &g.resizable,
		"gtk_window_is_maximized":                 &g.maximized,
		"gtk_widget_get_window":                   &g.window,
		"gdk_window_get_display":                  &g.display,
		"gdk_window_get_position":                 &g.position,
		"gdk_window_get_scale_factor":             &g.scale,
		"gdk_window_get_width":                    &g.width,
		"gdk_window_get_height":                   &g.height,
		"gdk_event_get_root_coords":               &g.root,
		"gdk_cursor_new_for_display":              &g.cursor,
		"gdk_window_set_cursor":                   &g.setCursor,
		"gdk_event_get_button":                    &g.button,
		"gdk_event_get_event_type":                &g.eventType,
		"gdk_event_get_device":                    &g.device,
		"gdk_event_get_time":                      &g.time,
		"gdk_window_begin_resize_drag":            &g.drag,
		"gdk_window_begin_resize_drag_for_device": &g.dragDevice,
	})
	if err != nil {
		return nil, err
	}
	return g, nil
})
