package desktopadapter

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestPortOwner(t *testing.T) {
	var o owner
	fail := errors.New("failed setup")
	if v, err := construct(&o, func() (int, error) { return 9, fail }); v != 0 || !errors.Is(err, fail) {
		t.Fatal(v, err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("missing panic")
			}
		}()
		_, _ = construct(&o, func() (int, error) { panic("setup") })
	}()
	var builds, success atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			v, err := construct(&o, func() (int, error) {
				builds.Add(1)
				if _, e := construct(&o, func() (int, error) { return 2, nil }); !errors.Is(e, ErrOwnerExists) {
					t.Error("reentry", e)
				}
				return 1, nil
			})
			if err == nil && v == 1 {
				success.Add(1)
			} else if !errors.Is(err, ErrOwnerExists) || v != 0 {
				t.Error(v, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if builds.Load() != 1 || success.Load() != 1 {
		t.Fatal(builds.Load(), success.Load())
	}
	if _, err := construct(&o, func() (int, error) { return 1, nil }); !errors.Is(err, ErrOwnerExists) {
		t.Fatal(err)
	}
}
