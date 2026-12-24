// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Original typed adapter for the non-ARC iOS archive.
package main

/*
#include "loop_ios.h"
*/
import "C"

import (
	"log/slog"
	"os"

	t "github.com/choism4/gouri/internal/port/tao"
	p "github.com/choism4/gouri/internal/port/tao/platform"
	ios "github.com/choism4/gouri/internal/port/tao/platform_impl/ios"
)

var loop *ios.EventLoop

func runSample(h appleHost, api ios.Frameworks) {
	loop = ios.NewEventLoop(h, api, ios.Callbacks{
		Begin: uintptr(C.gouri_callback(0)), MainEnd: uintptr(C.gouri_callback(1)), End: uintptr(C.gouri_callback(2)),
		Timer: uintptr(C.gouri_callback(3)), Perform: uintptr(C.gouri_callback(4)),
		InvalidateObserver: func(id uintptr) { C.gouri_invalidate(C.uintptr_t(id)) },
	})
	switch os.Getenv("GOURI_RUNTIME_SAMPLE") {
	case "1":
		runIOSRuntime()
		return
	case "document":
		runDocument()
		return
	}
	t.NewEventLoopFromPlatform(loop).Run(func(event t.Event, _ *t.EventLoopWindowTarget, flow *t.ControlFlow) {
		switch e := event.(type) {
		case t.EventNewEvents:
			if _, init := e.Cause.(t.StartCauseInit); init {
				*flow = t.ControlFlowWait{}
				attachSample(nil)
			}
		case t.EventSceneRequested:
			name := appleHost{}.SceneID(e.Scene())
			attachSample(&name)
		case t.EventWindow:
			switch e.Event.(type) {
			case t.WindowEventDestroyed:
				closeSample(e.WindowId)
			case t.WindowEventSuspended:
				C.gouri_sample(0, 1)
			case t.WindowEventResumed:
				C.gouri_sample(0, 2)
			}
		}
	})
}

func attachSample(requester *string) {
	w, err := loop.NewWindow(loop, t.WindowAttributes{}, p.WindowBuilderIOS{RequestingSceneIdentifier: requester})
	if err != nil {
		panic(err)
	}
	root := w.(*ios.Window).UIView()
	C.gouri_sample(C.uintptr_t(root), 0)
	exerciseWebKit(t.NewWindowId(w.Id()), root)
}

func (h appleHost) Version() ios.NSOperatingSystemVersion {
	a, b, c := h.OperatingSystemVersion()
	return ios.NSOperatingSystemVersion{Major: a, Minor: b, Patch: c}
}

func (appleHost) Idiom() p.Idiom { return ios.UIUserInterfaceIdiom(C.gouri_callback(5)).Idiom() }
func cbool(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func cbox(r ios.CGRect) C.Box {
	return C.Box{x: C.double(r.Origin.X), y: C.double(r.Origin.Y), w: C.double(r.Size.Width), h: C.double(r.Size.Height)}
}

func unbox(r C.Box) ios.CGRect {
	return ios.NewCGRect(ios.CGPoint{X: float64(r.x), Y: float64(r.y)}, ios.NewCGSize(float64(r.w), float64(r.h)))
}

func list(kind int, id uintptr) []uintptr {
	arr := C.gouri_list(C.int(kind), C.uintptr_t(id))
	result := make([]uintptr, int(C.gouri_count(arr)))
	for i := range result {
		result[i] = uintptr(C.gouri_at(arr, C.long(i)))
	}
	return result
}

func (appleHost) Windows(id uintptr) []uintptr { return list(0, id) }
func (appleHost) Scenes() []uintptr            { return list(1, 0) }
func (appleHost) Screens() []uintptr           { return list(2, 0) }
func (appleHost) Modes(id uintptr) []uintptr   { return list(3, id) }

func nativeEvent(kind int, a, b, c uintptr) {
	switch kind {
	case C.BeginTurn:
		loop.Wakeup()
	case C.MainEnd:
		loop.MainEventsCleared()
	case C.EndTurn:
		loop.EventsCleared()
	case C.Launch:
		loop.DidFinishLaunching()
	case C.Connect:
		if (appleHost{}).SceneManifest() {
			C.gouri_sample(0, 3)
		}
		loop.ConnectScene(a, b)
	case C.Disconnect:
		loop.DisconnectScene(a)
	case C.Active:
		loop.SceneActive(a)
	case C.Resign:
		loop.Resign(a)
	case C.Foreground:
		loop.Foreground(a)
	case C.Terminate:
		loop.Terminate()
	case C.Draw:
		loop.Draw(a)
	case C.Layout:
		loop.Layout(a)
	case C.ScaleChanged:
		if err := loop.ScaleChanged(a); err != nil {
			slog.Error("tao: " + err.Error())
		}
	case C.Key:
		loop.Key(a, b != 0)
	case C.Touches:
		var touches []ios.Touch
		for _, id := range list(4, b) {
			x := C.gouri_touch(C.uintptr_t(id), C.uintptr_t(c))
			touches = append(touches, ios.Touch{ID: id, Phase: ios.UITouchPhase(x.phase), Type: ios.UITouchType(x.kind), Capability: ios.UIForceTouchCapability(x.capability), Location: ios.CGPoint{X: float64(x.x), Y: float64(x.y)}, Force: float64(x.force), Maximum: float64(x.maximum), Altitude: float64(x.altitude)})
		}
		if err := loop.Touches(a, touches); err != nil {
			slog.Error("tao: " + err.Error())
		}
	case C.Keyboard:
		loop.KeyboardChanged(unbox(C.gouri_keyboard(C.uintptr_t(a))), unbox(C.gouri_keyboard(C.uintptr_t(b))))
	case C.ActivationError:
		slog.Error("tao: error activating scene: " + C.GoString(C.gouri_utf8(C.uintptr_t(a))))
	case C.OldSDK:
		slog.Warn("tao: minimal scene controls require iOS SDK 26")
	case C.OpenURLs:
		var urls []string
		for _, id := range list(5, a) {
			urls = append(urls, C.GoString(C.gouri_url(C.uintptr_t(id))))
		}
		loop.OpenURLs(C.GoString(C.gouri_utf8(C.uintptr_t(b))), urls)
	}
}

func (appleHost) Retain(a uintptr)              { C.gouri_Retain(C.uintptr_t(a)) }
func (appleHost) Release(a uintptr)             { C.gouri_Release(C.uintptr_t(a)) }
func (appleHost) RetainCount(a uintptr) int     { return int(C.gouri_RetainCount(C.uintptr_t(a))) }
func (appleHost) IsWindowScene(a uintptr) bool  { return C.gouri_IsWindowScene(C.uintptr_t(a)) != 0 }
func (appleHost) SceneID(a uintptr) string      { return C.GoString(C.gouri_SceneID(C.uintptr_t(a))) }
func (appleHost) Scene(a uintptr) uintptr       { return uintptr(C.gouri_Scene(C.uintptr_t(a))) }
func (appleHost) Active(a uintptr) bool         { return C.gouri_Active(C.uintptr_t(a)) != 0 }
func (appleHost) MultipleScenes() bool          { return C.gouri_MultipleScenes() != 0 }
func (appleHost) SceneManifest() bool           { return C.gouri_SceneManifest() != 0 }
func (appleHost) DestroySession(a uintptr)      { C.gouri_DestroySession(C.uintptr_t(a)) }
func (appleHost) SetScene(a uintptr, b uintptr) { C.gouri_SetScene(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) NewView(a uintptr, b ios.CGRect) uintptr {
	return uintptr(C.gouri_NewView(C.uintptr_t(a), cbox(b)))
}

func (appleHost) GPU(a uintptr) bool                { return C.gouri_GPU(C.uintptr_t(a)) != 0 }
func (appleHost) NewController() uintptr            { return uintptr(C.gouri_NewController()) }
func (appleHost) NewWindow(a ios.CGRect) uintptr    { return uintptr(C.gouri_NewWindow(cbox(a))) }
func (appleHost) SetView(a uintptr, b uintptr)      { C.gouri_SetView(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) SetRoot(a uintptr, b uintptr)      { C.gouri_SetRoot(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) SetScreen(a uintptr, b uintptr)    { C.gouri_SetScreen(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) Screen(a uintptr) uintptr          { return uintptr(C.gouri_Screen(C.uintptr_t(a))) }
func (appleHost) MakeKey(a uintptr)                 { C.gouri_MakeKey(C.uintptr_t(a)) }
func (appleHost) SetHidden(a uintptr, b bool)       { C.gouri_SetHidden(C.uintptr_t(a), cbool(b)) }
func (appleHost) Hidden(a uintptr) bool             { return C.gouri_Hidden(C.uintptr_t(a)) != 0 }
func (appleHost) Display(a uintptr)                 { C.gouri_Display(C.uintptr_t(a)) }
func (appleHost) SetScale(a uintptr, b float64)     { C.gouri_SetScale(C.uintptr_t(a), C.double(b)) }
func (appleHost) Scale(a uintptr) float64           { return float64(C.gouri_Scale(C.uintptr_t(a))) }
func (appleHost) ScreenScale(a uintptr) float64     { return float64(C.gouri_ScreenScale(C.uintptr_t(a))) }
func (appleHost) Bounds(a uintptr) ios.CGRect       { return unbox(C.gouri_Bounds(C.uintptr_t(a))) }
func (appleHost) Frame(a uintptr) ios.CGRect        { return unbox(C.gouri_Frame(C.uintptr_t(a))) }
func (appleHost) SetFrame(a uintptr, b ios.CGRect)  { C.gouri_SetFrame(C.uintptr_t(a), cbox(b)) }
func (appleHost) SetBounds(a uintptr, b ios.CGRect) { C.gouri_SetBounds(C.uintptr_t(a), cbox(b)) }
func (appleHost) Convert(a uintptr, b uintptr, c ios.CGRect, d bool) ios.CGRect {
	return unbox(C.gouri_Convert(C.uintptr_t(a), C.uintptr_t(b), cbox(c), cbool(d)))
}

func (appleHost) Insets(a uintptr) ios.UIEdgeInsets {
	q := C.gouri_Insets(C.uintptr_t(a))
	return ios.UIEdgeInsets{Top: float64(q.x), Left: float64(q.y), Bottom: float64(q.w), Right: float64(q.h)}
}

func (appleHost) StatusFrame() ios.CGRect    { return unbox(C.gouri_StatusFrame()) }
func (appleHost) SetBadge(a int32)           { C.gouri_SetBadge(C.int32_t(a)) }
func (appleHost) MainScreen() uintptr        { return uintptr(C.gouri_MainScreen()) }
func (appleHost) Mirrored(a uintptr) uintptr { return uintptr(C.gouri_Mirrored(C.uintptr_t(a))) }
func (appleHost) NativeBounds(a uintptr) ios.CGRect {
	return unbox(C.gouri_NativeBounds(C.uintptr_t(a)))
}

func (appleHost) NativeScale(a uintptr) float64 { return float64(C.gouri_NativeScale(C.uintptr_t(a))) }
func (appleHost) Preferred(a uintptr) uintptr   { return uintptr(C.gouri_Preferred(C.uintptr_t(a))) }
func (appleHost) ModeSize(a uintptr) ios.CGSize { return unbox(C.gouri_ModeSize(C.uintptr_t(a))).Size }
func (appleHost) FPS(a uintptr) int             { return int(C.gouri_FPS(C.uintptr_t(a))) }
func (appleHost) SetMode(a uintptr, b uintptr)  { C.gouri_SetMode(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) DisableOverscan(a uintptr)     { C.gouri_DisableOverscan(C.uintptr_t(a)) }
func (appleHost) Activate(a uintptr, b uintptr, c bool) {
	C.gouri_Activate(C.uintptr_t(a), C.uintptr_t(b), cbool(c))
}

func (appleHost) SetProperty(a uintptr, b ios.Property, c uint) {
	C.gouri_SetProperty(C.uintptr_t(a), C.int(b), C.ulong(c))
}

func (appleHost) RegisterDelegates() { C.gouri_RegisterDelegates() }
