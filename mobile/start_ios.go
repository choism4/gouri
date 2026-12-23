// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0 OR MIT
// Translated from tauri-macros 2.7.6, src/mobile.rs.
// iOS start_app and stop_unwind only. The typed host is original.
package main

/*
#include <stdlib.h>
#include <stdint.h>
void gouri_log_stdout(void);
void gouri_sample(uintptr_t,int);
int gouri_main_thread(void);
uintptr_t gouri_shared_app(void);
int gouri_ui_main(int, uintptr_t, uintptr_t, uintptr_t);
uintptr_t gouri_string_alloc(void);
uintptr_t gouri_string_init(uintptr_t, const char *);
uintptr_t gouri_string_append(uintptr_t, uintptr_t);
const char *gouri_utf8(uintptr_t);
void gouri_version(long *,long *,long *);
uintptr_t gouri_default_mode(void);
uintptr_t gouri_common_modes(void);
*/
import "C"

import (
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"unsafe"

	"github.com/choism4/gouri/internal/port/tao/platform"
	ios "github.com/choism4/gouri/internal/port/tao/platform_impl/ios"
	"github.com/ebitengine/purego"
)

type appleHost struct{}

func (appleHost) IsMainThread() bool         { return C.gouri_main_thread() != 0 }
func (appleHost) SharedApplication() uintptr { return uintptr(C.gouri_shared_app()) }
func (appleHost) OperatingSystemVersion() (int, int, int) {
	var a, b, c C.long
	C.gouri_version(&a, &b, &c)
	return int(a), int(b), int(c)
}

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

func frameworks() ios.Frameworks {
	f := ios.Frameworks{
		DefaultMode: uintptr(C.gouri_default_mode()), CommonModes: uintptr(C.gouri_common_modes()),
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
	C.gouri_log_stdout()
	host := appleHost{}
	api := frameworks()
	major, _, _ := platform.OperatingSystemVersion(host)
	if major <= 0 || api.CFRunLoopGetMain() == 0 || api.DefaultMode == 0 || api.CommonModes == 0 {
		panic("invalid iOS bootstrap")
	}
	runSample(host, api)
}

//export gouri_event
func gouri_event(kind C.int, a, b, c C.uintptr_t) {
	ios.GuardCallback(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		nativeEvent(int(kind), uintptr(a), uintptr(b), uintptr(c))
	}, func(failure any) { slog.Error("tao: UIKit callback failed", "panic", failure); C.gouri_sample(0, 4) })
}
