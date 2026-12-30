package tauricmd

import (
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestAsyncLockRegistrations(t *testing.T) {
	sm := tauri.NewStateManager()
	if !tauri.SetState(sm, Mutex[int]{Value: 1}) ||
		!tauri.SetState(sm, AsyncMutex[int]{Value: 2}) ||
		!tauri.SetState(sm, RwLock[int]{Value: 3}) ||
		!tauri.SetState(sm, AsyncRwLock[int]{Value: 4}) ||
		tauri.SetState(sm, AsyncMutex[int]{Value: 55}) {
		t.Fatal("distinct lock types should coexist and each register once")
	}
	var workers sync.WaitGroup
	for i := 0; i < 48; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			a := tauri.GetState[AsyncMutex[int]](sm).Inner()
			a.Lock()
			a.Value++
			a.Unlock()
			b := tauri.GetState[AsyncRwLock[int]](sm).Inner()
			b.Lock()
			b.Value++
			b.Unlock()
			b.RLock()
			if b.Value < 5 {
				t.Error("read before write")
			}
			b.RUnlock()
		}()
	}
	workers.Wait()
	if tauri.GetState[Mutex[int]](sm).Inner().Value != 1 || tauri.GetState[AsyncMutex[int]](sm).Inner().Value != 50 ||
		tauri.GetState[RwLock[int]](sm).Inner().Value != 3 || tauri.GetState[AsyncRwLock[int]](sm).Inner().Value != 52 {
		t.Fatal("a counter lost updates or shared storage with another type")
	}
}
