// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT

package linux

import "unsafe"

type signalPtr = unsafe.Pointer

// GTK 3 ABI, matching the purego bindings in pkg/runtime/linux. gboolean
// and enums are C int, not Go bool. Out parameters are borrowed for the call.
type gtkAPI struct {
	deviceFactory                       func() XInputDeviceSys
	sources                             func(*gtkAPI)
	stop                                func()
	waylandDisplay, waylandSurface, xid func(uintptr) uintptr
	openX                               func() (uintptr, int32, func())

	monitors                          GdkDisplaySys
	unity                             UnityLoader
	devices                           XInputDeviceSys
	portal                            DBusSessionOpener
	thread                            func() int
	connect                           func(uintptr, string, func(signalPtr) bool) uintptr
	idle                              func(int32, func() bool) uint32
	text                              func(signalPtr) string
	decode                            func(string, signalPtr) signalEvent
	windows                           func(uintptr) []WindowId
	GtkInitCheck                      func(uintptr, uintptr) int32                               `sym:"gtk_init_check"`
	GMainContextDefault               func() uintptr                                             `sym:"g_main_context_default"`
	GMainContextAcquire               func(uintptr) int32                                        `sym:"g_main_context_acquire"`
	GMainContextRelease               func(uintptr)                                              `sym:"g_main_context_release"`
	GMainContextPushThreadDefault     func(uintptr)                                              `sym:"g_main_context_push_thread_default"`
	GMainContextPopThreadDefault      func(uintptr)                                              `sym:"g_main_context_pop_thread_default"`
	GMainContextWakeup                func(uintptr)                                              `sym:"g_main_context_wakeup"`
	GApplicationRegister              func(uintptr, uintptr, *uintptr) int32                     `sym:"g_application_register"`
	GErrorFree                        func(uintptr)                                              `sym:"g_error_free"`
	GApplicationActivate              func(uintptr)                                              `sym:"g_application_activate"`
	GApplicationGetIsRemote           func(uintptr) int32                                        `sym:"g_application_get_is_remote"`
	GtkApplicationNew                 func(*byte, uint32) uintptr                                `sym:"gtk_application_new"`
	GtkMainIterationDo                func(int32) int32                                          `sym:"gtk_main_iteration_do"`
	GSourceRemove                     func(uint32) int32                                         `sym:"g_source_remove"`
	GSignalHandlerDisconnect          func(uintptr, uintptr)                                     `sym:"g_signal_handler_disconnect"`
	GObjectRef                        func(uintptr) uintptr                                      `sym:"g_object_ref"`
	GObjectRefSink                    func(uintptr) uintptr                                      `sym:"g_object_ref_sink"`
	GObjectUnref                      func(uintptr)                                              `sym:"g_object_unref"`
	GTypeCheckInstanceIsA             func(uintptr, uintptr) int32                               `sym:"g_type_check_instance_is_a"`
	GTypeFromName                     func(string) uintptr                                       `sym:"g_type_from_name"`
	GtkSettingsGetDefault             func() uintptr                                             `sym:"gtk_settings_get_default"`
	GObjectSet                        func(uintptr, string, int32, uintptr)                      `sym:"g_object_set"`
	GtkApplicationWindowNew           func(uintptr) uintptr                                      `sym:"gtk_application_window_new"`
	GtkApplicationWindowGetId         func(uintptr) uint32                                       `sym:"gtk_application_window_get_id"`
	GtkWindowSetTransientFor          func(uintptr, uintptr)                                     `sym:"gtk_window_set_transient_for"`
	GtkWidgetGetScaleFactor           func(uintptr) int32                                        `sym:"gtk_widget_get_scale_factor"`
	GtkWindowSetDefaultSize           func(uintptr, int32, int32)                                `sym:"gtk_window_set_default_size"`
	GtkWindowSetGeometryHints         func(uintptr, uintptr, *GDKGeometry, uint32)               `sym:"gtk_window_set_geometry_hints"`
	GtkWindowMove                     func(uintptr, int32, int32)                                `sym:"gtk_window_move"`
	GtkWindowResize                   func(uintptr, int32, int32)                                `sym:"gtk_window_resize"`
	GtkWindowGetScreen                func(uintptr) uintptr                                      `sym:"gtk_window_get_screen"`
	GdkScreenGetRgbaVisual            func(uintptr) uintptr                                      `sym:"gdk_screen_get_rgba_visual"`
	GtkWidgetSetVisual                func(uintptr, uintptr)                                     `sym:"gtk_widget_set_visual"`
	GtkWidgetSetAppPaintable          func(uintptr, int32)                                       `sym:"gtk_widget_set_app_paintable"`
	GtkWidgetSetDoubleBuffered        func(uintptr, int32)                                       `sym:"gtk_widget_set_double_buffered"`
	GtkBoxNew                         func(int32, int32) uintptr                                 `sym:"gtk_box_new"`
	GtkContainerAdd                   func(uintptr, uintptr)                                     `sym:"gtk_container_add"`
	GtkWindowSetTitle                 func(uintptr, string)                                      `sym:"gtk_window_set_title"`
	GtkWindowGetTitle                 func(uintptr) signalPtr                                    `sym:"gtk_window_get_title"`
	GtkWindowFullscreenOnMonitor      func(uintptr, uintptr, int32)                              `sym:"gtk_window_fullscreen_on_monitor"`
	GdkDisplayGetDefaultScreen        func(uintptr) uintptr                                      `sym:"gdk_display_get_default_screen"`
	GtkWindowFullscreen               func(uintptr)                                              `sym:"gtk_window_fullscreen"`
	GtkWindowUnfullscreen             func(uintptr)                                              `sym:"gtk_window_unfullscreen"`
	GtkWidgetSetVisible               func(uintptr, int32)                                       `sym:"gtk_widget_set_visible"`
	GtkEventBoxNew                    func() uintptr                                             `sym:"gtk_event_box_new"`
	GtkWindowSetTitlebar              func(uintptr, uintptr)                                     `sym:"gtk_window_set_titlebar"`
	GtkWindowStick                    func(uintptr)                                              `sym:"gtk_window_stick"`
	GtkWindowUnstick                  func(uintptr)                                              `sym:"gtk_window_unstick"`
	GtkWidgetShowAll                  func(uintptr)                                              `sym:"gtk_widget_show_all"`
	GtkWidgetHide                     func(uintptr)                                              `sym:"gtk_widget_hide"`
	GtkWindowGetPosition              func(uintptr, *int32, *int32)                              `sym:"gtk_window_get_position"`
	GtkWindowGetSize                  func(uintptr, *int32, *int32)                              `sym:"gtk_window_get_size"`
	GtkWidgetGetWindow                func(uintptr) uintptr                                      `sym:"gtk_widget_get_window"`
	GdkWindowGetRootOrigin            func(uintptr, *int32, *int32)                              `sym:"gdk_window_get_root_origin"`
	GdkWindowGetFrameExtents          func(uintptr, *GdkRectangle)                               `sym:"gdk_window_get_frame_extents"`
	GtkWindowSetIcon                  func(uintptr, uintptr)                                     `sym:"gtk_window_set_icon"`
	GtkCssProviderNew                 func() uintptr                                             `sym:"gtk_css_provider_new"`
	GtkWidgetDestroy                  func(uintptr)                                              `sym:"gtk_widget_destroy"`
	GtkWindowPresentWithTime          func(uintptr, uint32)                                      `sym:"gtk_window_present_with_time"`
	GtkWindowIconify                  func(uintptr)                                              `sym:"gtk_window_iconify"`
	GtkWindowDeiconify                func(uintptr)                                              `sym:"gtk_window_deiconify"`
	GtkWindowMaximize                 func(uintptr)                                              `sym:"gtk_window_maximize"`
	GtkWindowUnmaximize               func(uintptr)                                              `sym:"gtk_window_unmaximize"`
	GtkWindowBeginMoveDrag            func(uintptr, int32, int32, int32, uint32)                 `sym:"gtk_window_begin_move_drag"`
	GtkWindowBeginResizeDrag          func(uintptr, int32, int32, int32, int32, uint32)          `sym:"gtk_window_begin_resize_drag"`
	GtkWidgetGetStyleContext          func(uintptr) uintptr                                      `sym:"gtk_widget_get_style_context"`
	GtkStyleContextRemoveProvider     func(uintptr, uintptr)                                     `sym:"gtk_style_context_remove_provider"`
	GtkCssProviderLoadFromData        func(uintptr, string, int, uintptr) int32                  `sym:"gtk_css_provider_load_from_data"`
	GtkStyleContextAddProvider        func(uintptr, uintptr, uint32)                             `sym:"gtk_style_context_add_provider"`
	GdkCursorNewFromName              func(uintptr, string) uintptr                              `sym:"gdk_cursor_new_from_name"`
	GdkCursorNewForDisplay            func(uintptr, int32) uintptr                               `sym:"gdk_cursor_new_for_display"`
	GdkWindowSetCursor                func(uintptr, uintptr)                                     `sym:"gdk_window_set_cursor"`
	GdkDeviceWarp                     func(uintptr, uintptr, int32, int32)                       `sym:"gdk_device_warp"`
	CairoRegionCreateRectangle        func(*GdkRectangle) uintptr                                `sym:"cairo_region_create_rectangle"`
	CairoRegionDestroy                func(uintptr)                                              `sym:"cairo_region_destroy"`
	GdkWindowInputShapeCombineRegion  func(uintptr, uintptr, int32, int32)                       `sym:"gdk_window_input_shape_combine_region"`
	GtkWidgetInputShapeCombineRegion  func(uintptr, uintptr)                                     `sym:"gtk_widget_input_shape_combine_region"`
	GdkDisplayGetMonitorAtWindow      func(uintptr, uintptr) uintptr                             `sym:"gdk_display_get_monitor_at_window"`
	GtkWidgetAddEvents                func(uintptr, int32)                                       `sym:"gtk_widget_add_events"`
	GdkWindowGetPosition              func(uintptr, *int32, *int32)                              `sym:"gdk_window_get_position"`
	GdkWindowGetWidth                 func(uintptr) int32                                        `sym:"gdk_window_get_width"`
	GdkWindowGetHeight                func(uintptr) int32                                        `sym:"gdk_window_get_height"`
	GdkWindowGetScaleFactor           func(uintptr) int32                                        `sym:"gdk_window_get_scale_factor"`
	GdkWindowBeginResizeDragForDevice func(uintptr, int32, uintptr, int32, int32, int32, uint32) `sym:"gdk_window_begin_resize_drag_for_device"`
	GdkDeviceGetWindowAtPosition      func(uintptr, *int32, *int32) uintptr                      `sym:"gdk_device_get_window_at_position"`
	GtkImContextSimpleNew             func() uintptr                                             `sym:"gtk_im_context_simple_new"`
	GtkImContextSetClientWindow       func(uintptr, uintptr)                                     `sym:"gtk_im_context_set_client_window"`
	GtkImContextFocusIn               func(uintptr)                                              `sym:"gtk_im_context_focus_in"`
	GtkImContextFilterKeypress        func(uintptr, uintptr) int32                               `sym:"gtk_im_context_filter_keypress"`
	GtkBinGetChild                    func(uintptr) uintptr                                      `sym:"gtk_bin_get_child"`
	GtkWidgetGetAllocation            func(uintptr, *GdkRectangle)                               `sym:"gtk_widget_get_allocation"`
	CairoRectangle                    func(uintptr, float64, float64, float64, float64)          `sym:"cairo_rectangle"`
	CairoSetSourceRgba                func(uintptr, float64, float64, float64, float64)          `sym:"cairo_set_source_rgba"`
	CairoSetOperator                  func(uintptr, int32)                                       `sym:"cairo_set_operator"`
	CairoFill                         func(uintptr)                                              `sym:"cairo_fill"`
	NativeGdkDisplayGetDefaultSeat    func(uintptr) uintptr                                      `sym:"gdk_display_get_default_seat"`
	NativeGdkSeatGetPointer           func(uintptr) uintptr                                      `sym:"gdk_seat_get_pointer"`
	GdkDeviceGetPosition              func(uintptr, uintptr, *int32, *int32)                     `sym:"gdk_device_get_position"`
	NativeGdkDeviceGetPositionDouble  func(uintptr, uintptr, *float64, *float64)                 `sym:"gdk_device_get_position_double"`
	GdkDisplayGetDefaultGroup         func(uintptr) uintptr                                      `sym:"gdk_display_get_default_group"`
	GtkWindowIsActive                 func(uintptr) int32                                        `sym:"gtk_window_is_active"`
	GtkWindowIsMaximized              func(uintptr) int32                                        `sym:"gtk_window_is_maximized"`
	GtkWidgetIsVisible                func(uintptr) int32                                        `sym:"gtk_widget_is_visible"`
	GtkWidgetGetVisible               func(uintptr) int32                                        `sym:"gtk_widget_get_visible"`
	GtkWindowSetAcceptFocus           func(uintptr, int32)                                       `sym:"gtk_window_set_accept_focus"`
	GtkWindowSetResizable             func(uintptr, int32)                                       `sym:"gtk_window_set_resizable"`
	GtkWindowSetDeletable             func(uintptr, int32)                                       `sym:"gtk_window_set_deletable"`
	GtkWindowSetDecorated             func(uintptr, int32)                                       `sym:"gtk_window_set_decorated"`
	GtkWindowSetKeepAbove             func(uintptr, int32)                                       `sym:"gtk_window_set_keep_above"`
	GtkWindowSetKeepBelow             func(uintptr, int32)                                       `sym:"gtk_window_set_keep_below"`
	GtkWindowSetUrgencyHint           func(uintptr, int32)                                       `sym:"gtk_window_set_urgency_hint"`
	GtkWindowSetSkipTaskbarHint       func(uintptr, int32)                                       `sym:"gtk_window_set_skip_taskbar_hint"`
	GtkWindowSetSkipPagerHint         func(uintptr, int32)                                       `sym:"gtk_window_set_skip_pager_hint"`
	GtkWindowGetResizable             func(uintptr) int32                                        `sym:"gtk_window_get_resizable"`
	GtkWindowGetDeletable             func(uintptr) int32                                        `sym:"gtk_window_get_deletable"`
	GtkWindowGetDecorated             func(uintptr) int32                                        `sym:"gtk_window_get_decorated"`
}

func flag(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

func (g *gtkAPI) GdkDisplayGetDefault() uintptr { return g.monitors.GdkDisplayGetDefault() }
func (g *gtkAPI) GdkDisplayGetDefaultSeat(d uintptr) uintptr {
	return g.NativeGdkDisplayGetDefaultSeat(d)
}

func (g *gtkAPI) GdkSeatGetPointer(s uintptr) uintptr { return g.NativeGdkSeatGetPointer(s) }
func (g *gtkAPI) GdkDeviceGetPositionDouble(p uintptr) (x, y float64) {
	g.NativeGdkDeviceGetPositionDouble(p, 0, &x, &y)
	return
}

func (g *gtkAPI) GdkDisplayDefaultGroupScaleFactor(d uintptr) (float64, bool) {
	s := g.GdkDisplayGetDefaultGroup(d)
	if s == 0 {
		return 0, false
	}
	return float64(g.GdkWindowGetScaleFactor(s)), true
}
