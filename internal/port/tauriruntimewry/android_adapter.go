// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Android adapter for tauri-runtime-wry 2.12.5 src/lib.rs and src/webview.rs.
// The shared runtime owns the tao worker thread. Android owns the distinct
// Java UI thread. JNI objects are borrowed only inside wry's local frame.
package tauriruntimewry

import (
	"github.com/choism4/gouri/internal/port/tao"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/wry"
	jni "github.com/choism4/gouri/internal/port/wry/android"
)

type androidSystem struct {
	UnsupportedSystem
	backend  *a.Backend
	attached *a.EventLoop
	pipe     *jni.MainPipe
	thread   func() uint64
	exit     func(int)
}

var _ System = (*androidSystem)(nil)

func (*androidSystem) OS() OS                  { return OSAndroid }
func (s *androidSystem) CurrentThread() uint64 { return s.thread() }
func (s *androidSystem) NewEventLoop(EventLoopOptions) (tao.EventLoop, error) {
	// ndk_glue starts the worker and attaches its looper before returning
	// to Activity.onCreate. Transfer that loop exactly once.
	if s.attached == nil {
		return tao.EventLoop{}, rt.UnsupportedError{}
	}
	if !s.backend.Native.Owner() {
		return tao.EventLoop{}, a.ErrWrongThread
	}
	l := s.attached
	s.attached = nil
	return tao.NewEventLoopFromPlatform(l), nil
}
func (*androidSystem) RunReturn(l tao.EventLoop, h tao.EventHandler) (int32, error) {
	return l.Platform().(*a.EventLoop).RunReturn(h)
}
func (s *androidSystem) Exit(code int32) { s.exit(int(code)) }

type androidIcons struct{}

func (androidIcons) String() string { return "NoIcon" }
func (androidIcons) Close()         {}

func (androidIcons) IconFromRGBA(b []byte, w, h uint32) (tao.PlatformIcon, tao.BadIcon) {
	if _, err := tao.NewNoIconFromRGBA(b, w, h); err != nil {
		return nil, err
	}
	return androidIcons{}, nil
}
func (*androidSystem) Icons() tao.IconBackend               { return androidIcons{} }
func (s *androidSystem) Windows() tao.PlatformWindowBackend { return s.backend }
func (*androidSystem) BuilderAttributes(p PlatformAttributes) tao.PlatformSpecificWindowBuilderAttributes {
	return a.PlatformSpecificWindowBuilderAttributes{ActivityName: p.ActivityName, CreatedByActivityName: p.CreatedByActivityName}
}
func (s *androidSystem) Webviews() wry.WebViewBackend     { return s.pipe }
func (*androidSystem) WebContexts() wry.WebContextFactory { return nil }
func (*androidSystem) DisplayHandle(t tao.EventLoopWindowTarget) (any, error) {
	return t.Platform().(*a.EventLoopWindowTarget).RawDisplayHandleRWH06()
}
func (*androidSystem) RawWindow(*tao.Window) rt.RawWindow        { return rt.RawWindow{} }
func (*androidSystem) WorkArea(m tao.MonitorHandle) PhysicalRect { return MobileWorkArea(m) }
func (*androidSystem) SetEnabled(*tao.Window, bool)              {}
func (*androidSystem) IsEnabled(*tao.Window) bool                { return true }
func (*androidSystem) Center(*tao.Window)                        {}
func (*androidSystem) ResizeHandler() ResizeHandler              { return nil }

func (*androidSystem) WindowHandle(w *tao.Window) (any, error) {
	window := w.Inner().(*a.Window)
	// Resolve at use time. Rotation replaces the manager, and a recycled
	// activity ID must not give an old window access to its new owner.
	return jni.WindowHandle(func(e jni.Env) (jni.Ref, error) {
		frame, ok := e.(interface{ TaoEnv() a.Env })
		if !ok {
			return 0, rt.UnsupportedError{}
		}
		r, err := window.RawWindowHandleRWH06(frame.TaoEnv())
		return jni.Ref(r), err
	}), nil
}
func (*androidSystem) Webview(_ *tao.Window, v *wry.WebView) (any, func()) {
	return v.Inner().(*jni.InnerWebView).Handle(), nil
}
func (*androidSystem) CreationContext(raw any) rt.CreationContext {
	c := raw.(jni.Context)
	return rt.CreationContext{Env: c.Env, Activity: c.Activity, Webview: c.WebView}
}
func (*androidSystem) ActivityName(w *tao.Window) string { return w.Inner().(*a.Window).ActivityName() }
func (*androidSystem) FindClass(env, activity any, name string) (any, error) {
	e, ok := env.(jni.Env)
	r, valid := activity.(jni.Ref)
	if !ok || !valid || r == 0 {
		return nil, wry.ActivityNotFoundError{}
	}
	cls, err := jni.FindClass(e, r, name)
	if err != nil {
		return nil, err
	}
	return cls, nil
}
func (s *androidSystem) RunOnAndroidContext(f func(any, any, any), dropped func()) {
	s.pipe.DispatchContext(func(c jni.Context) {
		if c.Activity == 0 {
			dropped()
			return
		}
		var view any
		if c.WebView != 0 {
			view = c.WebView
		}
		f(c.Env, c.Activity, view)
	})
}
