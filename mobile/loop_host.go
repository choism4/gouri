// Original host adapter for the Android event pipe. The looper driver is
// injected so plain tests exercise the real pipe and shutdown protocol.
package main

import (
	"errors"
	a "github.com/choism4/gouri/internal/port/tao/platform_impl/android"
	"os"
	"sync/atomic"
	"time"
)

type loopDriver interface {
	register(int) error
	owner() bool
	poll(time.Duration) (int, error)
	wake()
	unregister(int) error
}
type pipeHost struct {
	driver   loopDriver
	pipe     func() ([2]*os.File, error)
	attached atomic.Bool
	closed   atomic.Bool
}

func newPipeHost(d loopDriver) *pipeHost {
	return &pipeHost{driver: d, pipe: a.NewEventPipe()}
}
func (h *pipeHost) Attach() error {
	if !h.attached.CompareAndSwap(false, true) {
		return errors.New("Android host already attached")
	}
	pair, err := h.pipe()
	if err != nil {
		h.closed.Store(true)
		return err
	}
	if err = h.driver.register(int(pair[0].Fd())); err != nil {
		h.closed.Store(true)
		return errors.Join(err, pair[0].Close(), pair[1].Close())
	}
	return nil
}
func (h *pipeHost) Owner() bool { return !h.closed.Load() && h.driver.owner() }
func (h *pipeHost) Poll(timeout time.Duration) (int, error) {
	if !h.Owner() {
		return 0, a.ErrWrongThread
	}
	return h.driver.poll(timeout)
}
func (h *pipeHost) Read() (a.Record, error) {
	if !h.Owner() {
		return a.Record{}, a.ErrWrongThread
	}
	pair, err := h.pipe()
	if err != nil {
		return a.Record{}, err
	}
	return a.PollEvents(pair[0])
}
func (h *pipeHost) Write(r a.Record) error {
	if h.closed.Load() {
		return nil
	}
	pair, err := h.pipe()
	if err != nil {
		return err
	}
	err = a.Wake(pair[1], r)
	if h.closed.Load() {
		return nil
	}
	return err
}
func (h *pipeHost) Wake() { h.driver.wake() }
func (h *pipeHost) Close() error {
	if h.closed.Load() {
		return nil
	}
	if !h.Owner() {
		return a.ErrWrongThread
	}
	h.closed.Store(true)
	pair, _ := h.pipe()
	return errors.Join(h.driver.unregister(int(pair[0].Fd())), pair[0].Close(), pair[1].Close())
}
