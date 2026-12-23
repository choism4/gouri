//go:build darwin && !ios

package objc

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	pureobjc "github.com/ebitengine/purego/objc"
)

var pthreadSelf func() uintptr

func currentThread(t *testing.T) uintptr {
	t.Helper()
	if pthreadSelf == nil {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			t.Fatalf("dlopen libSystem: %v", err)
		}
		purego.RegisterLibFunc(&pthreadSelf, lib, "pthread_self")
	}
	return pthreadSelf()
}

// An autorelease pool must be popped on the thread that pushed it. Goroutines
// that block or get preempted inside AutoreleasePool used to resume on another
// OS thread, popping a foreign pool token (intermittent SIGSEGV seen in
// TestExtractPasteboardFilePaths on CI).
func TestAutoreleasePoolStaysOnPushingThread(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks() error: %v", err)
	}
	stop := make(chan struct{})
	var busy sync.WaitGroup
	for i := 0; i < runtime.GOMAXPROCS(0)*2; i++ {
		busy.Add(1)
		go func() {
			defer busy.Done()
			for {
				select {
				case <-stop:
					return
				default:
					runtime.Gosched()
				}
			}
		}()
	}
	defer func() { close(stop); busy.Wait() }()

	var moved atomic.Int32
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				AutoreleasePool(func() {
					before := currentThread(t)
					for j := 0; j < 5; j++ {
						_ = NSString("pool-thread-check")
						time.Sleep(time.Millisecond)
						runtime.Gosched()
					}
					if currentThread(t) != before {
						moved.Add(1)
					}
				})
			}
		}()
	}
	wg.Wait()
	if n := moved.Load(); n != 0 {
		t.Fatalf("AutoreleasePool body moved to another OS thread %d times", n)
	}
}

// Stress version of the CI crash: many goroutines autorelease Foundation
// objects in their own pools while blocking inside them.
func TestAutoreleasePoolConcurrentStress(t *testing.T) {
	if err := LoadFrameworks(); err != nil {
		t.Fatalf("LoadFrameworks() error: %v", err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				AutoreleasePool(func() {
					urls := make([]pureobjc.ID, 0, 4)
					for k := 0; k < 4; k++ {
						urls = append(urls, pureobjc.ID(Class("NSURL")).Send(Sel("fileURLWithPath:"), NSString("/tmp/gouri-pool-stress")))
						runtime.Gosched()
					}
					arr := NSArray(urls...)
					time.Sleep(100 * time.Microsecond)
					if SendUintptr(arr, Sel("count")) != 4 {
						t.Errorf("array lost objects")
					}
				})
			}
		}()
	}
	wg.Wait()
}
