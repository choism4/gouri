// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// Translated from tao 0.37.3, src/platform/ios.rs.
// I2 supplies the native objects behind the extension traits.
package platform

type ValidOrientations uint8

const (
	LandscapeAndPortrait ValidOrientations = iota
	Landscape
	Portrait
)

type Idiom uint8

const (
	Unspecified Idiom = iota
	Phone
	Pad
	TV
	CarPlay
)

type ScreenEdge uint8

const (
	EdgeNone   ScreenEdge = 0
	EdgeTop    ScreenEdge = 1
	EdgeLeft   ScreenEdge = 2
	EdgeBottom ScreenEdge = 4
	EdgeRight  ScreenEdge = 8
	EdgeAll               = EdgeTop | EdgeLeft | EdgeBottom | EdgeRight
)

type EventLoopIOS struct{ Native interface{ Idiom() Idiom } }

func (l EventLoopIOS) Idiom() Idiom { return l.Native.Idiom() }

// The three UIKit handles are borrowed until the window is destroyed.
type WindowIOS struct {
	Native interface {
		UIWindow() uintptr
		UIViewController() uintptr
		UIView() uintptr
		SetScaleFactor(float64)
		SetValidOrientations(ValidOrientations)
		SetPrefersHomeIndicatorHidden(bool)
		SetPreferredScreenEdgesDeferringSystemGestures(ScreenEdge)
		SetPrefersStatusBarHidden(bool)
		SetBadgeCount(int32)
		SceneIdentifier() string
	}
}

func (w WindowIOS) UIWindow() uintptr                        { return w.Native.UIWindow() }
func (w WindowIOS) UIViewController() uintptr                { return w.Native.UIViewController() }
func (w WindowIOS) UIView() uintptr                          { return w.Native.UIView() }
func (w WindowIOS) SetScaleFactor(f float64)                 { w.Native.SetScaleFactor(f) }
func (w WindowIOS) SetValidOrientations(o ValidOrientations) { w.Native.SetValidOrientations(o) }
func (w WindowIOS) SetPrefersHomeIndicatorHidden(b bool)     { w.Native.SetPrefersHomeIndicatorHidden(b) }
func (w WindowIOS) SetPreferredScreenEdgesDeferringSystemGestures(e ScreenEdge) {
	w.Native.SetPreferredScreenEdgesDeferringSystemGestures(e)
}
func (w WindowIOS) SetPrefersStatusBarHidden(b bool) { w.Native.SetPrefersStatusBarHidden(b) }
func (w WindowIOS) SetBadgeCount(n int32)            { w.Native.SetBadgeCount(n) }
func (w WindowIOS) SceneIdentifier() string          { return w.Native.SceneIdentifier() }

type EventLoopWindowTargetIOS struct{ Badge func(int32) }

func (t EventLoopWindowTargetIOS) SetBadgeCount(n int32) { t.Badge(n) }

type WindowBuilderIOS struct {
	RootViewClass                               uintptr
	ScaleFactor                                 *float64
	ValidOrientations                           ValidOrientations
	PrefersHomeIndicatorHidden                  bool
	PreferredScreenEdgesDeferringSystemGestures ScreenEdge
	PrefersStatusBarHidden                      bool
	RequestingSceneIdentifier                   *string
}

func (b WindowBuilderIOS) WithRootViewClass(c uintptr) WindowBuilderIOS {
	if c == 0 {
		panic("null root view class")
	}
	b.RootViewClass = c
	return b
}
func (b WindowBuilderIOS) WithScaleFactor(f float64) WindowBuilderIOS { b.ScaleFactor = &f; return b }
func (b WindowBuilderIOS) WithValidOrientations(o ValidOrientations) WindowBuilderIOS {
	b.ValidOrientations = o
	return b
}
func (b WindowBuilderIOS) WithPrefersHomeIndicatorHidden(v bool) WindowBuilderIOS {
	b.PrefersHomeIndicatorHidden = v
	return b
}
func (b WindowBuilderIOS) WithPreferredScreenEdgesDeferringSystemGestures(e ScreenEdge) WindowBuilderIOS {
	b.PreferredScreenEdgesDeferringSystemGestures = e
	return b
}
func (b WindowBuilderIOS) WithPrefersStatusBarHidden(v bool) WindowBuilderIOS {
	b.PrefersStatusBarHidden = v
	return b
}
func (b WindowBuilderIOS) WithRequestingSceneIdentifier(s string) WindowBuilderIOS {
	b.RequestingSceneIdentifier = &s
	return b
}

type MonitorHandleIOS[V any] struct {
	Inner interface {
		UIScreen() uintptr
		PreferredVideoMode() V
	}
}

func (m MonitorHandleIOS[V]) UIScreen() uintptr     { return m.Inner.UIScreen() }
func (m MonitorHandleIOS[V]) PreferredVideoMode() V { return m.Inner.PreferredVideoMode() }

func OperatingSystemVersion(processInfo interface{ OperatingSystemVersion() (int, int, int) }) (int, int, int) {
	return processInfo.OperatingSystemVersion()
}
