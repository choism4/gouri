package runtime

import (
	"context"
	goruntime "runtime"
	"sync"
)

// WakeupFunc is invoked when work is enqueued on a MainThreadDispatcher so a
// platform run loop (such as macOS dispatch_async_f on the main queue) can
// wake up and call Drain on the OS main thread.
type WakeupFunc func()

// LockMainThread pins the calling goroutine to its current OS thread.
// Platform run loops (AppKit/WebKit on macOS) must call this from init or main.
func LockMainThread() {
	goruntime.LockOSThread()
}

// MainThreadDispatcher queues closures from arbitrary goroutines for FIFO
// execution on the UI main thread.
type MainThreadDispatcher struct {
	mu     sync.Mutex
	queue  []func()
	wakeup WakeupFunc
	notify chan struct{}
	stopCh chan struct{}
	closed bool
}

// NewMainThreadDispatcher creates a new dispatcher with an optional platform
// wakeup callback. Passing nil uses the internal channel signal for Run/Drain.
func NewMainThreadDispatcher(wakeup WakeupFunc) *MainThreadDispatcher {
	return &MainThreadDispatcher{
		wakeup: wakeup,
		notify: make(chan struct{}, 1),
		stopCh: make(chan struct{}),
	}
}

// SetWakeup installs or replaces the platform wakeup callback.
func (d *MainThreadDispatcher) SetWakeup(wakeup WakeupFunc) {
	d.mu.Lock()
	d.wakeup = wakeup
	d.mu.Unlock()
}

func (d *MainThreadDispatcher) enqueue(fn func()) bool {
	if fn == nil {
		return false
	}

	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return false
	}
	d.queue = append(d.queue, fn)
	wakeup := d.wakeup
	d.mu.Unlock()

	select {
	case d.notify <- struct{}{}:
	default:
	}

	if wakeup != nil {
		wakeup()
	}
	return true
}

// Dispatch enqueues fn for asynchronous FIFO execution on the main thread.
func (d *MainThreadDispatcher) Dispatch(fn func()) {
	d.enqueue(fn)
}

// DispatchSync enqueues fn and blocks until it finishes executing on the main
// thread, or until the dispatcher is closed. Any panic raised by fn is
// re-panicked in the calling goroutine.
func (d *MainThreadDispatcher) DispatchSync(fn func()) {
	if fn == nil {
		return
	}

	done := make(chan struct{})
	var panicVal any

	ok := d.enqueue(func() {
		defer func() {
			panicVal = recover()
			close(done)
		}()
		fn()
	})
	if !ok {
		return
	}

	select {
	case <-done:
		if panicVal != nil {
			panic(panicVal)
		}
	case <-d.stopCh:
		select {
		case <-done:
			if panicVal != nil {
				panic(panicVal)
			}
		default:
		}
	}
}

// Drain executes all currently queued functions in FIFO order on the calling
// thread and returns the number of functions executed. Functions dispatched
// during Drain are left queued for the next Drain call.
func (d *MainThreadDispatcher) Drain() int {
	d.mu.Lock()
	if len(d.queue) == 0 {
		d.mu.Unlock()
		return 0
	}
	batch := d.queue
	d.queue = nil
	d.mu.Unlock()

	for _, fn := range batch {
		fn()
	}
	return len(batch)
}

// Pending returns the number of queued functions waiting to be drained.
func (d *MainThreadDispatcher) Pending() int {
	d.mu.Lock()
	n := len(d.queue)
	d.mu.Unlock()
	return n
}

// Run locks the calling goroutine to its OS thread and continuously drains
// dispatched closures until Close is called or ctx is canceled.
func (d *MainThreadDispatcher) Run(ctx context.Context) error {
	LockMainThread()
	for {
		d.Drain()
		select {
		case <-d.notify:
		case <-d.stopCh:
			d.Drain()
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Close stops accepting new tasks and unblocks any waiting Run or DispatchSync calls.
func (d *MainThreadDispatcher) Close() {
	d.mu.Lock()
	if !d.closed {
		d.closed = true
		close(d.stopCh)
	}
	d.mu.Unlock()
}

var (
	defaultMu         sync.RWMutex
	defaultDispatcher = NewMainThreadDispatcher(nil)
)

// DefaultDispatcher returns the process-wide MainThreadDispatcher.
func DefaultDispatcher() *MainThreadDispatcher {
	defaultMu.RLock()
	d := defaultDispatcher
	defaultMu.RUnlock()
	return d
}

// SetDefaultDispatcher replaces the process-wide MainThreadDispatcher.
func SetDefaultDispatcher(d *MainThreadDispatcher) {
	if d == nil {
		return
	}
	defaultMu.Lock()
	defaultDispatcher = d
	defaultMu.Unlock()
}

// MainThreadDispatch dispatches fn asynchronously onto the default main-thread dispatcher.
func MainThreadDispatch(fn func()) {
	DefaultDispatcher().Dispatch(fn)
}

// MainThreadDispatchSync dispatches fn synchronously onto the default main-thread dispatcher.
func MainThreadDispatchSync(fn func()) {
	DefaultDispatcher().DispatchSync(fn)
}
