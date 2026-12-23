// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import (
	"errors"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
)

type fakeEventLoopBackend struct {
	loop *fakeEventLoop
	err  error
}

func (b *fakeEventLoopBackend) NewEventLoop(*PlatformEventLoopAttributes) (PlatformEventLoop, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.loop, nil
}

type fakeEventLoop struct {
	ran    bool
	closed bool
	target *fakeWindowTarget
	proxy  *fakeProxy
}

func (l *fakeEventLoop) Run(handler EventHandler) {
	l.ran = true
	cf := DefaultControlFlow()
	t := NewEventLoopWindowTarget(l.target)
	handler(EventNewEvents{Cause: StartCauseInit{}}, &t, &cf)
}
func (l *fakeEventLoop) CreateProxy() PlatformEventLoopProxy         { return l.proxy }
func (l *fakeEventLoop) WindowTarget() PlatformEventLoopWindowTarget { return l.target }
func (l *fakeEventLoop) Close()                                      { l.closed = true }

type fakeWindowTarget struct {
	monitors     []PlatformMonitorHandle
	filter       DeviceEventFilter
	themeSet     *Theme
	progressSet  ProgressBarState
	cursorPos    dpi.PhysicalPositionF64
	cursorErr    ExternalError
	primary      MonitorHandle
	primaryOK    bool
	pointMonitor PlatformMonitorHandle
	pointOK      bool
	lastPoint    [2]float64
}

func (t *fakeWindowTarget) AvailableMonitors() []PlatformMonitorHandle { return t.monitors }
func (t *fakeWindowTarget) PrimaryMonitor() (MonitorHandle, bool)      { return t.primary, t.primaryOK }
func (t *fakeWindowTarget) MonitorFromPoint(x, y float64) (PlatformMonitorHandle, bool) {
	t.lastPoint = [2]float64{x, y}
	return t.pointMonitor, t.pointOK
}
func (t *fakeWindowTarget) SetDeviceEventFilter(f DeviceEventFilter) { t.filter = f }
func (t *fakeWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, ExternalError) {
	return t.cursorPos, t.cursorErr
}
func (t *fakeWindowTarget) SetProgressBar(p ProgressBarState) { t.progressSet = p }
func (t *fakeWindowTarget) SetTheme(theme *Theme)             { t.themeSet = theme }

type fakeProxy struct {
	sent   []any
	closed bool
}

func (p *fakeProxy) Clone() PlatformEventLoopProxy { return p }
func (p *fakeProxy) SendEvent(ev any) error {
	if p.closed {
		return EventLoopClosed{Event: ev}
	}
	p.sent = append(p.sent, ev)
	return nil
}

func TestEventLoopDefaultsErrorsAndForwarding(t *testing.T) {
	if _, ok := DefaultControlFlow().(ControlFlowPoll); !ok {
		t.Error("DefaultControlFlow() should be ControlFlowPoll")
	}
	if !ControlFlowExit.Equal(ControlFlowExitWithCode{Code: 0}) {
		t.Error("ControlFlowExit should equal ControlFlowExitWithCode{0}")
	}
	if (ControlFlowExitWithCode{Code: 1}).Equal(ControlFlowExitWithCode{Code: 2}) {
		t.Error("different exit codes should not be equal")
	}
	now := InstantNow()
	if !(ControlFlowWaitUntil{Instant: now}).Equal(ControlFlowWaitUntil{Instant: now}) {
		t.Error("equal WaitUntil should be equal")
	}
	if (ControlFlowWaitUntil{Instant: now}).Equal(ControlFlowWaitUntil{Instant: now.Add(time.Second)}) {
		t.Error("different WaitUntil instants must not be equal")
	}
	if DefaultDeviceEventFilter() != DeviceEventFilterUnfocused {
		t.Error("DefaultDeviceEventFilter() should be Unfocused")
	}
	if DeviceEventFilterAlways != 0 || DeviceEventFilterUnfocused != 1 || DeviceEventFilterNever != 2 {
		t.Error("DeviceEventFilter order mismatch")
	}

	// NewEventLoop propagates errors (e.g. off main thread).
	if _, err := NewEventLoop(&fakeEventLoopBackend{err: errors.New("not main thread")}); err == nil {
		t.Fatal("expected NewEventLoop error")
	}

	m := fakeMonitor{id: 1, name: "Primary", hasName: true}
	ft := &fakeWindowTarget{
		monitors:     []PlatformMonitorHandle{m},
		primary:      NewMonitorHandle(m),
		primaryOK:    true,
		pointMonitor: m,
		pointOK:      true,
		cursorPos:    dpi.PhysicalPositionF64{X: 12.5, Y: 34.5},
	}
	fp := &fakeProxy{}
	fl := &fakeEventLoop{target: ft, proxy: fp}
	el, err := NewEventLoop(&fakeEventLoopBackend{loop: fl})
	if err != nil {
		t.Fatalf("NewEventLoop: %v", err)
	}

	if el.String() != "EventLoop { .. }" {
		t.Errorf("EventLoop.String() = %q", el.String())
	}
	target := el.WindowTarget()
	if target.String() != "EventLoopWindowTarget { .. }" {
		t.Errorf("EventLoopWindowTarget.String() = %q", target.String())
	}
	if len(target.AvailableMonitors()) != 1 {
		t.Error("AvailableMonitors len mismatch")
	}
	if _, ok := target.PrimaryMonitor(); !ok {
		t.Error("PrimaryMonitor expected ok=true")
	}
	if _, ok := target.MonitorFromPoint(3, 4); !ok || ft.lastPoint != [2]float64{3, 4} {
		t.Errorf("MonitorFromPoint mismatch: lastPoint=%v", ft.lastPoint)
	}
	target.SetDeviceEventFilter(DeviceEventFilterNever)
	if ft.filter != DeviceEventFilterNever {
		t.Error("SetDeviceEventFilter did not forward")
	}
	if pos, err := target.CursorPosition(); err != nil || pos != ft.cursorPos {
		t.Errorf("CursorPosition() = (%+v, %v)", pos, err)
	}
	prog := uint64(55)
	st := ProgressStatePaused
	target.SetProgressBar(ProgressBarState{State: &st, Progress: &prog})
	if ft.progressSet.Progress == nil || *ft.progressSet.Progress != 55 || *ft.progressSet.State != ProgressStatePaused {
		t.Errorf("SetProgressBar did not forward: %+v", ft.progressSet)
	}
	dark := ThemeDark
	target.SetTheme(&dark)
	if ft.themeSet == nil || *ft.themeSet != ThemeDark {
		t.Error("SetTheme did not forward")
	}

	proxy := el.CreateProxy()
	if proxy.String() != "EventLoopProxy { .. }" {
		t.Errorf("EventLoopProxy.String() = %q", proxy.String())
	}
	if err := proxy.Clone().SendEvent("ping"); err != nil || len(fp.sent) != 1 || fp.sent[0] != "ping" {
		t.Errorf("SendEvent failed: err=%v sent=%v", err, fp.sent)
	}
	fp.closed = true
	err = proxy.SendEvent("after-close")
	if got, want := err.Error(), "Tried to wake up a closed `EventLoop`"; got != want {
		t.Errorf("EventLoopClosed.Error() = %q, want %q", got, want)
	}

	var sawInit bool
	el.Run(func(ev Event, _ *EventLoopWindowTarget, cf *ControlFlow) {
		if ne, ok := ev.(EventNewEvents); ok {
			_, sawInit = ne.Cause.(StartCauseInit)
		}
		*cf = ControlFlowExit
	})
	if !fl.ran || !sawInit {
		t.Errorf("Run did not invoke handler: ran=%v sawInit=%v", fl.ran, sawInit)
	}

	el.Close()
	if !fl.closed {
		t.Error("EventLoop.Close() did not call platform Close()")
	}
}
