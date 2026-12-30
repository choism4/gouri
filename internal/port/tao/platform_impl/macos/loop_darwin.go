// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

//go:build darwin && !ios

// CoreFoundation and AppKit bindings for observer.rs and event_loop.rs.
package macos

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/ebitengine/purego"
	o "github.com/ebitengine/purego/objc"
)

func init() { newLoopSystem = func() loopSystem { return &cocoaLoop{} } }

type runLoopAPI struct {
	cfAPI
	appClass, delegateClass, progressClass o.Class
}
type cocoaLoop struct {
	runLoop
	delegate      ID
	progressClass o.Class
}

// The callbacks belong to the process. CF retains no pointers into the Go heap.
var loadLoop = sync.OnceValues(func() (*runLoopAPI, error) {
	if err := objc.LoadFrameworks(); err != nil {
		return nil, err
	}
	const path = "/System/Library/Frameworks/"
	cf, err := purego.Dlopen(path+"CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
	if err != nil {
		return nil, err
	}
	services, err := purego.Dlopen(path+"ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY)
	if err != nil {
		return nil, err
	}
	a := &runLoopAPI{}
	for name, fn := range map[string]any{
		"CFRunLoopGetMain": &a.main, "CFRunLoopWakeUp": &a.wake, "CFRelease": &a.release,
		"CFRunLoopObserverCreate": &a.createObserver, "CFRunLoopAddObserver": &a.addObserver, "CFRunLoopObserverInvalidate": &a.invalidateObserver,
		"CFRunLoopTimerCreate": &a.createTimer, "CFRunLoopAddTimer": &a.addTimer, "CFRunLoopTimerInvalidate": &a.invalidateTimer,
		"CFRunLoopSourceCreate": &a.createSource, "CFRunLoopAddSource": &a.addSource, "CFRunLoopSourceInvalidate": &a.invalidateSource, "CFRunLoopSourceSignal": &a.signal,
		"CFAbsoluteTimeGetCurrent": &a.now, "CFRunLoopTimerSetNextFireDate": &a.setFire,
		"TransformProcessType": &a.transform,
	} {
		lib := cf
		if name == "TransformProcessType" {
			lib = services
		}
		ptr, err := purego.Dlsym(lib, name)
		if err != nil {
			return nil, err
		}
		purego.RegisterFunc(fn, ptr)
	}
	addr, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
	if err != nil {
		return nil, err
	}
	a.common = **(**uintptr)(unsafe.Pointer(&addr))
	a.observer = purego.NewCallback(func(_ uintptr, activity uintptr, _ uintptr) {
		if s := currentLoop; s != nil {
			defer s.stopAppOnPanic()
			objc.AutoreleasePool(func() { s.observe(activity) })
		}
	})
	a.timer = purego.NewCallback(func(uintptr, uintptr) {})
	a.source = purego.NewCallback(func(uintptr) {})
	if err := a.registerClasses("", o.GetProtocol); err != nil {
		return nil, err
	}
	return a, nil
})

// MakeApplication makes the application object of this process, which AppKit does once, of the class that is asked
// first. The loop needs its own class: so this comes before anything else that uses AppKit ahead of the loop.
func MakeApplication() error {
	a, err := loadLoop()
	if err == nil {
		send(ID(a.appClass), "sharedApplication")
	}
	return err
}

func (n *cocoaLoop) install(_ *loopState) error {
	a, err := loadLoop()
	if err != nil {
		return err
	}
	n.cfAPI = &a.cfAPI
	n.progressClass = a.progressClass
	if err := n.setupObservers(); err != nil {
		return err
	}
	application := send(ID(a.appClass), "sharedApplication")
	n.delegate = ID(send(ID(a.delegateClass), "new"))
	if n.delegate == 0 {
		return errors.New("could not create Tao application delegate")
	}
	sys.AutoreleasePool(func() { send(ID(application), "setDelegate:", obj(n.delegate)) })
	return n.setupTimer()
}

func (n *cocoaLoop) ownsDelegate() bool {
	return n.delegate != 0 && ID(send(app(), "delegate")) == n.delegate
}

func (n *cocoaLoop) dispose() {
	if n.delegate != 0 {
		if n.ownsDelegate() {
			send(app(), "setDelegate:", obj(0))
		}
		sys.Release(n.delegate)
		n.delegate = 0
	}
	n.disposeCF()
}

func (n *cocoaLoop) run() { send(app(), "run") }

func (n *cocoaLoop) stopAndPost() {
	target := app()
	send(target, "stop:", obj(0))
	e := send(class("NSEvent"), "otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:", uint(15), NSPoint{}, uint(0), float64(0), int(0), obj(0), int16(0), int(0), int(0))
	send(target, "postEvent:atStart:", e, true)
}

func (n *cocoaLoop) application(sel string) { send(app(), sel, obj(0)) }

func (n *cocoaLoop) policy(p ActivationPolicy) { send(app(), "setActivationPolicy:", int(p)) }

func eachObject(array ID, fn func(ID)) {
	count := get[uint](array, "count")
	for i := uint(0); i < count; i++ {
		fn(ID(send(array, "objectAtIndex:", i)))
	}
}

func (n *cocoaLoop) activate(p ActivationPolicy, ignore bool) {
	n.policy(p)
	eachObject(ID(send(app(), "windows")), func(w ID) {
		if sys.WindowIsVisible(w) {
			sys.WindowMakeKeyAndOrderFront(w)
		}
	})
	send(app(), "activateIgnoringOtherApps:", ignore)
}

func (n *cocoaLoop) transform(show bool) {
	if !show {
		eachObject(ID(send(app(), "windows")), func(w ID) { send(w, "setCanHide:", false) })
	}
	n.transformProcess(show)
}

func methodDef(name string, fn any) o.MethodDef { return o.MethodDef{Cmd: objc.Sel(name), Fn: fn} }

// registerClasses makes the classes. The tests give their names a suffix, since a process can have each name once.
func (a *runLoopAPI) registerClasses(suffix string, lookup func(string) *o.Protocol) error {
	var err error
	a.appClass, err = o.RegisterClass("TaoApp"+suffix, objc.Class("NSApplication"), nil, nil, []o.MethodDef{methodDef("sendEvent:", sendApplicationEvent)})
	if err != nil {
		return err
	}
	a.delegateClass, err = o.RegisterClass("TaoAppDelegateParent"+suffix, objc.Class("NSResponder"), adopted(lookup, "NSApplicationDelegate"), nil, []o.MethodDef{
		methodDef("applicationDidFinishLaunching:", func(o.ID, o.SEL, o.ID) {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				objc.AutoreleasePool(s.launched)
			}
		}),
		methodDef("applicationShouldTerminate:", func(o.ID, o.SEL, o.ID) uint {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				if !inPool(s.shouldTerminate) {
					return 0 // NSTerminateCancel
				}
			}
			return 1 // NSTerminateNow
		}),
		methodDef("applicationWillTerminate:", func(o.ID, o.SEL, o.ID) {
			if s := currentLoop; s != nil {
				s.willTerminate()
			}
		}),
		methodDef("application:openURLs:", func(_ o.ID, _ o.SEL, _ o.ID, urls o.ID) {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				objc.AutoreleasePool(func() {
					var inputs []string
					eachObject(ID(urls), func(u ID) { inputs = append(inputs, objc.GoString(send(u, "absoluteString"))) })
					s.openURLs(inputs)
				})
			}
		}),
		methodDef("application:willContinueUserActivityWithType:", func(_ o.ID, _ o.SEL, _ o.ID, kind o.ID) bool {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				return inPool(func() bool { return browsing(kind) })
			}
			return false
		}),
		methodDef("application:continueUserActivity:restorationHandler:", func(_ o.ID, _ o.SEL, _ o.ID, activity o.ID, _ o.ID) bool {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				return inPool(func() bool {
					if browsing(send(ID(activity), "activityType")) {
						u := send(ID(activity), "webpageURL")
						return s.continueActivity(objc.GoString(send(ID(u), "absoluteString")))
					}
					return false
				})
			}
			return false
		}),
		methodDef("applicationShouldHandleReopen:hasVisibleWindows:", func(_ o.ID, _ o.SEL, _ o.ID, visible bool) bool {
			if s := currentLoop; s != nil {
				defer s.stopAppOnPanic()
				return inPool(func() bool { return s.reopen(visible) })
			}
			return visible
		}),
		methodDef("applicationSupportsSecureRestorableState:", func(o.ID, o.SEL, o.ID) bool { return true }),
	})
	if err != nil {
		return err
	}
	return a.registerProgress(suffix)
}

func inPool(f func() bool) (answer bool) { objc.AutoreleasePool(func() { answer = f() }); return }

func browsing(kind o.ID) bool { return objc.GoString(kind) == "NSUserActivityTypeBrowsingWeb" }

func sendApplicationEvent(self o.ID, cmd o.SEL, event o.ID) {
	if s := currentLoop; s != nil {
		defer s.stopAppOnPanic()
	} else {
		defer recoverCallback("sendEvent:")
	}
	toSuper := func() { objc.SendSuperUintptrWithID(self, objc.Class("NSApplication"), cmd, event) }
	// Like TaoApp::send_event, deliver into AppKit's current event pool.
	// The responder and input method can still use autoreleased objects
	// after the superclass returns and before AppKit finishes this event.
	if s := currentLoop; s != nil {
		native := ID(event)
		e := applicationEvent{kind: get[uint](native, "type"), flags: get[NSEventModifierFlags](native, "modifierFlags")}
		// AppKit raises an exception if an event of another type is asked for these.
		switch e.kind {
		case 5, 6, 7, 27:
			e.deltaX, e.deltaY = get[float64](native, "deltaX"), get[float64](native, "deltaY")
		case 1, 2, 3, 4, 25, 26:
			e.button = uint32(get[int](native, "buttonNumber"))
		case 10, 11, 12:
			keyCode := get[uint16](native, "keyCode")
			clsOf := func(id ID) string {
				if id == 0 {
					return ""
				}
				return objc.GoString(send(id, "className"))
			}
			win := ID(send(native, "window"))
			keyWin := ID(send(ID(self), "keyWindow"))
			modalWin := ID(send(ID(self), "modalWindow"))
			var fr ID
			if keyWin != 0 {
				fr = ID(send(keyWin, "firstResponder"))
			}
			_, _ = fmt.Fprintf(os.Stderr, "[%s] KEY type=%d code=%d flags=0x%x active=%v win=%s keyWin=%s fr=%s modal=%s\n",
				time.Now().Format("15:04:05.000"), e.kind, keyCode, uint64(e.flags),
				get[bool](ID(self), "isActive"), clsOf(win), clsOf(keyWin), clsOf(fr), clsOf(modalWin))
		}
		s.sendEvent(e, func() {
			if window := send(ID(self), "keyWindow"); window != 0 {
				send(ID(window), "sendEvent:", event)
			}
		}, toSuper)
		return
	}
	toSuper()
}

// State is owned by each indicator until its Objective-C dealloc.
var progressStates = map[ID]tao.ProgressState{}

func (a *runLoopAPI) registerProgress(suffix string) error {
	var err error
	a.progressClass, err = o.RegisterClass("TaoProgressIndicator"+suffix, objc.Class("NSProgressIndicator"), nil, nil, []o.MethodDef{
		methodDef("drawRect:", drawProgress),
		methodDef("dealloc", func(self o.ID, cmd o.SEL) {
			defer recoverCallback("progress dealloc")
			objc.AutoreleasePool(func() {
				delete(progressStates, ID(self))
				objc.SendSuperVoid(self, objc.Class("NSProgressIndicator"), cmd)
			})
		}),
	})
	return err
}

func (n *cocoaLoop) progress(p tao.ProgressBarState) {
	tile := ID(send(app(), "dockTile"))
	view := ID(send(tile, "contentView"))
	var indicator ID
	if view != 0 {
		eachObject(ID(send(view, "subviews")), func(v ID) {
			if indicator == 0 && objc.IsKindOfClass(obj(v), n.progressClass) {
				indicator = sys.Retain(v)
			}
		})
	} else {
		view = ID(send(class("NSImageView"), "imageViewWithImage:", send(app(), "applicationIconImage")))
		send(tile, "setContentView:", obj(view))
	}
	if indicator == 0 {
		frame := NSRect{Size: NSSize{Width: get[NSSize](tile, "size").Width, Height: 15}}
		indicator = ID(send(ID(send(ID(n.progressClass), "alloc")), "initWithFrame:", frame))
		if indicator == 0 {
			panic("could not create progress indicator")
		}
		send(view, "addSubview:", obj(indicator))
	}
	defer sys.Release(indicator)
	if p.Progress != nil {
		send(indicator, "setDoubleValue:", float64(*p.Progress))
		send(indicator, "setHidden:", false)
	}
	if p.State != nil {
		progressStates[indicator] = *p.State
		send(indicator, "setHidden:", *p.State == tao.ProgressStateNone)
	}
	send(tile, "display")
}

func drawProgress(self o.ID, _ o.SEL, rect objc.NSRect) {
	if s := currentLoop; s != nil {
		defer s.stopAppOnPanic()
	} else {
		defer recoverCallback("draw_progress_bar")
	}
	objc.AutoreleasePool(func() {
		bar, inner, fill := progressRects(rect.Size.Width, get[float64](ID(self), "doubleValue"))
		send(ID(send(class("NSColor"), "colorWithWhite:alpha:", 1.0, 0.05)), "set")
		drawRoundedRect(bar)
		drawRoundedRect(inner)
		color := "systemBlueColor"
		switch progressStates[ID(self)] {
		case tao.ProgressStatePaused:
			color = "systemYellowColor"
		case tao.ProgressStateError:
			color = "systemRedColor"
		}
		send(ID(send(class("NSColor"), color)), "set")
		drawRoundedRect(fill)
	})
}

func drawRoundedRect(rect NSRect) {
	r := rect.Size.Height / 2
	send(ID(send(class("NSBezierPath"), "bezierPathWithRoundedRect:xRadius:yRadius:", rect, r, r)), "fill")
}
