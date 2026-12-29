package tauricmd

import (
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

func TestArcStateIdentity(t *testing.T) {
	type Counter = Mutex[int32]
	sm := tauri.NewStateManager()
	shared := NewArc(Counter{Value: 1})
	if !tauri.SetState(sm, shared) || !tauri.SetState(sm, Counter{Value: 9}) || tauri.SetState(sm, shared.Clone()) {
		t.Fatal("Arc and its contents require separate registrations")
	}
	state, ok := tauri.TryGetState[Arc[Counter]](sm)
	if !ok || shared.AsRef() != state.Inner().AsRef() {
		t.Fatal("command received a copy of the shared counter")
	}
	held := state.Clone().Inner().Clone()
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func(handle Arc[Counter]) {
			defer workers.Done()
			cell := handle.AsRef()
			cell.Lock()
			defer cell.Unlock()
			cell.Value++
		}(held.Clone())
	}
	prev, ok := tauri.UnmanageState[Arc[Counter]](sm)
	if !ok || prev.AsRef() != held.AsRef() || !tauri.SetState(sm, NewArc(Counter{Value: 42})) {
		t.Fatal("registration replacement changed a live reference")
	}
	workers.Wait()
	other, _ := tauri.TryGetState[Arc[Counter]](sm)
	plain, _ := tauri.TryGetState[Counter](sm)
	if other.Inner().AsRef().Value != 42 || plain.Inner().Value != 9 || shared.AsRef().Value != 17 {
		t.Fatal("handles must keep sharing only their own cell")
	}
}

func TestArcFromAlreadyUsedLock(t *testing.T) {
	source := &RwLock[string]{Value: "document"}
	source.Lock()
	shared := ArcFrom(source).Clone()
	source.Unlock()
	if shared.AsRef() != source {
		t.Fatal("lock was copied")
	}
	if (Arc[int]{}).AsRef() != nil {
		t.Fatal("zero handle unexpectedly points at a value")
	}
}
