//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/resources"
)

type ticketResource struct {
	closed, dropped atomic.Int32
	onClose         func()
}

func (t *ticketResource) ResourceName() string { return "ticket" }
func (t *ticketResource) Close() {
	t.closed.Add(1)
	if t.onClose != nil {
		t.onClose()
	}
}
func (t *ticketResource) DropResource() { t.dropped.Add(1) }

type otherResource struct{}

func (*otherResource) Close() {}

func TestResourceTableLifetime(t *testing.T) {
	if _, err := ResourcesFor(nil); err == nil {
		t.Fatal("accepted missing owner")
	}
	if _, err := ResourcesFor("main"); err == nil {
		t.Fatal("accepted a bare label")
	}
	table := &ResourceTable{resources.NewTable()}
	original := &ticketResource{}
	id := table.Add(original)
	if names := table.Names(); len(names) != 1 || names[0].ID != id || names[0].Name != "ticket" {
		t.Fatal(names)
	}
	if got, err := GetResource[*ticketResource](table, id); err != nil || got != original {
		t.Fatal("wrong resource")
	}
	var bad *BadResourceIDError
	if _, err := TakeResource[*otherResource](table, id); !errors.As(err, &bad) || bad.ID != id || !table.Has(id) {
		t.Fatal("type mismatch removed the entry")
	}
	next := &ticketResource{}
	if err := table.Replace(id, next); err != nil {
		t.Fatal(err)
	}
	if got, err := TakeResource[*ticketResource](table, id); err != nil || got != next || table.Has(id) {
		t.Fatal("wrong replacement")
	}
	if original.closed.Load() != 0 || next.closed.Load() != 0 {
		t.Fatal("replace or take called close")
	}
	if err := table.Close(id); !errors.As(err, &bad) || bad.ID != id {
		t.Fatal("missing ID")
	}
	if err := table.Replace(id, next); !errors.As(err, &bad) {
		t.Fatal("replaced missing ID")
	}
	var added ResourceID
	original.onClose = func() {
		if table.Has(id) {
			t.Error("the ID is still live inside Close")
		}
		added = table.Add(next)
	}
	id = table.Add(original)
	if err := table.Close(id); err != nil || !table.Has(added) {
		t.Fatal("reentrant close failed")
	}
	table.table.CloseAll()
	if original.closed.Load() != 1 || original.dropped.Load() != 0 || next.dropped.Load() != 1 || next.closed.Load() != 0 {
		t.Fatal("explicit close and owner teardown were confused")
	}
	if _, err := GetResource[*ticketResource](table, added); !errors.As(err, &bad) {
		t.Fatal("used a released ID")
	}
}

func TestResourceCloseRaces(t *testing.T) {
	for range 30 {
		table := &ResourceTable{resources.NewTable()}
		obj := &ticketResource{}
		id := table.Add(obj)
		var taken atomic.Int32
		var group sync.WaitGroup
		start := make(chan struct{})
		for i := range 12 {
			group.Go(func() {
				<-start
				switch i % 4 {
				case 0:
					_ = table.Close(id)
				case 1:
					if v, err := TakeResource[*ticketResource](table, id); err == nil {
						if v != obj {
							t.Error("wrong ticket")
						}
						taken.Add(1)
					}
				case 2:
					table.table.CloseAll()
				case 3:
					_, _ = GetResource[*ticketResource](table, id)
				}
			})
		}
		close(start)
		group.Wait()
		if table.Has(id) || taken.Load()+obj.closed.Load()+obj.dropped.Load() != 1 {
			t.Fatal("resource ownership was lost or released twice")
		}
	}
}
