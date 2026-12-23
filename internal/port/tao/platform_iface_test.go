// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Compile-time and runtime check from an outside package proving that
// platform_impl packages can implement every tao platform interface and access
// all required constructors, accessors, and helpers without tricks.
package tao_test

import (
	"cmp"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type extWindowId int

func (id extWindowId) Equal(other tao.PlatformWindowId) bool {
	o, ok := other.(extWindowId)
	return ok && id == o
}
func (id extWindowId) Compare(other tao.PlatformWindowId) int {
	return cmp.Compare(id, other.(extWindowId))
}
func (id extWindowId) String() string { return "ext-win" }

type extDeviceId int

func (id extDeviceId) Equal(other tao.PlatformDeviceId) bool {
	o, ok := other.(extDeviceId)
	return ok && id == o
}
func (id extDeviceId) Compare(other tao.PlatformDeviceId) int {
	return cmp.Compare(id, other.(extDeviceId))
}
func (id extDeviceId) String() string { return "ext-dev" }

type extKeyExtra struct{}

func (extKeyExtra) TextWithAllModifiers() (string, bool) { return "\x01", true }
func (extKeyExtra) KeyWithoutModifiers() tao.Key         { return tao.KeyFromString("a") }

type extIcon struct{ closed bool }

func (i *extIcon) String() string { return "ext-icon" }
func (i *extIcon) Close()         { i.closed = true }

type extIconBackend struct{}

func (extIconBackend) IconFromRGBA(rgba []byte, w, h uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewRgbaIconFromRGBA(rgba, w, h); err != nil {
		return nil, err
	}
	return &extIcon{}, nil
}

type extMonitor struct{ id int }

func (m extMonitor) String() string         { return "ext-mon" }
func (m extMonitor) Name() (string, bool)   { return "ext-mon", true }
func (m extMonitor) Size() dpi.PhysicalSize { return dpi.PhysicalSize{Width: 1920, Height: 1080} }
func (m extMonitor) Position() dpi.PhysicalPosition {
	return dpi.PhysicalPosition{X: 0, Y: 0}
}
func (m extMonitor) ScaleFactor() float64        { return 2.0 }
func (m extMonitor) VideoModes() []tao.VideoMode { return nil }
func (m extMonitor) Equal(o tao.PlatformMonitorHandle) bool {
	om, ok := o.(extMonitor)
	return ok && m.id == om.id
}
func (m extMonitor) Compare(o tao.PlatformMonitorHandle) int {
	return cmp.Compare(m.id, o.(extMonitor).id)
}

type extVideoMode struct {
	mon    tao.MonitorHandle
	closed bool
}

func (v *extVideoMode) String() string         { return "ext-mode" }
func (v *extVideoMode) Size() dpi.PhysicalSize { return dpi.PhysicalSize{Width: 1920, Height: 1080} }
func (v *extVideoMode) BitDepth() uint16       { return 32 }
func (v *extVideoMode) RefreshRate() uint16    { return 60 }
func (v *extVideoMode) Monitor() tao.MonitorHandle {
	return v.mon
}
func (v *extVideoMode) Equal(o tao.PlatformVideoMode) bool {
	_, ok := o.(*extVideoMode)
	return ok
}
func (v *extVideoMode) Close() { v.closed = true }

type extProxy struct{}

func (extProxy) Clone() tao.PlatformEventLoopProxy { return extProxy{} }
func (extProxy) SendEvent(any) error               { return nil }

type extTarget struct{}

func (extTarget) AvailableMonitors() []tao.PlatformMonitorHandle { return nil }
func (extTarget) PrimaryMonitor() (tao.MonitorHandle, bool)      { return tao.MonitorHandle{}, false }
func (extTarget) MonitorFromPoint(float64, float64) (tao.PlatformMonitorHandle, bool) {
	return nil, false
}
func (extTarget) SetDeviceEventFilter(tao.DeviceEventFilter) {}
func (extTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return dpi.PhysicalPositionF64{}, nil
}
func (extTarget) SetProgressBar(tao.ProgressBarState) {}
func (extTarget) SetTheme(*tao.Theme)                 {}

type extLoop struct{ closed bool }

func (l *extLoop) Run(handler tao.EventHandler) {
	target := tao.NewEventLoopWindowTarget(extTarget{})
	cf := tao.DefaultControlFlow()
	handler(tao.EventMainEventsCleared{}, &target, &cf)
}
func (l *extLoop) CreateProxy() tao.PlatformEventLoopProxy         { return extProxy{} }
func (l *extLoop) WindowTarget() tao.PlatformEventLoopWindowTarget { return extTarget{} }
func (l *extLoop) Close()                                          { l.closed = true }

type extLoopBackend struct{}

func (extLoopBackend) NewEventLoop(*tao.PlatformEventLoopAttributes) (tao.PlatformEventLoop, error) {
	return &extLoop{}, nil
}

type extWindow struct{ closed bool }

func (w *extWindow) Id() tao.PlatformWindowId                          { return extWindowId(1) }
func (w *extWindow) ScaleFactor() float64                              { return 1.0 }
func (w *extWindow) RequestRedraw()                                    {}
func (w *extWindow) InnerPosition() (dpi.PhysicalPosition, error)      { return dpi.PhysicalPosition{}, nil }
func (w *extWindow) OuterPosition() (dpi.PhysicalPosition, error)      { return dpi.PhysicalPosition{}, nil }
func (w *extWindow) SetOuterPosition(dpi.Position)                     {}
func (w *extWindow) InnerSize() dpi.PhysicalSize                       { return dpi.PhysicalSize{} }
func (w *extWindow) SetInnerSize(dpi.Size)                             {}
func (w *extWindow) OuterSize() dpi.PhysicalSize                       { return dpi.PhysicalSize{} }
func (w *extWindow) SetMinInnerSize(dpi.Size)                          {}
func (w *extWindow) SetMaxInnerSize(dpi.Size)                          {}
func (w *extWindow) SetInnerSizeConstraints(tao.WindowSizeConstraints) {}
func (w *extWindow) SetTitle(string)                                   {}
func (w *extWindow) Title() string                                     { return "" }
func (w *extWindow) SetVisible(bool)                                   {}
func (w *extWindow) SetFocus()                                         {}
func (w *extWindow) SetFocusable(bool)                                 {}
func (w *extWindow) IsFocused() bool                                   { return false }
func (w *extWindow) IsAlwaysOnTop() bool                               { return false }
func (w *extWindow) SetResizable(bool)                                 {}
func (w *extWindow) SetMinimizable(bool)                               {}
func (w *extWindow) SetMaximizable(bool)                               {}
func (w *extWindow) SetClosable(bool)                                  {}
func (w *extWindow) SetMinimized(bool)                                 {}
func (w *extWindow) SetMaximized(bool)                                 {}
func (w *extWindow) IsMaximized() bool                                 { return false }
func (w *extWindow) IsMinimized() bool                                 { return false }
func (w *extWindow) IsVisible() bool                                   { return false }
func (w *extWindow) IsResizable() bool                                 { return false }
func (w *extWindow) IsMinimizable() bool                               { return false }
func (w *extWindow) IsMaximizable() bool                               { return false }
func (w *extWindow) IsClosable() bool                                  { return false }
func (w *extWindow) IsDecorated() bool                                 { return false }
func (w *extWindow) SetFullscreen(*tao.Fullscreen) error               { return nil }
func (w *extWindow) Fullscreen() *tao.Fullscreen                       { return nil }
func (w *extWindow) SetDecorations(bool)                               {}
func (w *extWindow) SetAlwaysOnBottom(bool)                            {}
func (w *extWindow) SetAlwaysOnTop(bool)                               {}
func (w *extWindow) SetWindowIcon(*tao.Icon)                           {}
func (w *extWindow) SetImePosition(dpi.Position)                       {}
func (w *extWindow) SetProgressBar(tao.ProgressBarState)               {}
func (w *extWindow) RequestUserAttention(*tao.UserAttentionType)       {}
func (w *extWindow) Theme() tao.Theme                                  { return tao.ThemeLight }
func (w *extWindow) SetTheme(*tao.Theme)                               {}
func (w *extWindow) SetContentProtection(bool)                         {}
func (w *extWindow) SetVisibleOnAllWorkspaces(bool)                    {}
func (w *extWindow) SetBackgroundColor(*tao.RGBA)                      {}
func (w *extWindow) SetCursorIcon(tao.CursorIcon)                      {}
func (w *extWindow) SetCursorPosition(dpi.Position) tao.ExternalError {
	return nil
}
func (w *extWindow) SetCursorGrab(bool) tao.ExternalError                   { return nil }
func (w *extWindow) SetCursorVisible(bool)                                  {}
func (w *extWindow) DragWindow() tao.ExternalError                          { return nil }
func (w *extWindow) DragResizeWindow(tao.ResizeDirection) tao.ExternalError { return nil }
func (w *extWindow) SetIgnoreCursorEvents(bool) tao.ExternalError           { return nil }
func (w *extWindow) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return dpi.PhysicalPositionF64{}, nil
}
func (w *extWindow) CurrentMonitor() (tao.MonitorHandle, bool) { return tao.MonitorHandle{}, false }
func (w *extWindow) MonitorFromPoint(float64, float64) (tao.MonitorHandle, bool) {
	return tao.MonitorHandle{}, false
}
func (w *extWindow) AvailableMonitors() []tao.PlatformMonitorHandle { return nil }
func (w *extWindow) PrimaryMonitor() (tao.MonitorHandle, bool)      { return tao.MonitorHandle{}, false }
func (w *extWindow) Close()                                         { w.closed = true }

type extWindowBackend struct{}

func (extWindowBackend) NewWindow(tao.PlatformEventLoopWindowTarget, tao.WindowAttributes, tao.PlatformSpecificWindowBuilderAttributes) (tao.PlatformWindow, error) {
	return &extWindow{}, nil
}

func TestExternalPlatformPackageContract(t *testing.T) {
	// Event loop builder with PlatformSpecific
	elb := tao.NewEventLoopBuilder()
	elb.PlatformSpecific = "win-loop-opts"
	el, err := elb.Build(extLoopBackend{})
	if err != nil {
		t.Fatalf("elb.Build: %v", err)
	}
	target := el.WindowTarget()
	if target.Platform() == nil {
		t.Fatal("target.Platform() is nil")
	}

	// Window builder with PlatformSpecific, window extension access, and helpers
	wb := tao.NewWindowBuilder()
	wb.PlatformSpecific = "win-opts"
	win, err := wb.Build(extWindowBackend{}, &target)
	if err != nil {
		t.Fatalf("wb.Build: %v", err)
	}
	if _, ok := win.Inner().(*extWindow); !ok {
		t.Fatal("win.Inner() did not return *extWindow")
	}
	if _, ok := win.Id().Inner().(extWindowId); !ok {
		t.Fatal("win.Id().Inner() did not return extWindowId")
	}

	// KeyEvent extras, DeviceId, MonitorHandle, VideoMode, Icon, helpers
	ke := tao.KeyEvent{PlatformSpecific: extKeyExtra{}}
	if s, ok := ke.TextWithAllModifiers(); !ok || s != "\x01" {
		t.Fatalf("TextWithAllModifiers = (%q, %v)", s, ok)
	}
	dev := tao.NewDeviceId(extDeviceId(9))
	if dev.Inner() == nil {
		t.Fatal("dev.Inner() is nil")
	}
	mon := tao.NewMonitorHandle(extMonitor{id: 1})
	if mon.Inner() == nil {
		t.Fatal("mon.Inner() is nil")
	}
	vm := tao.NewVideoMode(&extVideoMode{mon: mon})
	if vm.Inner() == nil {
		t.Fatal("vm.Inner() is nil")
	}
	vm.Close()
	icon, iconErr := tao.IconFromRGBA(extIconBackend{}, []byte{1, 2, 3, 4}, 1, 1)
	if iconErr != nil || icon.Inner() == nil {
		t.Fatalf("IconFromRGBA failed: %v", iconErr)
	}
	icon.Close()

	_, _ = tao.HitTest(0, 0, 100, 100, 1, 50, 5, 5)
	_, _ = tao.ExtractWidthHeight(dpi.PhysicalSize{Width: 10, Height: 20})
	_ = tao.NewOsErrorFromCaller(tao.NewNotSupportedError())
	_ = tao.NewWindowId(extWindowId(2))
	_ = tao.NewEventLoopProxy(extProxy{})
	_ = tao.NewEventLoopFromPlatform(&extLoop{})
	_ = tao.WrapWindow(&extWindow{})
	_ = tao.NewIcon(&extIcon{})

	if err := win.Close(); err != nil {
		t.Fatalf("win.Close: %v", err)
	}
	if !win.Inner().(*extWindow).closed {
		t.Fatal("win.Close did not close platform window")
	}
	el.Close()
	if !el.Platform().(*extLoop).closed {
		t.Fatal("el.Close did not close platform loop")
	}
}
