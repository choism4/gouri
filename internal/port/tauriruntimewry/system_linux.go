//go:build linux && !android

// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
package tauriruntimewry

import (
	"sync"
	"syscall"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/choism4/gouri/internal/port/wry/webkitgtk"
)

// NativeSystem loads WebKitGTK on the GTK thread when the loop is made.
// A machine without WebKitGTK can still run windows without web views.
func NativeSystem() System {
	return &systemLinux{
		thread:     func() uint64 { return uint64(syscall.Gettid()) },
		load:       loadRuntimeGTK,
		loadWebKit: webkitgtk.Load,
		backend:    webkitgtk.Backend{},
		factory:    webkitgtk.Factory{},
	}
}

var loadRuntimeGTK = sync.OnceValues(func() (*gtkRuntime, error) {
	o, err := gobject.Load()
	if err != nil {
		return nil, err
	}
	g := &gtkRuntime{ref: o.Ref, unref: o.Unref, connect: o.ConnectEvent}
	g.layout.childPosition = func(obj uintptr, name string, f func(uintptr, uintptr, *GdkWorkarea) int32) uintptr {
		return o.ConnectChildEvent(obj, name, func(overlay, child uintptr, p unsafe.Pointer) int32 {
			return f(overlay, child, (*GdkWorkarea)(p))
		})
	}
	err = gobject.Bind("libgtk-3.so.0", map[string]any{
		"gtk_overlay_new":                 &g.layout.overlay,
		"gtk_overlay_add_overlay":         &g.layout.addOverlay,
		"gtk_fixed_new":                   &g.layout.fixed,
		"gtk_widget_set_has_window":       &g.layout.hasWindow,
		"gtk_box_pack_start":              &g.layout.pack,
		"gtk_widget_get_preferred_height": &g.layout.preferredHeight,
		"gtk_widget_get_allocated_width":  &g.layout.width,
		"gtk_widget_get_allocated_height": &g.layout.height,
		"gtk_widget_show":                 &g.layout.show,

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
