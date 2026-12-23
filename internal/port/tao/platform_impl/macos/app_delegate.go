// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

// Translated from tao 0.37.3, src/platform_impl/macos/app_delegate.rs.
package macos

import (
	"log/slog"
	"net/url"
	"os"

	"github.com/choism4/gouri/internal/port/tao"
	rusturl "github.com/choism4/gouri/internal/port/url"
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

// EventOpened still carries net/url. Parse with the port of url first so
// normalization and acceptance follow the upstream delegate.
func parseOpened(raw string) (*url.URL, error) {
	u, err := rusturl.Parse(raw)
	if err != nil {
		return nil, err
	}
	v, err := url.Parse(u.String())
	if err != nil || v.String() != u.String() {
		// net/url rejects some valid url::Url paths, including a bare percent.
		// Preserve that serialization in the shared event type.
		return &url.URL{Scheme: u.Scheme(), Opaque: u.String()[len(u.Scheme())+1:]}, nil
	}
	return v, nil
}

func (s *loopState) notify(event tao.Event) {
	// A synchronous delegate call can arrive during a nested AppKit run loop.
	// Do not recursively borrow the application callback.
	if s.inCallback {
		s.QueueEvent(StaticEvent{event})
		// The handler may be past the queued events, and the loop about to sleep.
		s.native.wake()
		return
	}
	s.batch(func() { s.dispatch(event) })
}

func (s *loopState) openURLs(inputs []string) {
	var urls []*url.URL
	for _, input := range inputs {
		if u, err := parseOpened(input); err == nil {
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
	u, err := parseOpened(raw)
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
