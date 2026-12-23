package windows

import (
	"errors"
	"testing"
	"time"
)

// result waits for a value another goroutine sends, and fails instead of hanging.
func result[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("no answer after 10 s")
		panic("unreachable")
	}
}

func TestDispatcherStopped(t *testing.T) {
	d := newWinMainDispatcher(nil)
	d.Close()
	ran := false
	fn := func() { ran = true }
	if err := d.Dispatch(fn); !errors.Is(err, errWindowThreadGone) {
		t.Errorf("Dispatch: %v, want %v", err, errWindowThreadGone)
	}
	if err := d.DispatchSync(fn); !errors.Is(err, errWindowThreadGone) {
		t.Errorf("DispatchSync: %v, want %v", err, errWindowThreadGone)
	}
	if n := d.Drain(); n != 0 || ran {
		t.Errorf("%d functions ran after Close", n)
	}
}

func TestDispatcherStopsBeforeQueuedWork(t *testing.T) {
	queued := make(chan struct{})
	d := newWinMainDispatcher(func() { close(queued) })
	ran := false
	done := make(chan error, 1)
	go func() { done <- d.DispatchSync(func() { ran = true }) }()
	result(t, queued)
	d.Close()
	if err := result(t, done); !errors.Is(err, errWindowThreadGone) {
		t.Errorf("DispatchSync: %v, want %v", err, errWindowThreadGone)
	}
	if d.Drain(); ran {
		t.Error("ran although the caller was told it never would")
	}
}

// Work that has started is waited for, also when the dispatcher stops meanwhile.
func TestDispatcherStopsDuringWork(t *testing.T) {
	queued := make(chan struct{})
	d := newWinMainDispatcher(func() { close(queued) })
	finished := false
	done := make(chan error, 1)
	go func() {
		done <- d.DispatchSync(func() {
			d.Close()
			time.Sleep(50 * time.Millisecond) // time for the waiter to give up too early
			finished = true
		})
	}()
	result(t, queued)
	d.Drain()
	if err := result(t, done); err != nil || !finished {
		t.Errorf("error %v, finished %v; want nil, true", err, finished)
	}
}

func TestDispatcherPassesPanicsOn(t *testing.T) {
	queued := make(chan struct{})
	d := newWinMainDispatcher(func() { close(queued) })
	got := make(chan any, 1)
	go func() {
		defer func() { got <- recover() }()
		_ = d.DispatchSync(func() { panic("boom") })
	}()
	result(t, queued)
	d.Drain()
	if v := result(t, got); v != "boom" {
		t.Errorf("recovered %v, want boom", v)
	}
}
