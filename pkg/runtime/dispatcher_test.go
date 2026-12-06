package runtime_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gouriruntime "github.com/choism4/gouri/pkg/runtime"
)

func TestMainThreadDispatcherFIFO(t *testing.T) {
	d := gouriruntime.NewMainThreadDispatcher(nil)
	defer d.Close()

	const n = 50
	got := make([]int, 0, n)
	for i := range n {
		idx := i
		d.Dispatch(func() {
			got = append(got, idx)
		})
	}

	if d.Pending() != n {
		t.Fatalf("Pending() = %d, want %d", d.Pending(), n)
	}

	ran := d.Drain()
	if ran != n {
		t.Fatalf("Drain() = %d, want %d", ran, n)
	}
	if len(got) != n {
		t.Fatalf("len(got) = %d, want %d", len(got), n)
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("FIFO violation at index %d: got %d, want %d", i, v, i)
		}
	}
}

func TestMainThreadDispatcherConcurrency(t *testing.T) {
	d := gouriruntime.NewMainThreadDispatcher(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	loopDone := make(chan error, 1)
	go func() {
		loopDone <- d.Run(ctx)
	}()

	const workers = 16
	const perWorker = 50
	var count atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)

	for range workers {
		go func() {
			defer wg.Done()
			for range perWorker {
				d.Dispatch(func() {
					count.Add(1)
				})
			}
		}()
	}
	wg.Wait()

	// Barrier via DispatchSync guarantees all earlier async dispatches have run.
	d.DispatchSync(func() {})

	if got, want := count.Load(), int64(workers*perWorker); got != want {
		t.Fatalf("executed count = %d, want %d", got, want)
	}

	d.Close()
	select {
	case err := <-loopDone:
		if err != nil {
			t.Fatalf("Run() returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not exit after Close()")
	}
}

func TestMainThreadDispatcherSyncAndWakeup(t *testing.T) {
	var wakeups atomic.Int32
	var d *gouriruntime.MainThreadDispatcher

	trigger := make(chan struct{}, 8)
	d = gouriruntime.NewMainThreadDispatcher(func() {
		wakeups.Add(1)
		select {
		case trigger <- struct{}{}:
		default:
		}
	})
	defer d.Close()

	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-trigger:
				d.Drain()
			case <-stop:
				return
			}
		}
	}()

	result := 0
	d.DispatchSync(func() {
		result = 42
	})

	if result != 42 {
		t.Fatalf("DispatchSync result = %d, want 42", result)
	}
	if wakeups.Load() == 0 {
		t.Fatal("expected wakeup callback to be invoked at least once")
	}
}

func TestMainThreadDispatcherReentrantDispatch(t *testing.T) {
	d := gouriruntime.NewMainThreadDispatcher(nil)
	defer d.Close()

	order := make([]string, 0, 2)
	d.Dispatch(func() {
		order = append(order, "first")
		d.Dispatch(func() {
			order = append(order, "second")
		})
	})

	if n := d.Drain(); n != 1 {
		t.Fatalf("first Drain() = %d, want 1", n)
	}
	if n := d.Drain(); n != 1 {
		t.Fatalf("second Drain() = %d, want 1", n)
	}
	if len(order) != 2 || order[0] != "first" || order[1] != "second" {
		t.Fatalf("unexpected execution order: %v", order)
	}
}

func TestMainThreadDispatcherClosedDoesNotBlock(t *testing.T) {
	d := gouriruntime.NewMainThreadDispatcher(nil)
	d.Close()

	called := false
	d.Dispatch(func() { called = true })
	d.DispatchSync(func() { called = true })

	if called {
		t.Fatal("expected callbacks not to run on closed dispatcher")
	}
}

func TestDefaultDispatcherHelpers(t *testing.T) {
	orig := gouriruntime.DefaultDispatcher()
	custom := gouriruntime.NewMainThreadDispatcher(nil)
	gouriruntime.SetDefaultDispatcher(custom)
	t.Cleanup(func() {
		custom.Close()
		gouriruntime.SetDefaultDispatcher(orig)
	})

	var ran atomic.Bool
	gouriruntime.MainThreadDispatch(func() {
		ran.Store(true)
	})
	custom.Drain()
	if !ran.Load() {
		t.Fatal("expected MainThreadDispatch to enqueue onto default dispatcher")
	}
}
