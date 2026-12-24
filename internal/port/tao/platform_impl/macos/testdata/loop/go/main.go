// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Command go runs one scenario in a real AppKit loop and prints what happens. src/main.rs does
// the same with tao for those that both have. See README.md.
package main

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/macos"
	o "github.com/ebitengine/purego/objc"
)

func init() { runtime.LockOSThread() }

func main() {
	if os.Getenv("GITHUB_ACTIONS") != "true" || runtime.GOOS != "darwin" {
		panic("macOS Actions only")
	}
	scenarios := map[string]func(){
		"basic": basic, "visible": visible, "twice": twice, "delegate": delegate, "policy": policy, "terminate": terminate,
		"panic": panics, "dialog": dialog, "terminate-panic": terminatePanic, "terminate-inside": terminateInside, "command-key": commandKey,
	}
	time.AfterFunc(20*time.Second, func() {
		fmt.Println("HANG")
		os.Exit(99)
	})
	scenarios[os.Args[1]]()
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func newLoop() (tao.EventLoop, *macos.EventLoop) {
	el := must(tao.NewEventLoop(macos.Backend{}))
	return el, el.Platform().(*macos.EventLoop)
}

func newWindow(visible bool) *macos.Window {
	a := tao.DefaultWindowAttributes()
	a.Visible = visible
	return must(macos.NewWindow(a, macos.DefaultPlatformSpecificWindowBuilderAttributes()))
}

func app() o.ID { return o.ID(objc.Class("NSApplication")).Send(objc.Sel("sharedApplication")) }

// later runs fn on the main thread, outside the handler.
func later(fn func()) {
	go func() {
		time.Sleep(200 * time.Millisecond)
		objc.DispatchMainAsync(fn)
	}()
}

func reopen(visible bool) {
	answer := o.Send[bool](app().Send(objc.Sel("delegate")), objc.Sel("applicationShouldHandleReopen:hasVisibleWindows:"), app(), visible)
	fmt.Println("reopen answers", answer)
}

func url(s string) o.ID {
	return o.ID(objc.Class("NSURL")).Send(objc.Sel("URLWithString:"), objc.NSString(s))
}

func openURLs(urls ...string) {
	array := o.ID(objc.Class("NSMutableArray")).Send(objc.Sel("array"))
	for _, u := range urls {
		array.Send(objc.Sel("addObject:"), url(u))
	}
	app().Send(objc.Sel("delegate")).Send(objc.Sel("application:openURLs:"), app(), array)
}

func continueActivity(address string) {
	activity := o.ID(objc.Class("NSUserActivity")).Send(objc.Sel("alloc")).Send(objc.Sel("initWithActivityType:"), objc.NSString("NSUserActivityTypeBrowsingWeb"))
	activity.Send(objc.Sel("setWebpageURL:"), url(address))
	answer := o.Send[bool](app().Send(objc.Sel("delegate")), objc.Sel("application:continueUserActivity:restorationHandler:"), app(), activity, o.ID(0))
	fmt.Println("activity answers", answer)
	activity.Send(objc.Sel("release"))
}

func isInit(e tao.Event) bool {
	v, ok := e.(tao.EventNewEvents)
	if ok {
		_, ok = v.Cause.(tao.StartCauseInit)
	}
	return ok
}

// visible has AppKit draw a window, first by itself and then while the handler runs.
func visible() {
	el, loop := newLoop()
	defer el.Close()
	w := newWindow(true)
	defer w.Close()
	stage := 0
	running := false
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if running {
			panic("called inside itself")
		}
		running = true
		defer func() { running = false }()
		switch e.(type) {
		case tao.EventNewEvents:
			if isInit(e) {
				fmt.Println("init")
				*flow = tao.ControlFlowWait{}
			}
		case tao.EventRedrawRequested:
			switch stage {
			case 0:
				fmt.Println("drawn")
				stage = 1
				later(func() { stage = 2 })
			case 3:
				fmt.Println("drawn again")
				*flow = tao.ControlFlowExitWithCode{Code: 4}
				stage = 4
			}
		case tao.EventRedrawEventsCleared:
			if stage == 2 {
				fmt.Println("display")
				stage = 3
				view := o.ID(w.NSView())
				view.Send(objc.Sel("setNeedsDisplay:"), true)
				o.ID(w.NSWindow()).Send(objc.Sel("display"))
				fmt.Println("displayed")
			}
		case tao.EventLoopDestroyed:
			fmt.Println("loop-destroyed")
		}
	})
	fmt.Println("return", code)
}

// twice leaves the first run in Init. The second starts without a launch, and its exit code is
// that of the first.
func twice() {
	el, loop := newLoop()
	defer el.Close()
	for run := 1; run <= 2; run++ {
		first := true
		code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
			if first {
				first = false
				switch v := e.(type) {
				case tao.EventNewEvents:
					switch v.Cause.(type) {
					case tao.StartCauseInit:
						fmt.Println(run, "init")
					case tao.StartCausePoll:
						fmt.Println(run, "poll")
					default:
						fmt.Println(run, "other cause")
					}
				default:
					fmt.Println(run, "other event")
				}
				*flow = tao.ControlFlowExitWithCode{Code: int32(run)}
			}
			if _, ok := e.(tao.EventLoopDestroyed); ok {
				fmt.Println(run, "loop-destroyed")
			}
		})
		fmt.Println(run, "return", code)
	}
}

// delegate makes the calls of AppKit to the delegate, before and after the launch.
func delegate() {
	el, loop := newLoop()
	defer el.Close()
	p := el.CreateProxy()
	reopen(true) // there is no handler yet
	objc.DispatchMainAsync(func() { reopen(false) })
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			if isInit(e) {
				fmt.Println("init")
				*flow = tao.ControlFlowWait{}
				later(func() {
					openURLs("https://example.org/a%20b", "file:///tmp/x")
					reopen(true)
					continueActivity("https://example.org/activity")
					if err := p.SendEvent(7); err != nil {
						panic(err)
					}
				})
			}
		case tao.EventReopen:
			fmt.Println("reopen", v.HasVisibleWindows)
		case tao.EventOpened:
			fmt.Print("opened")
			for _, u := range v.URLs {
				fmt.Print(" ", u)
			}
			fmt.Println()
		case tao.EventUser:
			*flow = tao.ControlFlowExit
		case tao.EventLoopDestroyed:
			fmt.Println("loop-destroyed")
		}
	})
	fmt.Println("return", code)
}

// policy reads the activation policy back.
func policy() {
	el, loop := newLoop()
	defer el.Close()
	loop.SetActivationPolicy(macos.Accessory)
	read := func() { fmt.Println("policy", o.Send[int](app(), objc.Sel("activationPolicy"))) }
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if isInit(e) {
			read()
			loop.WindowTarget().(*macos.EventLoopWindowTarget).SetActivationPolicyAtRuntime(macos.Regular)
			read()
			*flow = tao.ControlFlowExit
		}
	})
	fmt.Println("return", code)
}

func terminateLater() { later(func() { app().Send(objc.Sel("terminate:"), o.ID(0)) }) }

// terminate quits as the menu does. AppKit ends the process, so nothing returns.
func terminate() {
	el, loop := newLoop()
	defer el.Close()
	loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if isInit(e) {
			fmt.Println("init")
			*flow = tao.ControlFlowWait{}
			terminateLater()
		}
		if _, ok := e.(tao.EventLoopDestroyed); ok {
			fmt.Println("loop-destroyed")
		}
	})
	fmt.Println("returned")
}

// The rest is not compared with tao, which hangs in dialog and terminate-inside, where the
// delegate is called while the handler runs.

// panics has a panic come out of the run. The next run works.
func panics() {
	el, loop := newLoop()
	defer el.Close()
	p := el.CreateProxy()
	func() {
		defer func() { fmt.Println("recovered", recover()) }()
		loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
			if isInit(e) {
				*flow = tao.ControlFlowWait{}
				later(func() { _ = p.SendEvent(7) })
			}
			if _, ok := e.(tao.EventUser); ok {
				failingHandler()
			}
		})
	}()
	_ = p.SendEvent(8)
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if u, ok := e.(tao.EventUser); ok {
			fmt.Println("user", u.Event)
			*flow = tao.ControlFlowExitWithCode{Code: 5}
		}
	})
	fmt.Println("return", code)
}

func failingHandler() { panic("handler failed") }

// dialog opens an alert in the last event of a pass. What the delegate gets meanwhile has to
// come soon after it, with nothing else to wake the loop.
func dialog() {
	el, loop := newLoop()
	defer el.Close()
	opened := false
	var closed time.Time
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch e.(type) {
		case tao.EventNewEvents:
			if isInit(e) {
				*flow = tao.ControlFlowWait{}
			}
		case tao.EventRedrawEventsCleared:
			if opened {
				return
			}
			opened = true
			later(func() {
				reopen(false)
				// The loop of the dialog goes on, and uses up a wake that came with the call.
				later(stopModal)
			})
			alert := o.ID(objc.Class("NSAlert")).Send(objc.Sel("new"))
			alert.Send(objc.Sel("setMessageText:"), objc.NSString("probe"))
			alert.Send(objc.Sel("runModal"))
			alert.Send(objc.Sel("release"))
			fmt.Println("dialog closed")
			closed = time.Now()
		case tao.EventReopen:
			if closed.IsZero() {
				panic("delivered inside the handler")
			}
			fmt.Println("reopen, soon:", time.Since(closed) < time.Second)
			*flow = tao.ControlFlowExit
		}
	})
	fmt.Println("return", code)
}

// stopModal ends a dialog, which looks at this after the next event. abortModal would raise an
// exception through the frames of Go.
func stopModal() {
	app().Send(objc.Sel("stopModal"))
	event := o.ID(objc.Class("NSEvent")).Send(objc.Sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
		uint(15), objc.NSPoint{}, uint(0), float64(0), 0, o.ID(0), int16(0), 0, 0)
	app().Send(objc.Sel("postEvent:atStart:"), event, true)
}

// terminatePanic fails in the last event. The Rust program does the same, only to record what
// happens there: its panic goes through AppKit.
func terminatePanic() {
	el, loop := newLoop()
	defer el.Close()
	loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if isInit(e) {
			*flow = tao.ControlFlowWait{}
			terminateLater()
		}
		if _, ok := e.(tao.EventLoopDestroyed); ok {
			fmt.Println("loop-destroyed")
			failingHandler()
		}
	})
	fmt.Println("returned")
}

func terminateInside() {
	el, loop := newLoop()
	defer el.Close()
	loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, _ *tao.ControlFlow) {
		if isInit(e) {
			fmt.Println("terminate")
			app().Send(objc.Sel("terminate:"), o.ID(0))
			fmt.Println("terminate has returned")
		}
		if _, ok := e.(tao.EventLoopDestroyed); ok {
			fmt.Println("loop-destroyed")
		}
	})
	fmt.Println("returned")
}

// commandKey counts how often the key window gets the release of a key while Command is down.
// NSApplication alone does not pass it on.
func commandKey() {
	el, loop := newLoop()
	defer el.Close()
	count := 0
	cls := must(o.RegisterClass("ProbeKeyWindow", objc.Class("NSWindow"), nil, nil, []o.MethodDef{
		{Cmd: objc.Sel("sendEvent:"), Fn: func(self o.ID, cmd o.SEL, event o.ID) {
			if o.Send[uint](event, objc.Sel("type")) == 11 {
				count++
				return
			}
			objc.SendSuperUintptrWithID(self, objc.Class("NSWindow"), cmd, event)
		}},
	}))
	var w o.ID
	var started, lastRetry time.Time
	done := false
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		if done {
			return
		}
		if _, ok := e.(tao.EventNewEvents); !ok {
			return
		}
		if isInit(e) {
			started = time.Now()
			lastRetry = started
			frame := objc.NSRect{Size: objc.NSSize{Width: 200, Height: 100}}
			w = o.ID(cls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithContentRect:styleMask:backing:defer:"), frame, uint(1), uint(2), false)
			w.Send(objc.Sel("setReleasedWhenClosed:"), false)
			app().Send(objc.Sel("activateIgnoringOtherApps:"), true)
			w.Send(objc.Sel("makeKeyAndOrderFront:"), o.ID(0))
		}
		if w == 0 {
			return
		}
		if app().Send(objc.Sel("keyWindow")) != w {
			if time.Since(started) >= 5*time.Second {
				active := o.Send[bool](app(), objc.Sel("isActive"))
				policy := o.Send[int](app(), objc.Sel("activationPolicy"))
				fmt.Printf("not run: window did not become key within 5s (active: %v, policy: %d, keyWindow: %#x, window: %#x)\n",
					active, policy, uintptr(app().Send(objc.Sel("keyWindow"))), uintptr(w))
				w.Send(objc.Sel("close"))
				w.Send(objc.Sel("release"))
				os.Exit(3)
			}
			if time.Since(lastRetry) >= 250*time.Millisecond {
				lastRetry = time.Now()
				app().Send(objc.Sel("activateIgnoringOtherApps:"), true)
				w.Send(objc.Sel("makeKeyAndOrderFront:"), o.ID(0))
			}
			*flow = tao.ControlFlowWaitUntil{Instant: tao.InstantNow().Add(50 * time.Millisecond)}
			return
		}
		done = true
		fmt.Println("key window: true")
		for _, flags := range []uint{1 << 20, 0} {
			count = 0
			event := o.ID(objc.Class("NSEvent")).Send(objc.Sel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
				uint(11), objc.NSPoint{}, flags, float64(0), o.Send[int](w, objc.Sel("windowNumber")), o.ID(0), objc.NSString("a"), objc.NSString("a"), false, uint16(0))
			app().Send(objc.Sel("sendEvent:"), event)
			fmt.Println("key up, command:", flags != 0, "times:", count)
		}
		w.Send(objc.Sel("close"))
		w.Send(objc.Sel("release"))
		*flow = tao.ControlFlowExit
	})
	fmt.Println("return", code)
}

func basic() {
	el, loop := newLoop()
	defer el.Close()
	w := newWindow(false)
	defer w.Close()
	p := el.CreateProxy()
	stage := 0
	code := loop.RunReturn(func(e tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) {
		switch v := e.(type) {
		case tao.EventNewEvents:
			switch c := v.Cause.(type) {
			case tao.StartCauseInit:
				fmt.Println("init")
				*flow = tao.ControlFlowWait{}
			case tao.StartCauseWaitCancelled:
				if stage == 1 && c.RequestedResume == nil {
					fmt.Println("wait-cancelled")
					stage = 2
				}
			case tao.StartCauseResumeTimeReached:
				if stage == 3 {
					fmt.Println("deadline")
					*flow = tao.ControlFlowPoll{}
					w.RequestRedraw()
					stage = 4
				}
			}
		case tao.EventUser:
			if stage != 2 || v.Event != 7 {
				panic("user event order")
			}
			fmt.Println("user", v.Event)
			*flow = tao.ControlFlowWaitUntil{Instant: tao.InstantNow().Add(150 * time.Millisecond)}
			stage = 3
		case tao.EventMainEventsCleared:
			if stage == 4 {
				fmt.Println("main-cleared")
				stage = 5
			}
		case tao.EventRedrawRequested:
			if stage == 5 {
				fmt.Println("redraw")
				w.Close()
				stage = 6
			}
		case tao.EventRedrawEventsCleared:
			switch stage {
			case 0:
				fmt.Println("wait")
				stage = 1
				go func() {
					time.Sleep(100 * time.Millisecond)
					if err := p.SendEvent(7); err != nil {
						panic(err)
					}
				}()
			case 6:
				fmt.Println("redraw-cleared")
				stage = 7
			}
		case tao.EventWindow:
			if _, ok := v.Event.(tao.WindowEventDestroyed); ok {
				if stage != 7 {
					panic("destroy order")
				}
				fmt.Println("destroyed")
				*flow = tao.ControlFlowExitWithCode{Code: 23}
				stage = 8
			}
		case tao.EventLoopDestroyed:
			if stage != 8 {
				panic("exit order")
			}
			fmt.Println("loop-destroyed")
			stage = 9
		}
	})
	if stage != 9 || code != 23 {
		panic("incomplete")
	}
	fmt.Println("return", code)
}
