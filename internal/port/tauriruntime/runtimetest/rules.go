// SPDX-License-Identifier: Apache-2.0 OR MIT

package runtimetest

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/url"
)

var rules = []struct {
	name  string
	check func(c *checker)
}{
	{"Create", ruleCreate},
	{"MainThread", ruleMainThread},
	{"Elsewhere", ruleElsewhere},
	{"Close", ruleClose},
	{"ClosedWindow", ruleClosedWindow},
	{"ClosedTwice", ruleClosedTwice},
	{"Listeners", ruleListeners},
	{"WebviewIdentity", ruleWebviewIdentity},
	{"WebviewEvents", ruleWebviewEvents},
	{"Iterations", ruleIterations},
	{"AfterRun", ruleAfterRun},
	{"AfterClose", ruleAfterClose},
	{"EndWhileWaiting", ruleEndWhileWaiting},
	{"DroppedClosures", ruleDroppedClosures},
	{"NativeObjects", ruleNativeObjects},
	{"NativeObjectsAtTheEnd", ruleNativeObjectsAtTheEnd},
	{"Misuse", ruleMisuse},
	{"NilCallbacks", ruleNilCallbacks},
}

// unknown is a window that no rule makes.
const unknown = rt.WindowID(1 << 31)

// Creating runs before it returns, the callback for the raw window before the webview is made, and
// what is given away can be given once.
func ruleCreate(c *checker) {
	pending := c.pendingWindow("main")
	view := c.pendingWebview("view")
	view.WebviewAttributes.UseHTTPSScheme = true
	pending.SetWebview(view)
	raws := 0
	w := must[rt.DetachedWindow](c, "CreateWindow")(c.rt.CreateWindow(pending, func(rt.RawWindow) {
		raws++
		if thread() != c.main {
			c.errorf("the callback for the raw window runs on another thread")
		}
	}))
	if raws != 1 || w.Label != "main" || w.Webview == nil || w.Webview.Webview.Label != "main" || !w.Webview.UseHTTPSScheme {
		c.fatalf("%d raw windows, %+v", raws, w)
	}
	if got, err := w.Webview.Webview.Dispatcher.URL(); err != nil || got == "" {
		c.errorf("url %q, %v", got, err)
	}
	c.want("a window made twice", second(c.rt.CreateWindow(pending, nil)), rt.AlreadyUsedError{What: "pending window"})
	c.want("a webview made twice", second(c.rt.CreateWebview(w.ID, view)), rt.AlreadyUsedError{What: "pending webview"})
	c.want("a window with a used webview", second(c.rt.CreateWindow(c.pendingWindow("x").SetWebview(view), nil)), rt.AlreadyUsedError{What: "pending webview"})
	other, _ := c.open("other")
	if other.ID == w.ID {
		c.errorf("two windows have the ID %d", w.ID)
	}
	c.want("a webview in no window, by the runtime", second(c.rt.CreateWebview(unknown, c.pendingWebview("x"))), rt.WindowNotFoundError{})
	c.want("a webview in no window, by the handle", second(c.rt.Handle().CreateWebview(unknown, c.pendingWebview("x"))), rt.FailedToReceiveMessageError{})
	c.during(func() {
		c.want("a webview in no window, from elsewhere", second(c.rt.Handle().CreateWebview(unknown, c.pendingWebview("x"))), rt.FailedToReceiveMessageError{})
	})
}

// On the main thread commands run before they return, nested in each other. Closing a window, an exit,
// events and new listeners wait for the loop.
func ruleMainThread(c *checker) {
	w, _ := c.open("main")
	c.ok("SetTitle", w.Dispatcher.SetTitle("changed"))
	if title := must[string](c, "Title")(w.Dispatcher.Title()); title != "changed" {
		c.errorf("title %q right after SetTitle", title)
	}
	var order []string
	add := func(s string) { order = append(order, s) }
	c.ok("RunOnMainThread", c.rt.Handle().RunOnMainThread(func() {
		add("before")
		c.ok("RunOnMainThread in it", w.Dispatcher.RunOnMainThread(func() { add("nested") }))
		add("after")
	}))
	c.lines("nested calls", order, "before", "nested", "after")

	order = nil
	c.seen = func(e rt.RunEvent) {
		if u, ok := e.(rt.RunEventUserEvent); ok {
			add(fmt.Sprint(u.Event))
		}
	}
	proxy := c.rt.CreateProxy()
	for _, event := range []string{"1", "2", "3"} {
		c.ok("SendEvent", proxy.SendEvent(event))
	}
	c.lines("events before the loop runs", order)
	c.settle()
	c.lines("events", order, "1", "2", "3")

	asked := false
	w.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
		_, ok := e.(rt.WindowEventCloseRequested)
		asked = asked || ok
	})
	exits := 0
	c.seen = func(e rt.RunEvent) {
		if e, ok := e.(rt.RunEventExitRequested); ok {
			exits++
			c.ok("the answer", e.Tx.Send(rt.ExitRequestedEventActionPrevent))
		}
	}
	c.settle()
	c.ok("RequestExit", c.rt.Handle().RequestExit(1))
	c.ok("Close", w.Dispatcher.Close())
	c.ok("Destroy", w.Dispatcher.Destroy())
	if _, err := w.Dispatcher.Title(); err != nil || asked || exits != 0 {
		c.errorf("a request does not wait for a turn of the loop: %v, asked to close %v, to exit %d times", err, asked, exits)
	}
	c.until("the requests are handled", func() bool { return asked && exits > 0 })
}

// From elsewhere commands are queued in their order, and getters wait. Both run on the main thread.
func ruleElsewhere(c *checker) {
	w, _ := c.open("main")
	c.during(func() {
		d := w.Dispatcher
		for _, title := range []string{"a", "b"} {
			c.ok("SetTitle", d.SetTitle(title))
			if got := must[string](c, "Title")(d.Title()); got != title {
				c.errorf("title %q, want %q", got, title)
			}
		}
		where := make(chan string, 1)
		c.ok("RunOnMainThread", c.rt.Handle().RunOnMainThread(func() { where <- thread() }))
		if got := <-where; got != c.main {
			c.errorf("a task runs on goroutine %s, not %s", got, c.main)
		}
		one := must[rt.DetachedWindow](c, "CreateWindow")(c.rt.Handle().CreateWindow(c.pendingWindow("one"), nil))
		two := must[rt.DetachedWindow](c, "CreateWindow")(d.CreateWindow(c.pendingWindow("two"), nil))
		for _, v := range []rt.DetachedWebview{
			must[rt.DetachedWebview](c, "CreateWebview")(c.rt.Handle().CreateWebview(one.ID, c.pendingWebview("v"))),
			must[rt.DetachedWebview](c, "CreateWebview")(two.Dispatcher.CreateWebview(c.pendingWebview("v"))),
		} {
			if _, err := v.Dispatcher.URL(); err != nil {
				c.errorf("url: %v", err)
			}
			c.ok("Close", v.Dispatcher.Close())
			c.want("url after Close", second(v.Dispatcher.URL()), rt.FailedToReceiveMessageError{})
		}
	})
}

// A close can be prevented by a listener. One that is not leads to the last event of the window, the
// end of the last window to a request to exit, and that can be prevented too. Listeners are asked
// before the callback about a close, and are told after it about the rest.
func ruleClose(c *checker) {
	w, _ := c.open("main", "view")
	var log []string
	prevent := true
	w.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
		if s := describe(e); s != "" {
			log = append(log, "listener "+s)
		}
		if e, ok := e.(rt.WindowEventCloseRequested); ok && prevent {
			c.ok("the answer", e.SignalTx.Send(true))
			_ = e.SignalTx.Send(false) // the first counts
		}
	})
	var late rt.Sender[rt.ExitRequestedEventAction]
	done := make(<-chan struct{})
	exits := 0
	code, err := c.rt.RunReturn(func(e rt.RunEvent) {
		if s := describe(e); s != "" {
			log = append(log, s)
		}
		switch e := e.(type) {
		case rt.RunEventReady:
			done = c.worker(func() {
				c.ok("Close", w.Dispatcher.Close())
				if _, err := w.Dispatcher.Title(); err != nil {
					c.errorf("the prevented close has closed the window: %v", err)
				}
				c.ok("RunOnMainThread", c.rt.Handle().RunOnMainThread(func() { prevent = false }))
				c.ok("Close", w.Dispatcher.Close())
			})
		case rt.RunEventExitRequested:
			exits++
			late = e.Tx
			if e.Code == nil && exits == 1 {
				c.ok("the answer", e.Tx.Send(rt.ExitRequestedEventActionPrevent))
				c.ok("RequestExit", c.rt.Handle().RequestExit(7))
			}
		}
	})
	c.code(code, err, 7)
	<-done
	c.want("an answer after the decision", late.Send(rt.ExitRequestedEventActionPrevent), rt.SendError{})
	c.lines("the events", log,
		"ready",
		"listener close requested", "window main close requested",
		"listener close requested", "window main close requested",
		"window main destroyed", "listener destroyed",
		"exit requested", "exit requested with 7", "exit")
}

// The only window is closed twice before the loop has its turn, and both are allowed. It is destroyed once
// and the application is asked once whether to exit.
func ruleClosedTwice(c *checker) {
	w, _ := c.open("main")
	c.ok("Close", w.Dispatcher.Close())
	c.ok("Close again", w.Dispatcher.Close())
	destroyed, requests := 0, 0
	code, err := c.rt.RunReturn(func(e rt.RunEvent) {
		switch e := e.(type) {
		case rt.RunEventWindowEvent:
			if _, ok := e.Event.(rt.WindowEventDestroyed); ok {
				destroyed++
			}
		case rt.RunEventExitRequested:
			requests++
		}
	})
	c.code(code, err, 0)
	if destroyed != 1 || requests != 1 {
		c.errorf("destroyed %d times, %d requests to exit", destroyed, requests)
	}
}

// From the approved close to its last event a window takes no commands and has no values. What needs
// only its entry goes on: a second close asks again, and a webview can be moved out.
func ruleClosedWindow(c *checker) {
	other, _ := c.open("other")
	w, views := c.open("main", "one", "two")
	one, two := views[0].Dispatcher, views[1].Dispatcher
	gone := func(when string) {
		c.want("title "+when, second(w.Dispatcher.Title()), rt.FailedToReceiveMessageError{})
		c.want("url "+when, second(two.URL()), rt.FailedToReceiveMessageError{})
		c.ok("a command "+when, w.Dispatcher.SetTitle("x"))
		c.want("a webview by the handle "+when, second(c.rt.Handle().CreateWebview(w.ID, c.pendingWebview("x"))), rt.FailedToReceiveMessageError{})
		c.want("a webview by the window "+when, second(w.Dispatcher.CreateWebview(c.pendingWebview("x"))), rt.FailedToReceiveMessageError{})
	}
	var log []string
	w.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
		switch e.(type) {
		case rt.WindowEventCloseRequested:
			log = append(log, "asked")
			if len(log) == 1 {
				if _, err := w.Dispatcher.Title(); err != nil {
					c.errorf("the window is closed before the decision: %v", err)
				}
				return
			}
			gone("between")
			if !c.mobile() {
				lost := c.moveInto(w.ID, other.ID)
				c.want("Reparent into a closed window", lost, rt.FailedToReceiveMessageError{})
			}
			if !c.mobile() {
				c.ok("Reparent out of a closed window", one.Reparent(other.ID))
			}
		case rt.WindowEventDestroyed:
			log = append(log, "destroyed")
			gone("in the last event")
		}
	})
	c.settle()
	c.ok("Close", w.Dispatcher.Close())
	c.ok("Close again", w.Dispatcher.Close())
	c.until("the window is destroyed", func() bool { return slices.Contains(log, "destroyed") })
	c.settle()
	c.lines("the events", log, "asked", "asked", "destroyed")
	gone("afterwards")
	if !c.mobile() {
		if _, err := one.URL(); err != nil {
			c.errorf("the webview that was moved out is gone: %v", err)
		}
	}
	if !c.mobile() {
		c.want("Reparent of a webview that is gone", two.Reparent(other.ID), rt.FailedToSendMessageError{})
	}
	if _, err := other.Dispatcher.Title(); err != nil {
		c.errorf("the other window: %v", err)
	}
}

// moveInto moves a new webview, which is lost if it fails, and with it what it owns.
func (c *checker) moveInto(to, from rt.WindowID) error {
	c.t.Helper()
	p, released := c.pendingWebview("lost"), 0
	if !c.s.RealObjects {
		c.withObject(p, &released)
	}
	v := must[rt.DetachedWebview](c, "CreateWebview")(c.rt.Handle().CreateWebview(from, p))
	err := v.Dispatcher.Reparent(to)
	c.want("url after the failed move", second(v.Dispatcher.URL()), rt.FailedToReceiveMessageError{})
	if !c.s.RealObjects && released != 1 {
		c.errorf("the object of a webview that is lost in a move: released %d times", released)
	}
	return err
}

// Every listener gets an event. One that is registered while it is delivered gets the next, and a
// listener may destroy the window.
func ruleListeners(c *checker) {
	c.open("other") // keeps the loop from ending
	w, _ := c.open("main")
	d := w.Dispatcher
	counts := [3]int{}
	destroyed := [3]int{}
	destroy := false
	listener := func(i int, more func()) func(rt.WindowEvent) {
		return func(e rt.WindowEvent) {
			switch e := e.(type) {
			case rt.WindowEventCloseRequested:
				counts[i]++
				_ = e.SignalTx.Send(true)
				more()
			case rt.WindowEventDestroyed:
				destroyed[i]++
			}
		}
	}
	ids := []rt.WindowEventID{
		d.OnWindowEvent(listener(0, func() {
			if counts[0] == 1 {
				d.OnWindowEvent(listener(2, func() {}))
			}
		})),
		d.OnWindowEvent(listener(1, func() {
			if destroy {
				c.ok("Destroy", d.Destroy())
			}
		})),
	}
	if ids[0] == ids[1] {
		c.errorf("two listeners have the ID %d", ids[0])
	}
	c.settle()
	ask := func(want [3]int) {
		c.ok("Close", d.Close())
		c.settle()
		if counts != want {
			c.errorf("the listeners are called %v times, want %v", counts, want)
		}
	}
	ask([3]int{1, 1, 0})
	ask([3]int{2, 2, 1})
	destroy = true
	ask([3]int{3, 3, 2})
	c.until("the window is destroyed", func() bool { return destroyed == [3]int{1, 1, 1} })
	c.want("title", second(d.Title()), rt.FailedToReceiveMessageError{})
}

// Closing a webview does not wait for a turn of the loop. Moving one is seen by every copy of its
// dispatcher, and a dispatcher never finds another webview with the same label.
func ruleWebviewIdentity(c *checker) {
	a, views := c.open("a", "view")
	b, _ := c.open("b")
	view, copied := views[0].Dispatcher, views[0].Clone().Dispatcher
	home := a
	if !c.mobile() {
		c.ok("Reparent", view.Reparent(b.ID))
		home = b
		gone := false
		a.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
			gone = gone || e == rt.WindowEvent(rt.WindowEventDestroyed{})
		})
		c.settle()
		c.ok("Destroy", a.Dispatcher.Destroy())
		c.until("the old window is destroyed", func() bool { return gone })
		if _, err := copied.URL(); err != nil {
			c.errorf("a copy of the dispatcher has lost the webview: %v", err)
		}
	}
	c.ok("Close", view.Close())
	c.want("url right after Close", second(view.URL()), rt.FailedToReceiveMessageError{})
	if !c.mobile() {
		c.want("Reparent of a closed webview", view.Reparent(b.ID), rt.FailedToSendMessageError{})
	}
	again := must[rt.DetachedWebview](c, "CreateWebview")(c.rt.CreateWebview(home.ID, c.pendingWebview("view")))
	c.want("url of the closed one", second(copied.URL()), rt.FailedToReceiveMessageError{})
	if _, err := again.Dispatcher.URL(); err != nil {
		c.errorf("url of the new one: %v", err)
	}
	if c.mobile() {
		return
	}
	c.during(func() {
		c.want("Reparent to no window", again.Dispatcher.Reparent(unknown), rt.FailedToReceiveMessageError{})
		c.want("url after the failed move", second(again.Dispatcher.URL()), rt.FailedToReceiveMessageError{})
	})
}

// The events of a webview are delivered to the callback and then to its listeners, until its window is
// destroyed.
func ruleWebviewEvents(c *checker) {
	if c.s.SendWebviewEvent == nil {
		c.t.Log("not checked: the test cannot send events of webviews")
		return
	}
	c.open("other")
	w, views := c.open("main", "view")
	var log []string
	c.seen = func(e rt.RunEvent) {
		if e, ok := e.(rt.RunEventWebviewEvent); ok {
			log = append(log, "callback "+e.Label)
		}
	}
	views[0].Dispatcher.OnWebviewEvent(func(rt.WebviewEvent) { log = append(log, "listener") })
	c.settle()
	c.s.SendWebviewEvent(c.rt, views[0])
	c.settle()
	c.lines("the events", log, "callback view", "listener")

	// The event can be delivered at once or in a later turn. So it is sent before the close is approved
	// and again at the second request, and one of the two arrives in between.
	var between []string
	c.seen = func(e rt.RunEvent) {
		if _, ok := e.(rt.RunEventWebviewEvent); ok && second(w.Dispatcher.Title()) != nil {
			between = append(between, "callback")
		}
	}
	views[0].Dispatcher.OnWebviewEvent(func(rt.WebviewEvent) {
		if second(w.Dispatcher.Title()) != nil {
			between = append(between, "listener")
		}
	})
	destroyed := false
	w.Dispatcher.OnWindowEvent(func(e rt.WindowEvent) {
		switch e.(type) {
		case rt.WindowEventCloseRequested:
			c.s.SendWebviewEvent(c.rt, views[0])
		case rt.WindowEventDestroyed:
			destroyed = true
		}
	})
	c.settle()
	c.ok("Close", w.Dispatcher.Close())
	c.ok("Close again", w.Dispatcher.Close())
	c.until("the window is destroyed", func() bool { return destroyed })
	c.lines("the events of a webview in a closed window", between, "callback", "listener")
}

// Each iteration ends with RunEventExit, and the runtime goes on. RunEventReady comes at the start of
// each, but on macOS only of the first.
func ruleIterations(c *checker) {
	if c.s.Turn != nil {
		c.want("RunIteration on a phone", c.rt.RunIteration(func(rt.RunEvent) {}), rt.UnsupportedError{})
		return
	}
	w, _ := c.open("main")
	for i := range 3 {
		var log []string
		c.ok("RunIteration", c.rt.RunIteration(func(e rt.RunEvent) {
			if s := describe(e); s != "" {
				log = append(log, s)
			}
		}))
		if i > 0 && c.s.GOOS == "darwin" {
			c.lines("a later iteration", log, "exit")
		} else {
			c.lines("an iteration", log, "ready", "exit")
		}
	}
	if _, err := w.Dispatcher.Title(); err != nil {
		c.errorf("the window after iterations: %v", err)
	}
}

// ruleAfterRun: in the last event the windows are still there, and afterwards every call fails.
func ruleAfterRun(c *checker) {
	w, views := c.open("main", "view")
	code, err := c.rt.RunReturn(func(e rt.RunEvent) {
		switch e.(type) {
		case rt.RunEventReady:
			c.ok("RequestExit", c.rt.Handle().RequestExit(3))
		case rt.RunEventExit:
			if _, err := w.Dispatcher.Title(); err != nil {
				c.errorf("title in the last event: %v", err)
			}
		}
	})
	c.code(code, err, 3)
	c.afterEnd(w, views[0])
}

// code checks what RunReturn returned. On iOS there is no way back: upstream ends the process there.
func (c *checker) code(got int32, err error, want int32) {
	c.t.Helper()
	if err != nil || got != want && c.s.GOOS != "ios" {
		c.errorf("code %d, %v", got, err)
	}
}

func ruleAfterClose(c *checker) {
	w, views := c.open("main", "view")
	c.settle0()
	c.rt.Close()
	c.rt.Close()
	c.afterEnd(w, views[0])
}

// settle0 lets a loop that has not run yet run once, where that is possible.
func (c *checker) settle0() {
	if c.s.Turn == nil {
		c.settle()
	}
}

func (c *checker) afterEnd(w rt.DetachedWindow, view rt.DetachedWebview) {
	c.t.Helper()
	proxy, handle, lost := c.rt.CreateProxy(), c.rt.Handle(), rt.FailedToSendMessageError{}
	c.bothThreads(func() {
		c.want("CreateWindow after the end", second(handle.CreateWindow(c.pendingWindow("late").SetWebview(c.pendingWebview("late")), nil)), lost)
		c.want("CreateWebview after the end", second(handle.CreateWebview(w.ID, c.pendingWebview("late"))), lost)
		c.want("RunOnMainThread after the end", handle.RunOnMainThread(func() { c.errorf("a task runs after the end") }), lost)
		c.want("RequestExit after the end", handle.RequestExit(1), lost)
		c.want("a getter after the end", second(w.Dispatcher.Title()), lost)
		c.want("a command after the end", w.Dispatcher.SetTitle("x"), lost)
		c.want("Close after the end", w.Dispatcher.Close(), lost)
		c.want("Destroy after the end", w.Dispatcher.Destroy(), lost)
		c.want("a getter of a webview after the end", second(view.Dispatcher.URL()), lost)
		c.want("Close of a webview after the end", view.Dispatcher.Close(), lost)
		if !c.mobile() {
			c.want("Reparent after the end", view.Dispatcher.Reparent(w.ID), lost)
		}
		c.want("SendEvent after the end", proxy.SendEvent(1), rt.EventLoopClosedError{})
		if a, b := w.Dispatcher.OnWindowEvent(func(rt.WindowEvent) {}), w.Dispatcher.OnWindowEvent(nil); a == b {
			c.errorf("two listeners have the ID %d", a)
		}
	})
	used := rt.AlreadyUsedError{What: "runtime"}
	c.want("RunReturn after the end", second(c.rt.RunReturn(func(rt.RunEvent) {})), used)
	c.want("the runtime's CreateWindow after the end", second(c.rt.CreateWindow(c.pendingWindow("late"), nil)), used)
	c.want("the runtime's CreateWebview after the end", second(c.rt.CreateWebview(w.ID, c.pendingWebview("late"))), used)
}

// waitQueued waits until n more messages are queued than before. Without Queued it can only wait some
// time, which is enough unless the machine is very busy.
func (c *checker) waitQueued(n int) (certain bool) {
	if c.s.Queued == nil {
		time.Sleep(200 * time.Millisecond)
		return false
	}
	for end := time.Now().Add(deadline); c.s.Queued(c.rt) < n; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			c.fatalf("%d calls are queued, want %d", c.s.Queued(c.rt), n)
		}
	}
	return true
}

func (c *checker) queued() int {
	if c.s.Queued == nil {
		return 0
	}
	return c.s.Queued(c.rt)
}

// lost checks the error of a call that was queued when the loop ended.
func (c *checker) lost(what string, err error, certain bool) {
	c.t.Helper()
	if !certain && errors.Is(err, rt.FailedToSendMessageError{}) {
		return // it came too late
	}
	c.want(what, err, rt.FailedToReceiveMessageError{})
}

// Calls that wait in the queue when the loop ends return with an error, and what they were given is
// released.
func ruleEndWhileWaiting(c *checker) {
	w, _ := c.open("main")
	released := 0
	title, window, webview := make(chan error, 1), make(chan error, 1), make(chan error, 1)
	certain := false
	_, err := c.rt.RunReturn(func(e rt.RunEvent) {
		switch e.(type) {
		case rt.RunEventReady:
			c.ok("RequestExit", c.rt.Handle().RequestExit(0))
		case rt.RunEventExit:
			before := c.queued()
			c.worker(func() { title <- second(w.Dispatcher.Title()) })
			c.worker(func() {
				p := c.pendingWindow("late").SetWebview(c.withObject(c.pendingWebview("late"), &released))
				window <- second(c.rt.Handle().CreateWindow(p, nil))
			})
			c.worker(func() {
				webview <- second(c.rt.Handle().CreateWebview(w.ID, c.withObject(c.pendingWebview("late"), &released)))
			})
			certain = c.waitQueued(before + 3)
		}
	})
	c.ok("RunReturn", err)
	errs := []error{<-title, <-window, <-webview}
	c.lost("a getter in the queue", errs[0], certain)
	c.lost("CreateWindow in the queue", errs[1], certain)
	c.lost("CreateWebview in the queue", errs[2], certain)
	want := 0
	for _, err := range errs[1:] {
		if errors.Is(err, rt.FailedToReceiveMessageError{}) {
			want++
		}
	}
	if released != want {
		c.errorf("%d objects are released, want %d", released, want)
	}
}

// Whoever waits for a closure learns that it never will run, whatever the reason.
func ruleDroppedClosures(c *checker) {
	// One of the two, once.
	closure := func(what string, call func(run, dropped func())) (check func(runs bool)) {
		var ran, dropped atomic.Int32
		call(func() { ran.Add(1) }, func() { dropped.Add(1) })
		return func(runs bool) {
			c.t.Helper()
			want := [2]int32{0, 1}
			if runs {
				want = [2]int32{1, 0}
			}
			if got := [2]int32{ran.Load(), dropped.Load()}; got != want {
				c.errorf("%s: run and dropped %v times, want %v", what, got, want)
			}
		}
	}
	with := func(what string, d rt.WebviewDispatch, want error) (check func(runs bool)) {
		return closure(what, func(run, dropped func()) {
			c.want(what, d.WithWebview(func(any) { run() }, dropped), want)
		})
	}
	android := func(what string) (check func(runs bool)) {
		return closure(what, func(run, dropped func()) {
			c.rt.Handle().RunOnAndroidContext(func(_, _, _ any) { run() }, dropped)
		})
	}
	both := func(what string, d rt.WebviewDispatch, runs bool) {
		with(what+" on the main thread", d, nil)(runs)
		var check func(bool)
		c.during(func() { check = with(what+" from elsewhere", d, nil) })
		c.settle()
		check(runs)
	}

	_, views := c.open("main", "one", "two")
	one, two := views[0].Dispatcher, views[1].Dispatcher
	both("a webview", one, true)
	c.ok("Close", two.Close())
	c.settle()
	both("a webview that is gone", two, false)
	c.ok("no function for the drop", two.WithWebview(func(any) {}, nil))
	c.rt.Handle().RunOnAndroidContext(nil, nil)
	closure("no function", func(_, dropped func()) { _ = one.WithWebview(nil, dropped) })(false)
	closure("no function for Android", func(_, dropped func()) { c.rt.Handle().RunOnAndroidContext(nil, dropped) })(false)
	context := android("the context of Android")
	c.settle()
	context(c.s.GOOS == "android")

	other, others := c.open("other", "three")
	c.ok("Destroy", other.Dispatcher.Destroy())
	c.settle()
	both("a webview of a window that is gone", others[0].Dispatcher, false)

	queued := make(chan func(bool), 1)
	c.ok("RequestExit", c.rt.Handle().RequestExit(0))
	_, err := c.rt.RunReturn(func(e rt.RunEvent) {
		if _, ok := e.(rt.RunEventExit); ok {
			before := c.queued()
			c.worker(func() {
				queued <- closure("in the queue at the end", func(run, dropped func()) {
					_ = one.WithWebview(func(any) { run() }, dropped)
				})
			})
			c.waitQueued(before + 1)
		}
	})
	c.ok("RunReturn", err)
	(<-queued)(false)
	c.bothThreads(func() { with("after the end", one, rt.FailedToSendMessageError{})(false) })
}

// However many copies are closed, and wherever, an object is released once, on the main thread.
func ruleNativeObjects(c *checker) {
	released := 0
	want := func(what string, n int) {
		c.t.Helper()
		if released != n {
			c.errorf("%s: released %d times, want %d", what, released, n)
		}
		released = 0
	}
	p := c.withObject(c.pendingWebview("a"), &released)
	copied := p.WebviewAttributes.WithUserAgent("x")
	copied.Close()
	p.Close()
	copied.Close()
	want("copies", 1)

	c.want("a webview in no window", second(c.rt.CreateWebview(unknown, c.withObject(c.pendingWebview("a"), &released))), rt.WindowNotFoundError{})
	want("a webview in no window", 1)

	p = c.withObject(c.pendingWebview("a"), &released)
	c.elsewhere(p.Close)
	if released != 0 {
		c.errorf("Close elsewhere released the object without the main thread")
	}
	c.settle()
	want("Close elsewhere", 1)

	c.during(func() {
		c.want("a webview in no window", second(c.rt.Handle().CreateWebview(unknown, c.withObject(c.pendingWebview("a"), &released))), rt.FailedToReceiveMessageError{})
	})
	want("a failed creation elsewhere", 1)

	c.want("nil", c.rt.Handle().ReleaseOnMainThread(nil), rt.InvalidArgumentError{What: "the function is nil"})
	if c.s.RealObjects {
		return
	}
	_ = must[rt.DetachedWebview](c, "CreateWebview")(c.rt.CreateWebview(c.openID("b"), c.withObject(c.pendingWebview("b"), &released)))
	c.rt.Close()
	want("a webview that is open when the runtime is closed", 1)
}

func (c *checker) openID(label string) rt.WindowID {
	w, _ := c.open(label)
	return w.ID
}

// The end of the loop does not keep the main thread from releasing its objects. Only from elsewhere
// there is no way to it any more.
func ruleNativeObjectsAtTheEnd(c *checker) {
	w, _ := c.open("main")
	queued, open := 0, 0
	if !c.s.RealObjects {
		_ = must[rt.DetachedWebview](c, "CreateWebview")(c.rt.CreateWebview(w.ID, c.withObject(c.pendingWebview("open"), &open)))
	}
	_, err := c.rt.RunReturn(func(e rt.RunEvent) {
		switch e.(type) {
		case rt.RunEventReady:
			c.ok("RequestExit", c.rt.Handle().RequestExit(0))
		case rt.RunEventExit:
			p := c.withObject(c.pendingWebview("queued"), &queued)
			c.elsewhere(p.Close) // returns when it is queued
		}
	})
	c.ok("RunReturn", err)
	if queued != 1 {
		c.errorf("an object whose release was queued when the loop ended: released %d times", queued)
	}
	if !c.s.RealObjects && open != 1 {
		c.errorf("the object of an open webview: released %d times", open)
	}

	later := 0
	c.withObject(c.pendingWebview("later"), &later).Close()
	c.want("CreateWebview after the end", second(c.rt.Handle().CreateWebview(w.ID, c.withObject(c.pendingWebview("later"), &later))), rt.FailedToSendMessageError{})
	if later != 2 {
		c.errorf("released %d of 2 objects on the main thread after the end", later)
	}
	elsewhere := 0
	c.elsewhere(func() {
		c.want("ReleaseOnMainThread elsewhere after the end", c.rt.Handle().ReleaseOnMainThread(func() { elsewhere++ }), rt.FailedToSendMessageError{})
	})
	if elsewhere != 0 {
		c.errorf("an object of the main thread is released elsewhere")
	}
}

type foreignBuilder struct {
	rt.WindowBuilder
	closed int
}

func (b *foreignBuilder) Close() { b.closed++ }

// The methods of the runtime belong to its thread, and what is wrong fails and is released.
func ruleMisuse(c *checker) {
	c.elsewhere(func() {
		c.want("RunReturn elsewhere", second(c.rt.RunReturn(func(rt.RunEvent) {})), rt.WrongThreadError{})
		if !c.mobile() {
			c.want("RunIteration elsewhere", c.rt.RunIteration(func(rt.RunEvent) {}), rt.WrongThreadError{})
		}
		c.want("the runtime's CreateWindow elsewhere", second(c.rt.CreateWindow(c.pendingWindow("a"), nil)), rt.WrongThreadError{})
		c.want("the runtime's CreateWebview elsewhere", second(c.rt.CreateWebview(unknown, c.pendingWebview("a"))), rt.WrongThreadError{})
		c.rt.Close() // does nothing
	})
	foreign := &foreignBuilder{}
	pending := must[*rt.PendingWindow](c, "NewPendingWindow")(rt.NewPendingWindow(foreign, "a"))
	invalid := func(what string, err error) {
		c.t.Helper()
		if _, ok := err.(rt.InvalidArgumentError); !ok {
			c.errorf("%s: %v, want an invalid argument", what, err)
		}
	}
	invalid("a builder of another runtime", second(c.rt.CreateWindow(pending, nil)))
	if foreign.closed != 1 {
		c.errorf("the builder of another runtime is closed %d times", foreign.closed)
	}
	w, views := c.open("main", "view") // which shows that Close elsewhere did nothing
	handle := c.rt.Handle()
	invalid("no window", second(c.rt.CreateWindow(nil, nil)))
	invalid("no webview", second(handle.CreateWebview(w.ID, nil)))
	invalid("no position", w.Dispatcher.SetPosition(nil))
	invalid("no size", w.Dispatcher.SetSize(nil))
	invalid("no url", views[0].Dispatcher.Navigate((*url.URL)(nil)))
	icon := rt.Icon{RGBA: []byte{1, 2, 3}, Width: 1, Height: 1}
	b, err := c.s.Type.NewWindowBuilder().Icon(icon)
	if _, ok := err.(rt.InvalidIconError); !ok || b != nil {
		c.errorf("an icon with half a pixel: %v, %v", b, err)
	}
}

// A nil listener gets an ID and is never called. A method that can return an error does, and the others
// do nothing.
func ruleNilCallbacks(c *checker) {
	w, views := c.open("main", "main")
	invalid := func(what string, err error) {
		c.t.Helper()
		if _, ok := err.(rt.InvalidArgumentError); !ok {
			c.errorf("%s: %v, want an invalid argument", what, err)
		}
	}
	if a, b := w.Dispatcher.OnWindowEvent(nil), w.Dispatcher.OnWindowEvent(nil); a == b {
		c.errorf("two listeners have the ID %d", a)
	}
	views[0].Dispatcher.OnWebviewEvent(nil)
	if !c.mobile() {
		invalid("RunIteration", c.rt.RunIteration(nil))
	}
	invalid("RunReturn", second(c.rt.RunReturn(nil)))
	invalid("RunOnMainThread", c.rt.Handle().RunOnMainThread(nil))
	invalid("WithWebview", views[0].Dispatcher.WithWebview(nil))
	invalid("EvalScriptWithCallback", views[0].Dispatcher.EvalScriptWithCallback("1", nil))
	c.rt.Handle().RunOnAndroidContext(nil)
	if c.s.SendWebviewEvent != nil {
		c.settle()
		c.s.SendWebviewEvent(c.rt, views[0])
	}
	_ = w.Dispatcher.Close() // is told to the nil listeners
	c.settle()
}
