package main

import (
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/tao"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
)

type testDriver struct {
	foreign                atomic.Bool
	registerErr, removeErr error
	registered, removed    int
	entered, woken         chan struct{}
}

func (d *testDriver) register(int) error { d.registered++; return d.registerErr }
func (d *testDriver) owner() bool        { return !d.foreign.Load() }
func (d *testDriver) poll(time.Duration) (int, error) {
	close(d.entered)
	select {
	case <-d.woken:
		d.foreign.Store(false)
		return -1, nil
	case <-time.After(3 * time.Second):
		return 0, errors.New("blocked poll never woke")
	}
}
func (d *testDriver) wake()                { close(d.woken) }
func (d *testDriver) unregister(int) error { d.removed++; return d.removeErr }

type testHost struct{ *pipeHost }

func (testHost) WithEnv(func(a.WindowEnv) error) error { panic("unexpected JNI call") }
func checkClosed(t *testing.T, pair [2]*os.File) {
	t.Helper()
	for _, f := range pair {
		// Windows Stat reports an invalid handle. A second Close checks
		// the Go file state on every platform and cleans up a leaked endpoint.
		if err := f.Close(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("pipe endpoint open: %v", err)
		}
	}
}
func TestPipeHostFailureAndOwner(t *testing.T) {
	fault := errors.New("driver failure")
	d := &testDriver{registerErr: fault}
	h := newPipeHost(d)
	if !errors.Is(h.Attach(), fault) {
		t.Fatal("lost register error")
	}
	pair, _ := h.pipe()
	checkClosed(t, pair)
	d = &testDriver{removeErr: fault}
	h = newPipeHost(d)
	if err := h.Attach(); err != nil {
		t.Fatal(err)
	}
	if h.Attach() == nil || d.registered != 1 {
		t.Fatal("attached twice")
	}
	d.foreign.Store(true)
	if _, err := h.Poll(0); !errors.Is(err, a.ErrWrongThread) {
		t.Fatal(err)
	}
	if _, err := h.Read(); !errors.Is(err, a.ErrWrongThread) {
		t.Fatal(err)
	}
	if err := h.Close(); !errors.Is(err, a.ErrWrongThread) {
		t.Fatal(err)
	}
	d.foreign.Store(false)
	if err := h.Close(); !errors.Is(err, fault) {
		t.Fatal(err)
	}
	pair, _ = h.pipe()
	checkClosed(t, pair)
	if d.removed != 1 {
		t.Fatal(d.removed)
	}
}
func TestPipeHostCloseDuringWait(t *testing.T) {
	d := &testDriver{entered: make(chan struct{}), woken: make(chan struct{})}
	h := testHost{newPipeHost(d)}
	q := &a.Events{}
	b := &a.Backend{Native: h, Events: q}
	record := a.Record{Kind: a.Started, ID: -25}
	if err := h.Write(record); err != nil {
		t.Fatal(err)
	}
	l, err := b.Attach()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.Read(); err != nil || got != record {
		t.Fatal(got, err)
	}
	d.foreign.Store(true)
	if _, err := l.RunReturn(nil); !errors.Is(err, a.ErrWrongThread) {
		t.Fatal(err)
	}
	d.foreign.Store(false)
	done := make(chan error, 1)
	go func() {
		<-d.entered
		d.foreign.Store(true)
		done <- l.CloseChecked()
	}()
	_, err = l.RunReturn(func(_ tao.Event, _ *tao.EventLoopWindowTarget, flow *tao.ControlFlow) { *flow = tao.ControlFlowWait{} })
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if !errors.Is(err, a.ErrLoopClosed) || d.removed != 1 {
		t.Fatal(err, d.removed)
	}
	if err := h.Write(record); err != nil {
		t.Fatal(err)
	}
	if err := q.Lifecycle(h, 1, "destroy"); err != nil {
		t.Fatal(err)
	}
	pair, _ := h.pipe()
	checkClosed(t, pair)
}
