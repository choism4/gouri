//go:build darwin && !ios

package objc

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

var (
	dispatchAsyncF func(queue uintptr, context uintptr, work uintptr)
	dispatchMainQ  uintptr

	dispatchOnce       sync.Once
	dispatchTrampoline uintptr

	dispatchMu     sync.Mutex
	dispatchNextID atomic.Uintptr
	dispatchFuncs  = make(map[uintptr]func())
)

func initDispatch(libSystem uintptr) error {
	var err error
	dispatchMainQ, err = purego.Dlsym(libSystem, "_dispatch_main_q")
	if err != nil {
		return fmt.Errorf("dlsym _dispatch_main_q: %w", err)
	}
	dispatchAsyncFn, err := purego.Dlsym(libSystem, "dispatch_async_f")
	if err != nil {
		return fmt.Errorf("dlsym dispatch_async_f: %w", err)
	}
	purego.RegisterFunc(&dispatchAsyncF, dispatchAsyncFn)

	dispatchOnce.Do(func() {
		dispatchTrampoline = purego.NewCallback(func(id uintptr) {
			dispatchMu.Lock()
			fn := dispatchFuncs[id]
			delete(dispatchFuncs, id)
			dispatchMu.Unlock()

			if fn != nil {
				AutoreleasePool(fn)
			}
		})
	})
	return nil
}

// IsMainThread reports whether the current OS thread is the macOS main thread
// via [NSThread isMainThread].
func IsMainThread() bool {
	_ = LoadFrameworks()
	nsThread := pureobjc.ID(pureobjc.GetClass("NSThread"))
	return sendBoolNoArgs(nsThread, Sel("isMainThread"))
}

// DispatchMainAsync schedules fn to execute asynchronously on the GCD main queue
// (_dispatch_main_q) inside an Objective-C autorelease pool.
func DispatchMainAsync(fn func()) {
	if fn == nil {
		return
	}
	if err := LoadFrameworks(); err != nil {
		panic(err)
	}
	id := dispatchNextID.Add(1)
	if id == 0 {
		id = dispatchNextID.Add(1)
	}
	dispatchMu.Lock()
	dispatchFuncs[id] = fn
	dispatchMu.Unlock()

	dispatchAsyncF(dispatchMainQ, id, dispatchTrampoline)
}

// DispatchMainSync executes fn on the macOS main thread inside an autorelease pool
// and waits for completion. If called from the main thread, fn runs inline without
// deadlocking. Any panic in fn is re-panicked in the calling goroutine.
func DispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	if IsMainThread() {
		AutoreleasePool(fn)
		return
	}

	done := make(chan struct{})
	var panicVal any

	DispatchMainAsync(func() {
		defer func() {
			panicVal = recover()
			close(done)
		}()
		fn()
	})

	<-done
	if panicVal != nil {
		panic(panicVal)
	}
}
