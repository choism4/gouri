// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package tao

import "testing"

type fakeEventLoopBackend struct {
	loop *fakeEventLoop
}

func (b *fakeEventLoopBackend) NewEventLoop(*PlatformEventLoopAttributes) PlatformEventLoop {
	return b.loop
}

type fakeEventLoop struct {
	ran    bool
	target *fakeWindowTarget
	proxy  *fakeProxy
}

func (l *fakeEventLoop) Run(handler EventHandler) {
	l.ran = true
	cf := DefaultControlFlow()
	t := EventLoopWindowTarget{p: l.target}
	handler(EventNewEvents{Cause: StartCauseInit{}}, &t, &cf)
}
func (l *fakeEventLoop) CreateProxy() PlatformEventLoopProxy         { return l.proxy }
func (l *fakeEventLoop) WindowTarget() PlatformEventLoopWindowTarget { return l.target }

type fakeWindowTarget struct {
	monitors     []PlatformMonitorHandle
	filter       DeviceEventFilter
	themeSet     *Theme
	progressSet  ProgressBarState
	cursorPos    PhysicalPositionF64
	cursorErr    ExternalError
	primary      MonitorHandle
	primaryOK    bool
	pointMonitor PlatformMonitorHandle
	pointOK      bool
}

func (t *fakeWindowTarget) AvailableMonitors() []PlatformMonitorHandle { return t.monitors }
func (t *fakeWindowTarget) PrimaryMonitor() (MonitorHandle, bool)      { return t.primary, t.primaryOK }
func (t *fakeWindowTarget) MonitorFromPoint(float64, float64) (PlatformMonitorHandle, bool) {
	return t.pointMonitor, t.pointOK
}
func (t *fakeWindowTarget) SetDeviceEventFilter(f DeviceEventFilter) { t.filter = f }
func (t *fakeWindowTarget) CursorPosition() (PhysicalPositionF64, ExternalError) {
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

func TestEventLoopDefaultsAndForwarding(t *testing.T) {
	if _, ok := DefaultControlFlow().(ControlFlowPoll); !ok {
		t.Error("DefaultControlFlow() should be ControlFlowPoll")
	}
	if exit, ok := ControlFlowExit.(ControlFlowExitWithCode); !ok || exit.Code != 0 {
		t.Error("ControlFlowExit should be ControlFlowExitWithCode{0}")
	}
	if DefaultDeviceEventFilter() != DeviceEventFilterUnfocused {
		t.Error("DefaultDeviceEventFilter() should be Unfocused")
	}
	if DeviceEventFilterAlways != 0 || DeviceEventFilterUnfocused != 1 || DeviceEventFilterNever != 2 {
		t.Error("DeviceEventFilter order mismatch")
	}

	m := fakeMonitor{id: 1, name: "Primary", hasName: true}
	ft := &fakeWindowTarget{
		monitors:     []PlatformMonitorHandle{m},
		primary:      NewMonitorHandle(m),
		primaryOK:    true,
		pointMonitor: m,
		pointOK:      true,
		cursorPos:    PhysicalPositionF64{X: 12.5, Y: 34.5},
	}
	fp := &fakeProxy{}
	fl := &fakeEventLoop{target: ft, proxy: fp}
	el := NewEventLoop(&fakeEventLoopBackend{loop: fl})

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
	if _, ok := target.MonitorFromPoint(1, 2); !ok {
		t.Error("MonitorFromPoint expected ok=true")
	}
	target.SetDeviceEventFilter(DeviceEventFilterNever)
	if ft.filter != DeviceEventFilterNever {
		t.Error("SetDeviceEventFilter did not forward")
	}
	if pos, err := target.CursorPosition(); err != nil || pos != ft.cursorPos {
		t.Errorf("CursorPosition() = (%+v, %v)", pos, err)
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
	err := proxy.SendEvent("after-close")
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
}
