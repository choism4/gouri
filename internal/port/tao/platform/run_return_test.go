// Copyright 2014-2021 The winit contributors
// Copyright 2021-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"errors"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

var errAndroidPoll = errors.New("simulated android poll failure")

type fakeAndroidNative struct {
	pollErr error
}

func (f *fakeAndroidNative) Attach() error                               { return nil }
func (f *fakeAndroidNative) Poll(time.Duration) (int, error)             { return 0, f.pollErr }
func (f *fakeAndroidNative) Read() (android.Record, error)               { return android.Record{}, nil }
func (f *fakeAndroidNative) Write(android.Record) error                  { return nil }
func (f *fakeAndroidNative) Wake()                                       {}
func (f *fakeAndroidNative) Owner() bool                                 { return true }
func (f *fakeAndroidNative) Close() error                                { return nil }
func (f *fakeAndroidNative) WithEnv(func(android.WindowEnv) error) error { return nil }

type stubRunReturnLoop struct {
	runs int
	code int32
}

func (l *stubRunReturnLoop) Run(h tao.EventHandler) { l.RunReturn(h) }
func (l *stubRunReturnLoop) RunReturn(h tao.EventHandler) int32 {
	l.runs++
	cf := tao.DefaultControlFlow()
	t := tao.NewEventLoopWindowTarget(stubWindowTarget{})
	h(tao.EventLoopDestroyed{}, &t, &cf)
	if exit, ok := cf.(tao.ControlFlowExitWithCode); ok {
		return exit.Code
	}
	return l.code
}
func (l *stubRunReturnLoop) CreateProxy() tao.PlatformEventLoopProxy { return nil }
func (l *stubRunReturnLoop) WindowTarget() tao.PlatformEventLoopWindowTarget {
	return stubWindowTarget{}
}
func (l *stubRunReturnLoop) Close() {}

type stubUnsupportedLoop struct{}

func (stubUnsupportedLoop) Run(tao.EventHandler)                    {}
func (stubUnsupportedLoop) CreateProxy() tao.PlatformEventLoopProxy { return nil }
func (stubUnsupportedLoop) WindowTarget() tao.PlatformEventLoopWindowTarget {
	return stubWindowTarget{}
}
func (stubUnsupportedLoop) Close() {}

type stubWindowTarget struct{}

func (stubWindowTarget) AvailableMonitors() []tao.PlatformMonitorHandle { return nil }
func (stubWindowTarget) PrimaryMonitor() (tao.MonitorHandle, bool)      { return tao.MonitorHandle{}, false }
func (stubWindowTarget) MonitorFromPoint(float64, float64) (tao.PlatformMonitorHandle, bool) {
	return nil, false
}
func (stubWindowTarget) SetDeviceEventFilter(tao.DeviceEventFilter) {}
func (stubWindowTarget) CursorPosition() (dpi.PhysicalPositionF64, tao.ExternalError) {
	return dpi.PhysicalPositionF64{}, nil
}
func (stubWindowTarget) SetProgressBar(tao.ProgressBarState) {}
func (stubWindowTarget) SetBadgeLabel(*string)               {}
func (stubWindowTarget) SetBadgeCount(*int64, *string)       {}
func (stubWindowTarget) SetTheme(*tao.Theme)                 {}

func TestRunReturnAndRunReturnLoop(t *testing.T) {
	stub := &stubRunReturnLoop{code: 7}
	if got := RunReturn(stub, func(e tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
		if _, ok := e.(tao.EventLoopDestroyed); !ok {
			t.Fatalf("expected EventLoopDestroyed, got %T", e)
		}
		*cf = tao.ControlFlowExitWithCode{Code: 42}
	}); got != 42 || stub.runs != 1 {
		t.Fatalf("RunReturn = (%d, runs=%d), want (42, 1)", got, stub.runs)
	}

	// Shared tao.EventLoop wrapping a desktop-style EventLoopExtRunReturn.
	el := tao.NewEventLoopFromPlatform(stub)
	code, err := RunReturnLoop(el, func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) {})
	if err != nil || code != 7 || stub.runs != 2 {
		t.Fatalf("RunReturnLoop desktop = (%d, %v, runs=%d), want (7, nil, 2)", code, err, stub.runs)
	}

	// Shared tao.EventLoop wrapping an unsupported implementation returns ErrRunReturnUnsupported.
	badEL := tao.NewEventLoopFromPlatform(stubUnsupportedLoop{})
	if _, err := RunReturnLoop(badEL, nil); !errors.Is(err, ErrRunReturnUnsupported) {
		t.Fatalf("RunReturnLoop unsupported err = %v, want ErrRunReturnUnsupported", err)
	}

	// Shared tao.EventLoop wrapping *android.EventLoop: exit code and error propagation (kills M3a/M3b).
	fn := &fakeAndroidNative{}
	androidLoop, err := (&android.Backend{Native: fn}).Attach()
	if err != nil {
		t.Fatal(err)
	}
	androidEL := tao.NewEventLoopFromPlatform(androidLoop)
	sawDestroyed := false
	code, err = RunReturnLoop(androidEL, func(e tao.Event, _ *tao.EventLoopWindowTarget, cf *tao.ControlFlow) {
		if _, ok := e.(tao.EventLoopDestroyed); ok {
			sawDestroyed = true
			return
		}
		*cf = tao.ControlFlowExitWithCode{Code: 19}
	})
	if err != nil || code != 19 || !sawDestroyed {
		t.Fatalf("RunReturnLoop android exit = (%d, %v, destroyed=%v), want (19, nil, true)", code, err, sawDestroyed)
	}
	fn.pollErr = errAndroidPoll
	_, err = RunReturnLoop(androidEL, func(tao.Event, *tao.EventLoopWindowTarget, *tao.ControlFlow) {})
	if !errors.Is(err, errAndroidPoll) {
		t.Fatalf("RunReturnLoop android poll err = %v, want %v", err, errAndroidPoll)
	}
}
