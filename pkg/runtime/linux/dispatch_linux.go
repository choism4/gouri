//go:build linux && (!android || !gouri_port)

package linux

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/ebitengine/purego"
)

var (
	gtkInitMu      sync.Mutex
	gtkInitialized bool
	gtkMainTID     atomic.Int64
	gtkLoopRunning atomic.Bool

	idleTrampolineOnce sync.Once
	idleTrampoline     uintptr

	idleMu     sync.Mutex
	idleNextID atomic.Uintptr
	idleFuncs  = make(map[uintptr]func())
)

func init() {
	// Keep the main goroutine on the process main thread before any caller
	// code runs. GTK must be initialized and run on one thread, and
	// WebKitGTK's WTF records the thread of its first use as its main thread;
	// without the lock the scheduler can move the main goroutine between
	// CreateWindow (gtk_init) and Run (gtk_main).
	runtime.LockOSThread()
}

func ensureIdleTrampoline() uintptr {
	idleTrampolineOnce.Do(func() {
		idleTrampoline = purego.NewCallback(func(id uintptr) int32 {
			idleMu.Lock()
			fn := idleFuncs[id]
			delete(idleFuncs, id)
			idleMu.Unlock()

			if fn != nil {
				fn()
			}
			// G_SOURCE_REMOVE (FALSE) so GLib removes the one-shot idle callback.
			return 0
		})
	})
	return idleTrampoline
}

func currentTID() int64 {
	return int64(syscall.Gettid())
}

// IsMainThread reports whether the calling OS thread is the GTK main loop thread.
func IsMainThread() bool {
	mainTID := gtkMainTID.Load()
	if mainTID != 0 && currentTID() == mainTID {
		return true
	}
	if libsInst != nil && libsInst.gMainContextDefault != nil && libsInst.gMainContextIsOwner != nil {
		ctx := libsInst.gMainContextDefault()
		if ctx != 0 && libsInst.gMainContextIsOwner(ctx) != 0 {
			return true
		}
	}
	return false
}

// DispatchMainAsync schedules fn to execute asynchronously on the GTK main loop
// via g_idle_add.
func DispatchMainAsync(fn func()) {
	if fn == nil {
		return
	}
	l, err := loadNativeLibs()
	if err != nil {
		panic(err)
	}
	id := idleNextID.Add(1)
	if id == 0 {
		id = idleNextID.Add(1)
	}
	idleMu.Lock()
	idleFuncs[id] = fn
	idleMu.Unlock()

	l.gIdleAdd(ensureIdleTrampoline(), id)
}

// DispatchMainSync executes fn on the GTK main thread and blocks until it
// completes. If called from the GTK main thread or before gtk_main() has
// started, fn executes inline to avoid deadlocking.
func DispatchMainSync(fn func()) {
	if fn == nil {
		return
	}
	if IsMainThread() || !gtkLoopRunning.Load() {
		fn()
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
