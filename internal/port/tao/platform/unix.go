// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
//
// Translated from tao 0.37.3, src/platform/unix.rs.
package platform

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/linux/x11"
)

type UnixEventLoop = linux.EventLoop

func WithAnyThread(b *tao.EventLoopBuilder, anyThread bool) *tao.EventLoopBuilder {
	a, _ := b.PlatformSpecific.(linux.PlatformSpecificEventLoopAttributes)
	a.AnyThread = anyThread
	b.PlatformSpecific = a
	return b
}

func WithAppID(b *tao.EventLoopBuilder, id string) *tao.EventLoopBuilder {
	a, _ := b.PlatformSpecific.(linux.PlatformSpecificEventLoopAttributes)
	a.AppID = &id
	b.PlatformSpecific = a
	return b
}

func unixAttrs(b tao.WindowBuilder) linux.PlatformSpecificWindowBuilderAttributes {
	if a, ok := b.PlatformSpecific.(linux.PlatformSpecificWindowBuilderAttributes); ok {
		return a
	}
	return linux.DefaultWindowBuilderAttributes()
}

func GTKWindow(w *tao.Window) uintptr   { return w.Inner().(*linux.Window).GTKWindow() }
func DefaultVBox(w *tao.Window) uintptr { return w.Inner().(*linux.Window).DefaultVBox() }
func SetSkipTaskbar(w *tao.Window, skip bool) tao.ExternalError {
	return w.Inner().(*linux.Window).SetSkipTaskbar(skip)
}

func NewFromGTKWindow(t *tao.EventLoopWindowTarget, window uintptr) (*tao.Window, error) {
	w, e := unixTarget(t).NewFromGTKWindow(window)
	if e != nil {
		return nil, e
	}
	return tao.WrapWindow(w), nil
}

func SetWindowBadgeCount(w *tao.Window, n *int64, name *string) {
	w.Inner().(*linux.Window).SetBadgeCount(n, name)
}

func unixTarget(t *tao.EventLoopWindowTarget) *linux.EventLoopWindowTarget {
	return t.Platform().(*linux.EventLoopWindowTarget)
}

func IsWayland(t *tao.EventLoopWindowTarget) bool { return unixTarget(t).IsWayland() }
func IsX11(t *tao.EventLoopWindowTarget) bool     { return !IsWayland(t) }
func GTKApp(t *tao.EventLoopWindowTarget) uintptr { return unixTarget(t).GTKApp() }
func SetTargetBadgeCount(t *tao.EventLoopWindowTarget, n *int64, name *string) {
	unixTarget(t).SetBadgeCount(n, name)
}

// XlibXConnection returns an owned connection. The caller must Close it.
func XlibXConnection(t *tao.EventLoopWindowTarget) *x11.XConnection {
	if !IsX11(t) {
		return nil
	}
	c, err := x11.NewXConnection(x11.DefaultLoader(), xErrorCallback)
	if err != nil {
		return nil
	}
	return c
}

func xErrorCallback(_ x11.Display, e *x11.XErrorEvent) int32 {
	if e != nil {
		slog.Error("X11 error", "code", e.ErrorCode, "request", e.RequestCode, "minor", e.MinorCode)
	}
	return 0
}

func GDKMonitor(m tao.MonitorHandle) uintptr { return m.Inner().(*linux.MonitorHandle).Ptr() }
func WithSkipTaskbar(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.SkipTaskbar = v
	b.PlatformSpecific = a
	return b
}

func WithTransientFor(b tao.WindowBuilder, v *linux.Window) tao.WindowBuilder {
	a := unixAttrs(b)
	a.Parent = v
	a.RawParent = nil
	b.PlatformSpecific = a
	return b
}

func WithTransparentDraw(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.AutoTransparent = v
	b.PlatformSpecific = a
	return b
}

func WithDoubleBuffered(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.DoubleBuffered = v
	b.PlatformSpecific = a
	return b
}

func WithRGBAVisual(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.RGBAVisual = v
	b.PlatformSpecific = a
	return b
}

func WithAppPaintable(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.AppPaintable = v
	b.PlatformSpecific = a
	return b
}

func WithCursorMovedEvent(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.CursorMoved = v
	b.PlatformSpecific = a
	return b
}

func WithDefaultVBox(b tao.WindowBuilder, v bool) tao.WindowBuilder {
	a := unixAttrs(b)
	a.DefaultVBox = v
	b.PlatformSpecific = a
	return b
}

// WithTransientForRaw accepts any live GtkWindow on the target's GTK thread.
// The next build consumes the shared parent reference. The target closes
// unused references on shutdown. The caller keeps ownership of the window.
func WithTransientForRaw(b tao.WindowBuilder, target *tao.EventLoopWindowTarget, parent uintptr) (tao.WindowBuilder, error) {
	p, err := unixTarget(target).RetainTransientParent(parent)
	if err != nil {
		return b, err
	}
	a := unixAttrs(b)
	a.Parent = nil
	a.RawParent = p
	b.PlatformSpecific = a
	return b, nil
}
