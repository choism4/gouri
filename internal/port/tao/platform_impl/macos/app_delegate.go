// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/app_delegate.rs.
package macos

import (
	"log/slog"
	"os"

	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/url"
)

type ActivationPolicy int

const (
	Regular ActivationPolicy = iota
	Accessory
	Prohibited
)

type auxiliary struct {
	policy          ActivationPolicy
	visible, ignore bool
	lastShow        *tao.Instant
}

func (l *EventLoop) SetActivationPolicy(p ActivationPolicy) { l.aux.policy = p }

func (l *EventLoop) SetDockVisibility(v bool) { l.aux.visible = v }

func (l *EventLoop) SetActivateIgnoringOtherApps(v bool) { l.aux.ignore = v }

// SetShouldTerminate sets the function that answers applicationShouldTerminate:, which AppKit asks for Command-Q, the
// Quit entries of the application menu and the Dock, and a logout. It runs on the main thread. tao has no such method,
// and nobody can refuse there. Without a function the process ends too.
func (l *EventLoop) SetShouldTerminate(f func() bool) { l.mayTerminate = f }

func (s *loopState) shouldTerminate() bool { return s.mayTerminate == nil || s.mayTerminate() }

func (s *loopState) notify(event tao.Event) {
	// A synchronous delegate call can arrive during a nested AppKit run loop.
	// Do not recursively borrow the application callback.
	if s.inCallback {
		s.QueueEvent(StaticEvent{Event: event})
		s.delegateWaits = true
		return
	}
	s.batch(func() { s.dispatch(event) })
}

// openURLs leaves out what does not parse, silently, and sends the event
// even when nothing is left, as upstream does.
func (s *loopState) openURLs(inputs []string) {
	var urls []*url.URL
	for _, input := range inputs {
		if u, err := url.Parse(input); err == nil {
			urls = append(urls, u)
		}
	}
	s.notify(tao.EventOpened{URLs: urls})
}

func (s *loopState) continueActivity(raw string) bool {
	const prefix = "`application:continueUserActivity:restorationHandler:`: "
	if raw == "" {
		slog.Error(prefix + "restore webbrowsing activity but url is empty")
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		slog.Error(prefix + "failed to parse url " + err.Error())
		return false
	}
	s.notify(tao.EventOpened{URLs: []*url.URL{u}})
	return true
}

func (s *loopState) reopen(visible bool) bool {
	s.notify(tao.EventReopen{HasVisibleWindows: visible})
	return visible
}

// exitProcess is replaced by tests.
var exitProcess = os.Exit

// willTerminate handles applicationWillTerminate:. AppKit ends the process with code 0 when it
// returns, so RunReturn does not get to go on with a panic.
func (s *loopState) willTerminate() {
	defer func() {
		if s.firstPanic != nil {
			exitProcess(2) // as after any other panic in Go
		}
	}()
	defer s.stopAppOnPanic()
	sys.AutoreleasePool(s.terminate)
}

func (s *loopState) terminate() {
	if s.inCallback {
		// The handler itself has asked AppKit to terminate, and is still running. It does not
		// get LoopDestroyed, since the process ends before it returns; tao hangs here. Stopping
		// matters only if AppKit should come back.
		s.native.stopAndPost()
		return
	}
	s.exit()
}

func (t *EventLoopWindowTarget) HideApplication() { t.state.native.application("hide:") }

func (t *EventLoopWindowTarget) ShowApplication() { t.state.native.application("unhide:") }

func (t *EventLoopWindowTarget) HideOtherApplications() {
	t.state.native.application("hideOtherApplications:")
}

func (t *EventLoopWindowTarget) SetActivationPolicyAtRuntime(p ActivationPolicy) {
	t.state.native.policy(p)
}

func (t *EventLoopWindowTarget) SetDockVisibility(v bool) {
	if t.state.native.ownsDelegate() {
		t.state.dock(v)
	}
}
