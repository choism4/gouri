package windows

import (
	"sync"
	"sync/atomic"

	taowin "github.com/choism4/gouri/internal/port/tao/platform_impl/windows"
)

// errWindowThreadGone is returned for work that will never run, because the UI thread
// has left its message loop.
var errWindowThreadGone = taowin.ErrThreadGone

// winMainDispatcher hands functions to the UI thread, which runs them in Drain.
type winMainDispatcher struct {
	mu     sync.Mutex
	queue  []func()
	wakeup func()
	stopCh chan struct{}
	closed bool
}

func newWinMainDispatcher(wakeup func()) *winMainDispatcher {
	return &winMainDispatcher{
		wakeup: wakeup,
		stopCh: make(chan struct{}),
	}
}

// Dispatch queues fn and does not wait. An error means that fn will never run. Without
// an error it can still be dropped, if the UI thread stops before it gets there.
func (d *winMainDispatcher) Dispatch(fn func()) error {
	if fn == nil {
		return nil
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return errWindowThreadGone
	}
	d.queue = append(d.queue, fn)
	wakeup := d.wakeup
	d.mu.Unlock()
	if wakeup != nil {
		wakeup()
	}
	return nil
}

// DispatchSync queues fn and waits for it. It returns nil once fn has run, and an error
// if fn has not run and never will.
func (d *winMainDispatcher) DispatchSync(fn func()) error {
	if fn == nil {
		return nil
	}
	done := make(chan struct{})
	var claimed atomic.Bool // by the UI thread to run fn, or by the waiter to give up
	var panicVal any
	if err := d.Dispatch(func() {
		if !claimed.CompareAndSwap(false, true) {
			return
		}
		defer func() {
			panicVal = recover()
			close(done)
		}()
		fn()
	}); err != nil {
		return err
	}
	select {
	case <-done:
	case <-d.stopCh:
		if claimed.CompareAndSwap(false, true) {
			return errWindowThreadGone
		}
		<-done // fn has started
	}
	if panicVal != nil {
		panic(panicVal)
	}
	return nil
}

// Drain runs what is queued. UI thread.
func (d *winMainDispatcher) Drain() int {
	d.mu.Lock()
	batch := d.queue
	d.queue = nil
	d.mu.Unlock()
	for _, fn := range batch {
		fn()
	}
	return len(batch)
}

// Close drops what is queued and rejects what comes later.
func (d *winMainDispatcher) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.closed = true
		d.queue = nil
		close(d.stopCh)
	}
}
