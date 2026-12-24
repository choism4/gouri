//go:build ios && cgo

// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// iOS c-archive host for the Baseline sample app (org.example.baseline).
// Exports start_app (checked by internal/port/tauricli/mobile/ios/xcode_script.go)
// plus gouri_event, GouriPluginReply, and GouriChannelData.
package main

/*
#cgo CFLAGS: -fno-objc-arc
#cgo LDFLAGS: -framework Foundation -framework UIKit -framework CoreFoundation -framework WebKit -framework Security
#include <stdlib.h>
#include "ios_host.h"
*/
import "C"

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao/platform"
	ios "github.com/choism4/gouri/internal/port/tao/platform_impl/ios"
	"github.com/choism4/gouri/internal/port/tauri"
	rw "github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils/acl"
	"github.com/ebitengine/purego"
)

func main() {}

var loop *ios.EventLoop

type appleHost struct{}

func (appleHost) IsMainThread() bool         { return C.gouri_main_thread() != 0 }
func (appleHost) SharedApplication() uintptr { return uintptr(C.gouri_shared_app()) }
func (appleHost) OperatingSystemVersion() (int, int, int) {
	var a, b, c C.long
	C.gouri_version(&a, &b, &c)
	return int(a), int(b), int(c)
}
func (h appleHost) Version() ios.NSOperatingSystemVersion {
	a, b, c := h.OperatingSystemVersion()
	return ios.NSOperatingSystemVersion{Major: a, Minor: b, Patch: c}
}
func (appleHost) Idiom() platform.Idiom { return ios.UIUserInterfaceIdiom(C.gouri_callback(5)).Idiom() }
func (appleHost) Strings() ios.NSStringRust {
	return ios.NSStringRust{
		Alloc: func() uintptr { return uintptr(C.gouri_string_alloc()) },
		InitWithUTF8String: func(obj uintptr, s string) uintptr {
			raw := C.CString(s)
			defer C.free(unsafe.Pointer(raw))
			return uintptr(C.gouri_string_init(C.uintptr_t(obj), raw))
		},
		StringByAppendingString: func(obj, other uintptr) uintptr {
			return uintptr(C.gouri_string_append(C.uintptr_t(obj), C.uintptr_t(other)))
		},
		UTF8String: func(obj uintptr) string { return C.GoString(C.gouri_utf8(C.uintptr_t(obj))) },
	}
}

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
func (appleHost) Retain(a uintptr)             { C.gouri_Retain(C.uintptr_t(a)) }
func (appleHost) Release(a uintptr)            { C.gouri_Release(C.uintptr_t(a)) }
func (appleHost) RetainCount(a uintptr) int    { return int(C.gouri_RetainCount(C.uintptr_t(a))) }
func (appleHost) IsWindowScene(a uintptr) bool { return C.gouri_IsWindowScene(C.uintptr_t(a)) != 0 }
func (appleHost) SceneID(a uintptr) string     { return C.GoString(C.gouri_SceneID(C.uintptr_t(a))) }
func (appleHost) Scene(a uintptr) uintptr      { return uintptr(C.gouri_Scene(C.uintptr_t(a))) }
func (appleHost) Active(a uintptr) bool        { return C.gouri_Active(C.uintptr_t(a)) != 0 }
func (appleHost) MultipleScenes() bool         { return C.gouri_MultipleScenes() != 0 }
func (appleHost) SceneManifest() bool          { return C.gouri_SceneManifest() != 0 }
func (appleHost) DestroySession(a uintptr)     { C.gouri_DestroySession(C.uintptr_t(a)) }
func (appleHost) SetScene(a, b uintptr)        { C.gouri_SetScene(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) NewView(a uintptr, b ios.CGRect) uintptr {
	return uintptr(C.gouri_NewView(C.uintptr_t(a), cbox(b)))
}
func (appleHost) GPU(a uintptr) bool             { return C.gouri_GPU(C.uintptr_t(a)) != 0 }
func (appleHost) NewController() uintptr         { return uintptr(C.gouri_NewController()) }
func (appleHost) NewWindow(a ios.CGRect) uintptr { return uintptr(C.gouri_NewWindow(cbox(a))) }
func (appleHost) SetView(a, b uintptr)           { C.gouri_SetView(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) SetRoot(a, b uintptr)           { C.gouri_SetRoot(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) SetScreen(a, b uintptr)         { C.gouri_SetScreen(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) Screen(a uintptr) uintptr       { return uintptr(C.gouri_Screen(C.uintptr_t(a))) }
func (appleHost) MakeKey(a uintptr)              { C.gouri_MakeKey(C.uintptr_t(a)) }
func (appleHost) SetHidden(a uintptr, b bool)    { C.gouri_SetHidden(C.uintptr_t(a), cbool(b)) }
func (appleHost) Hidden(a uintptr) bool          { return C.gouri_Hidden(C.uintptr_t(a)) != 0 }
func (appleHost) Display(a uintptr)              { C.gouri_Display(C.uintptr_t(a)) }
func (appleHost) SetScale(a uintptr, b float64)  { C.gouri_SetScale(C.uintptr_t(a), C.double(b)) }
func (appleHost) Scale(a uintptr) float64        { return float64(C.gouri_Scale(C.uintptr_t(a))) }
func (appleHost) ScreenScale(a uintptr) float64  { return float64(C.gouri_ScreenScale(C.uintptr_t(a))) }
func (appleHost) Bounds(a uintptr) ios.CGRect    { return unbox(C.gouri_Bounds(C.uintptr_t(a))) }
func (appleHost) Frame(a uintptr) ios.CGRect     { return unbox(C.gouri_Frame(C.uintptr_t(a))) }
func (appleHost) SetFrame(a uintptr, b ios.CGRect) {
	C.gouri_SetFrame(C.uintptr_t(a), cbox(b))
}
func (appleHost) SetBounds(a uintptr, b ios.CGRect) {
	C.gouri_SetBounds(C.uintptr_t(a), cbox(b))
}
func (appleHost) Convert(a, b uintptr, c ios.CGRect, d bool) ios.CGRect {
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
func (appleHost) SetMode(a, b uintptr)          { C.gouri_SetMode(C.uintptr_t(a), C.uintptr_t(b)) }
func (appleHost) DisableOverscan(a uintptr)     { C.gouri_DisableOverscan(C.uintptr_t(a)) }
func (appleHost) Activate(a, b uintptr, c bool) {
	C.gouri_Activate(C.uintptr_t(a), C.uintptr_t(b), cbool(c))
}
func (appleHost) SetProperty(a uintptr, b ios.Property, c uint) {
	C.gouri_SetProperty(C.uintptr_t(a), C.int(b), C.ulong(c))
}
func (appleHost) RegisterDelegates() { C.gouri_RegisterDelegates() }

func frameworks() ios.Frameworks {
	f := ios.Frameworks{
		DefaultMode: uintptr(C.gouri_default_mode()),
		CommonModes: uintptr(C.gouri_common_modes()),
		UIApplicationMain: func(argc int32, argv, principal, delegate uintptr) int32 {
			return int32(C.gouri_ui_main(C.int(argc), C.uintptr_t(argv), C.uintptr_t(principal), C.uintptr_t(delegate)))
		},
	}
	purego.RegisterLibFunc(&f.CFRunLoopGetMain, purego.RTLD_DEFAULT, "CFRunLoopGetMain")
	purego.RegisterLibFunc(&f.CFRunLoopWakeUp, purego.RTLD_DEFAULT, "CFRunLoopWakeUp")
	purego.RegisterLibFunc(&f.CFRunLoopObserverCreate, purego.RTLD_DEFAULT, "CFRunLoopObserverCreate")
	purego.RegisterLibFunc(&f.CFRunLoopAddObserver, purego.RTLD_DEFAULT, "CFRunLoopAddObserver")
	purego.RegisterLibFunc(&f.CFRunLoopTimerCreate, purego.RTLD_DEFAULT, "CFRunLoopTimerCreate")
	purego.RegisterLibFunc(&f.CFRunLoopAddTimer, purego.RTLD_DEFAULT, "CFRunLoopAddTimer")
	purego.RegisterLibFunc(&f.CFRunLoopTimerSetNextFireDate, purego.RTLD_DEFAULT, "CFRunLoopTimerSetNextFireDate")
	purego.RegisterLibFunc(&f.CFRunLoopTimerInvalidate, purego.RTLD_DEFAULT, "CFRunLoopTimerInvalidate")
	purego.RegisterLibFunc(&f.CFRunLoopSourceCreate, purego.RTLD_DEFAULT, "CFRunLoopSourceCreate")
	purego.RegisterLibFunc(&f.CFRunLoopAddSource, purego.RTLD_DEFAULT, "CFRunLoopAddSource")
	purego.RegisterLibFunc(&f.CFRunLoopSourceInvalidate, purego.RTLD_DEFAULT, "CFRunLoopSourceInvalidate")
	purego.RegisterLibFunc(&f.CFRunLoopSourceSignal, purego.RTLD_DEFAULT, "CFRunLoopSourceSignal")
	purego.RegisterLibFunc(&f.CFAbsoluteTimeGetCurrent, purego.RTLD_DEFAULT, "CFAbsoluteTimeGetCurrent")
	purego.RegisterLibFunc(&f.CFRelease, purego.RTLD_DEFAULT, "CFRelease")
	return f
}

func recordIOS(value string) {
	home := os.Getenv("HOME")
	if home == "" {
		return
	}
	path := filepath.Join(home, "Documents", "probe.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		slog.Error("probe.log open failed", "error", err)
		return
	}
	defer f.Close()
	if _, err := fmt.Fprintln(f, value); err != nil {
		slog.Error("probe.log write failed", "error", err)
	}
}

//export start_app
func start_app() {
	defer func() {
		if failure := recover(); failure != nil {
			fmt.Fprintln(os.Stderr, "start_app:", failure)
			C.abort()
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	host := appleHost{}
	api := frameworks()
	major, _, _ := platform.OperatingSystemVersion(host)
	if major <= 0 || api.CFRunLoopGetMain() == 0 || api.DefaultMode == 0 || api.CommonModes == 0 {
		panic("invalid iOS bootstrap")
	}
	loop = ios.NewEventLoop(host, api, ios.Callbacks{
		Begin:              uintptr(C.gouri_callback(0)),
		MainEnd:            uintptr(C.gouri_callback(1)),
		End:                uintptr(C.gouri_callback(2)),
		Timer:              uintptr(C.gouri_callback(3)),
		Perform:            uintptr(C.gouri_callback(4)),
		InvalidateObserver: func(id uintptr) { C.gouri_invalidate(C.uintptr_t(id)) },
	})
	if _, err := runSampleApp(rw.Type{System: rw.NativeSystem(loop)}, sampleHooks{
		target:     acl.TargetIOS,
		record:     recordIOS,
		iosCreated: func(any) {},
	}); err != nil {
		panic(err)
	}
}

//export gouri_event
func gouri_event(kind C.int, a, b, c C.uintptr_t) {
	ios.GuardCallback(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if loop == nil {
			return
		}
		switch int(kind) {
		case C.BeginTurn:
			loop.Wakeup()
		case C.MainEnd:
			loop.MainEventsCleared()
		case C.EndTurn:
			loop.EventsCleared()
		case C.Launch:
			loop.DidFinishLaunching()
		case C.Connect:
			loop.ConnectScene(uintptr(a), uintptr(b))
		case C.Disconnect:
			loop.DisconnectScene(uintptr(a))
		case C.Active:
			loop.SceneActive(uintptr(a))
		case C.Resign:
			loop.Resign(uintptr(a))
		case C.Foreground:
			loop.Foreground(uintptr(a))
		case C.Terminate:
			loop.Terminate()
		case C.Draw:
			loop.Draw(uintptr(a))
		case C.Layout:
			loop.Layout(uintptr(a))
		case C.ScaleChanged:
			if err := loop.ScaleChanged(uintptr(a)); err != nil {
				slog.Error("tao: " + err.Error())
			}
		case C.Key:
			loop.Key(uintptr(a), b != 0)
		case C.Touches:
			var touches []ios.Touch
			for _, id := range list(4, uintptr(b)) {
				x := C.gouri_touch(C.uintptr_t(id), C.uintptr_t(c))
				touches = append(touches, ios.Touch{
					ID: id, Phase: ios.UITouchPhase(x.phase), Type: ios.UITouchType(x.kind),
					Capability: ios.UIForceTouchCapability(x.capability),
					Location:   ios.CGPoint{X: float64(x.x), Y: float64(x.y)},
					Force:      float64(x.force), Maximum: float64(x.maximum), Altitude: float64(x.altitude),
				})
			}
			if err := loop.Touches(uintptr(a), touches); err != nil {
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
			for _, id := range list(5, uintptr(a)) {
				urls = append(urls, C.GoString(C.gouri_url(C.uintptr_t(id))))
			}
			loop.OpenURLs(C.GoString(C.gouri_utf8(C.uintptr_t(b))), urls)
		}
	}, func(failure any) { slog.Error("tao: UIKit callback failed", "panic", failure) })
}

//export GouriPluginReply
func GouriPluginReply(id C.intptr_t, ok C.int, data *C.char) {
	defer func() {
		if recover() != nil {
			slog.Error("panic in Swift plugin callback")
		}
	}()
	tauri.HandleIOSPluginResponse(int32(id), int32(ok), C.GoString(data))
}

//export GouriChannelData
func GouriChannelData(id C.uint64_t, data *C.char) {
	defer func() {
		if recover() != nil {
			slog.Error("panic in Swift plugin channel")
		}
	}()
	if err := tauri.SendChannelData(uint64(id), C.GoString(data)); err != nil {
		slog.Error("Swift plugin channel", "error", err)
	}
}
