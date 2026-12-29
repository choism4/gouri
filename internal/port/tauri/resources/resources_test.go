// Copyright 2019-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package resources

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

type resA struct {
	name   string
	closed atomic.Int32
}

func (r *resA) ResourceName() string { return r.name }
func (r *resA) Close()               { r.closed.Add(1) }

type resB struct{ val int }

func (r *resB) ResourceName() string { return "" }
func (r *resB) Close()               {}

func TestSwapIfResourceIdentity(t *testing.T) {
	tbl := NewTable()
	old := &resA{name: "first"}
	next := &resA{name: "second"}
	rid := tbl.Add(old)
	if !SwapIf(tbl, rid, old, next) || SwapIf(tbl, rid, old, nil) || SwapIf(tbl, rid, &resB{}, nil) {
		t.Fatal("a stale handle changed the table")
	}
	if current, err := Get[*resA](tbl, rid); err != nil || current != next {
		t.Fatal(current, err)
	}
	if !SwapIf(tbl, rid, next, nil) || tbl.Has(rid) || SwapIf(tbl, rid, next, old) {
		t.Fatal("a removed id was reused")
	}
	if old.closed.Load() != 0 || next.closed.Load() != 0 {
		t.Fatal("replacement must transfer ownership")
	}
	old.Close()
	next.Close()
}

func TestResourceTableSemanticsAndErrors(t *testing.T) {
	tbl := NewTable()
	a := &resA{name: "alpha"}
	rid := tbl.Add(a)
	if !tbl.Has(rid) {
		t.Fatalf("Has(%d) = false", rid)
	}
	// Wrong type Get and Take fail with exact error text and do NOT remove entry.
	if _, err := Get[*resB](tbl, rid); err == nil || err.Error() != fmt.Sprintf("The resource id %d is invalid.", rid) {
		t.Fatalf("wrong type Get err = %v", err)
	}
	if _, err := Take[*resB](tbl, rid); err == nil || err.Error() != fmt.Sprintf("The resource id %d is invalid.", rid) {
		t.Fatalf("wrong type Take err = %v", err)
	}
	if !tbl.Has(rid) {
		t.Fatal("wrong type Take must not remove entry")
	}
	// Replace missing returns error (upstream panics).
	if err := tbl.Replace(rid+12345, &resB{}); err == nil {
		t.Fatal("expected error replacing missing rid")
	}
	// Replace existing works.
	a2 := &resA{name: "alpha2"}
	if err := tbl.Replace(rid, a2); err != nil {
		t.Fatal(err)
	}
	got, err := Get[*resA](tbl, rid)
	if err != nil || got != a2 {
		t.Fatalf("Get = (%v, %v)", got, err)
	}
	// Names snapshot uses default type name when ResourceName() == "".
	ridB := tbl.Add(&resB{val: 7})
	names := tbl.Names()
	if len(names) != 2 {
		t.Fatalf("Names len = %d", len(names))
	}
	foundB := false
	for _, n := range names {
		if n.ID == ridB && n.Name == "*resources.resB" {
			foundB = true
		}
	}
	if !foundB {
		t.Fatalf("expected default type name for resB in %+v", names)
	}
	// Take does NOT call Close().
	taken, err := Take[*resA](tbl, rid)
	if err != nil || taken != a2 || a2.closed.Load() != 0 || tbl.Has(rid) {
		t.Fatalf("Take = (%v, %v) closed=%d has=%v", taken, err, a2.closed.Load(), tbl.Has(rid))
	}
	// Close removes and calls Close() once.
	a3 := &resA{name: "alpha3"}
	rid3 := tbl.Add(a3)
	if err := tbl.Close(rid3); err != nil || a3.closed.Load() != 1 || tbl.Has(rid3) {
		t.Fatalf("Close err=%v closed=%d has=%v", err, a3.closed.Load(), tbl.Has(rid3))
	}
	if err := tbl.Close(rid3); err == nil || err.Error() != fmt.Sprintf("The resource id %d is invalid.", rid3) {
		t.Fatalf("double Close err = %v", err)
	}
	// CloseAll closes every resource; Clear drops without calling Close.
	x1, x2 := &resA{name: "x1"}, &resA{name: "x2"}
	tbl.Add(x1)
	tbl.Add(x2)
	tbl.CloseAll()
	if x1.closed.Load() != 1 || x2.closed.Load() != 1 {
		t.Fatalf("CloseAll counts = (%d, %d)", x1.closed.Load(), x2.closed.Load())
	}
	y := &resA{name: "y"}
	tbl.Add(y)
	tbl.Clear()
	if y.closed.Load() != 0 || len(tbl.Names()) != 0 {
		t.Fatalf("Clear closed=%d remaining=%d", y.closed.Load(), len(tbl.Names()))
	}
}

func TestPluginCloseSearchOrder(t *testing.T) {
	scopes := ScopeTables{
		App:     NewTable(),
		Window:  NewTable(),
		Webview: NewTable(),
	}
	ra, rw, rv := &resA{name: "app"}, &resA{name: "win"}, &resA{name: "web"}
	idA := scopes.App.Add(ra)
	idW := scopes.Window.Add(rw)
	idV := scopes.Webview.Add(rv)

	if err := Close(scopes, idV); err != nil || rv.closed.Load() != 1 {
		t.Fatalf("webview close failed: %v", err)
	}
	if err := Close(scopes, idW); err != nil || rw.closed.Load() != 1 {
		t.Fatalf("window close failed: %v", err)
	}
	if err := Close(scopes, idA); err != nil || ra.closed.Load() != 1 {
		t.Fatalf("app close failed: %v", err)
	}
	if err := Close(scopes, 999999); err == nil || err.Error() != "The resource id 999999 is invalid." {
		t.Fatalf("missing close err = %v", err)
	}
}

func TestResourceTableConcurrentUse(t *testing.T) {
	tbl := NewTable()
	var closed atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				r := &resA{name: "c"}
				rid := tbl.Add(r)
				if _, err := Get[*resA](tbl, rid); err == nil {
					if i%2 == 0 {
						if got, err := Take[*resA](tbl, rid); err == nil {
							got.Close()
							closed.Add(1)
						}
					} else {
						if err := tbl.Close(rid); err == nil {
							closed.Add(1)
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	tbl.CloseAll()
	if closed.Load() != 1600 {
		t.Fatalf("closed = %d, want 1600", closed.Load())
	}
	if len(tbl.Names()) != 0 {
		t.Fatalf("expected empty table, got %d", len(tbl.Names()))
	}
}

type closeFuncRes struct {
	name string
	fn   func()
}

func (r *closeFuncRes) ResourceName() string { return r.name }
func (r *closeFuncRes) Close()               { r.fn() }

func TestResourceTableNamesSortedCloseOutsideLockAndCloseAllPanic(t *testing.T) {
	tbl := NewTable()
	for i := 0; i < 20; i++ {
		tbl.Add(&resA{name: fmt.Sprintf("r%d", i)})
	}
	names := tbl.Names()
	for i := 1; i < len(names); i++ {
		if names[i].ID <= names[i-1].ID {
			t.Fatalf("Names not sorted ascending by ID at %d: %d <= %d", i, names[i].ID, names[i-1].ID)
		}
	}
	// GetAny & TakeAny
	firstID := names[0].ID
	if _, err := tbl.GetAny(firstID); err != nil {
		t.Fatalf("GetAny: %v", err)
	}
	if _, err := tbl.TakeAny(firstID); err != nil {
		t.Fatalf("TakeAny: %v", err)
	}
	if tbl.Has(firstID) {
		t.Fatal("TakeAny must remove resource")
	}

	// Close() must be invoked outside the table lock so it can re-enter tbl without deadlocking.
	var reentered atomic.Bool
	var ridReenter ResourceId
	ridReenter = tbl.Add(&closeFuncRes{name: "reenter", fn: func() {
		if !tbl.Has(ridReenter) {
			reentered.Store(true)
		}
	}})
	if err := tbl.Close(ridReenter); err != nil || !reentered.Load() {
		t.Fatalf("Close reentrancy failed: err=%v reentered=%v", err, reentered.Load())
	}

	// CloseAll() must close all remaining resources even when one panics, then re-panic.
	var closedCount atomic.Int32
	tbl2 := NewTable()
	tbl2.Add(&closeFuncRes{name: "ok1", fn: func() { closedCount.Add(1) }})
	tbl2.Add(&closeFuncRes{name: "boom", fn: func() { closedCount.Add(1); panic("boom") }})
	tbl2.Add(&closeFuncRes{name: "ok2", fn: func() { closedCount.Add(1) }})
	var panicked bool
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		tbl2.CloseAll()
	}()
	if !panicked || closedCount.Load() != 3 {
		t.Fatalf("CloseAll panic recovery: panicked=%v closedCount=%d, want true & 3", panicked, closedCount.Load())
	}
}
