// SPDX-License-Identifier: Apache-2.0 OR MIT

package runtimetest

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"

	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
	"github.com/choism4/gouri/internal/port/url"
)

// Subject is a runtime to check, and what the rules cannot find out through the contract.
type Subject struct {
	// Type makes the runtimes. Every rule makes one of its own.
	Type rt.RuntimeType
	// GOOS is the system that the runtime works for, or "" for the one the test runs on.
	GOOS string
	// Main runs a rule on the main thread of the runtime and returns when it has ended. If it is nil,
	// each rule has a goroutine of its own. AppKit needs the first thread of the process.
	Main func(rule func())
	// Turn runs the loop for a moment. It is needed where RunIteration does not work.
	Turn func(runtime rt.Runtime, callback func(rt.RunEvent)) error
	// Queued is the number of messages that wait for the main thread. Without it the rules about the
	// end of the loop allow a call from another goroutine to come too late.
	Queued func(runtime rt.Runtime) int
	// SendWebviewEvent makes the system send WebviewEventDragDrop to the webview. It is called on the
	// main thread, and the event may come in a later turn. Without it the events of webviews are not
	// checked.
	SendWebviewEvent func(runtime rt.Runtime, webview rt.DetachedWebview)
	// RealObjects says that the native objects in WebviewAttributes have to be real ones, or that a new
	// webview takes them over. Then only webviews that are never created get the made up ones of the rules.
	RealObjects bool
}

// deadline is long, as a real webview can take seconds on a busy machine.
const deadline = 60 * time.Second

// Rules are the names of the rules, in order. A system that allows only one runtime for each process
// needs a process for each: go test -run 'Test/rule'.
func Rules() []string {
	var names []string
	for _, r := range rules {
		names = append(names, r.name)
	}
	return names
}

// Check tests every rule of the contract, each as a subtest.
func Check(t *testing.T, s Subject) {
	if s.GOOS == "" {
		s.GOOS = runtime.GOOS
	}
	if s.Main == nil {
		s.Main = func(rule func()) {
			done := make(chan struct{})
			go func() { defer close(done); rule() }()
			<-done
		}
	}
	for _, r := range rules {
		t.Run(r.name, func(t *testing.T) {
			ended := make(chan struct{})
			go func() {
				select {
				case <-ended:
				case <-time.After(2 * deadline):
					panic("runtimetest: the rule " + r.name + " hangs")
				}
			}()
			defer close(ended)
			s.Main(func() {
				c := &checker{t: t, s: s, main: thread()}
				defer c.stopped()
				c.rt = must[rt.Runtime](c, "New")(s.Type.New(rt.RuntimeInitArgs{}))
				defer c.rt.Close()
				r.check(c)
			})
		})
	}
}

type checker struct {
	t    *testing.T
	s    Subject
	rt   rt.Runtime
	main string
	// Only for the main thread.
	seen func(rt.RunEvent) // gets the events of turn
}

// stop ends a rule. FailNow is only for the goroutine of the test, which is not that of the rule.
type stop struct{}

func (c *checker) stopped() {
	if r := recover(); r != nil && r != any(stop{}) {
		panic(r)
	}
}

func (c *checker) errorf(format string, args ...any) { c.t.Helper(); c.t.Errorf(format, args...) }

func (c *checker) fatalf(format string, args ...any) {
	c.t.Helper()
	c.t.Errorf(format, args...)
	panic(stop{})
}

func must[T any](c *checker, what string) func(T, error) T {
	return func(v T, err error) T {
		c.t.Helper()
		if err != nil {
			c.fatalf("%s: %v", what, err)
		}
		return v
	}
}

func (c *checker) ok(what string, err error) {
	c.t.Helper()
	if err != nil {
		c.errorf("%s: %v", what, err)
	}
}

func (c *checker) want(what string, got, want error) {
	c.t.Helper()
	if !errors.Is(got, want) {
		c.errorf("%s: %v, want %v", what, got, want)
	}
}

func (c *checker) lines(what string, got []string, want ...string) {
	c.t.Helper()
	if !slices.Equal(got, want) {
		c.errorf("%s: got\n\t%q\nwant\n\t%q", what, got, want)
	}
}

func second[T any](_ T, err error) error { return err }

func (c *checker) mobile() bool { return mobile(c.s.GOOS) }

// turn lets the loop run for a moment.
func (c *checker) turn() {
	c.t.Helper()
	callback := func(e rt.RunEvent) {
		if c.seen != nil {
			c.seen(e)
		}
	}
	run := c.s.Turn
	if run == nil {
		run = rt.Runtime.RunIteration
	}
	if err := run(c.rt, callback); err != nil {
		c.fatalf("the loop: %v", err)
	}
}

// until lets the loop run until something has happened.
func (c *checker) until(what string, done func() bool) {
	c.t.Helper()
	for end := time.Now().Add(deadline); !done(); {
		if time.Now().After(end) {
			c.fatalf("never: %s", what)
		}
		c.turn()
	}
}

// settle lets the loop handle what is queued.
func (c *checker) settle() {
	c.t.Helper()
	handled := false
	ctx := new(int)
	seen := c.seen
	c.seen = func(e rt.RunEvent) {
		if u, ok := e.(rt.RunEventUserEvent); ok && u.Event == any(ctx) {
			handled = true
		} else if seen != nil {
			seen(e)
		}
	}
	c.ok("SendEvent", c.rt.CreateProxy().SendEvent(ctx))
	c.until("the queue is handled", func() bool { return handled })
	c.seen = seen
}

// worker runs f on another goroutine. The channel is closed when it has ended.
func (c *checker) worker(f func()) <-chan struct{} {
	done := make(chan struct{})
	go func() { defer close(done); defer c.stopped(); f() }()
	return done
}

// during runs f on another goroutine while the loop runs.
func (c *checker) during(f func()) {
	c.t.Helper()
	done := c.worker(f)
	c.until("the calls from another goroutine return", func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
}

// elsewhere runs f on another goroutine while the main thread waits, so nothing in f may wait for it.
func (c *checker) elsewhere(f func()) {
	c.t.Helper()
	select {
	case <-c.worker(f):
	case <-time.After(deadline):
		c.fatalf("a call from another goroutine hangs")
	}
}

// bothThreads runs f on the main thread and elsewhere.
func (c *checker) bothThreads(f func()) {
	c.t.Helper()
	f()
	c.elsewhere(f)
}

func (c *checker) pendingWebview(label string) *rt.PendingWebview {
	c.t.Helper()
	p := must[*rt.PendingWebview](c, "NewPendingWebview")(rt.NewPendingWebview(rt.NewWebviewAttributes(tauriutils.DefaultWebviewUrl()), label))
	p.URL = "about:blank"
	return p
}

func (c *checker) pendingWindow(label string) *rt.PendingWindow {
	c.t.Helper()
	return must[*rt.PendingWindow](c, "NewPendingWindow")(rt.NewPendingWindow(c.s.Type.NewWindowBuilder().Title(label), label))
}

// open makes a window, with a webview for each label.
func (c *checker) open(label string, webviews ...string) (rt.DetachedWindow, []rt.DetachedWebview) {
	c.t.Helper()
	w := must[rt.DetachedWindow](c, "CreateWindow")(c.rt.CreateWindow(c.pendingWindow(label), nil))
	var views []rt.DetachedWebview
	for _, v := range webviews {
		views = append(views, must[rt.DetachedWebview](c, "CreateWebview")(c.rt.CreateWebview(w.ID, c.pendingWebview(v))))
	}
	return w, views
}

// describe names the events that the rules look at. A system sends others whenever it likes.
func describe(event any) string {
	switch e := event.(type) {
	case rt.WindowEventCloseRequested:
		return "close requested"
	case rt.WindowEventDestroyed:
		return "destroyed"
	case rt.RunEventReady:
		return "ready"
	case rt.RunEventExit:
		return "exit"
	case rt.RunEventExitRequested:
		if e.Code == nil {
			return "exit requested"
		}
		return fmt.Sprintf("exit requested with %d", *e.Code)
	case rt.RunEventUserEvent:
		return fmt.Sprintf("user event %v", e.Event)
	case rt.RunEventWindowEvent:
		if s := describe(e.Event); s != "" {
			return "window " + e.Label + " " + s
		}
	}
	return ""
}

// object is a reference to a made up native object. It counts its releases.
func (c *checker) object(released *int) rt.NativeRef {
	return rt.NewNativeRef("object", c.rt.Handle().ReleaseOnMainThread, func() {
		*released++
		if thread() != c.main {
			c.errorf("an object of the main thread is released on another one")
		}
	})
}

func (c *checker) withObject(p *rt.PendingWebview, released *int) *rt.PendingWebview {
	p.WebviewAttributes.Environment = c.object(released)
	return p
}

func parse(c *checker, s string) *url.URL {
	c.t.Helper()
	return must[*url.URL](c, "url")(url.Parse(s))
}
