//go:build (darwin && !ios) || windows || (linux && !android)

package runtime

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/image"
	"github.com/choism4/gouri/internal/port/tauri/resources"
)

func TestNativeImageResource(t *testing.T) {
	table := &ResourceTable{resources.NewTable()}
	pixels := []byte{1, 2, 3, 4}
	id, err := image.NewCmd(table.table, pixels, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	old, err := GetResource[*Image](table, id)
	if err != nil || old.Width() != 1 || old.Height() != 1 || !bytes.Equal(old.RGBA(), pixels) {
		t.Fatal(old, err)
	}
	old.RGBA()[0] = 42
	if pixels[0] != 1 {
		t.Fatal("returned writable pixels")
	}
	next := NewImage([]byte{7, 6, 5, 4, 3, 2, 1, 0}, 2, 1)
	if err := table.Replace(id, next); err != nil {
		t.Fatal(err)
	}
	if rgba, err := image.RGBACmd(table.table, id); err != nil || !bytes.Equal(rgba, next.RGBA()) {
		t.Fatal(rgba, err)
	}
	if size, err := image.SizeCmd(table.table, id); err != nil || size.Width != 2 || size.Height != 1 {
		t.Fatal(size, err)
	}
	if _, err := TakeResource[*ticketResource](table, id); err == nil || !table.Has(id) {
		t.Fatal("mistyped take removed an image")
	}
	if taken, err := TakeResource[*Image](table, id); err != nil || !bytes.Equal(taken.RGBA(), next.RGBA()) {
		t.Fatal(taken, err)
	}
	if _, err := image.SizeCmd(table.table, id); err == nil || table.Has(id) {
		t.Fatal("stale ID")
	}
	if !bytes.Equal(old.RGBA(), pixels) {
		t.Fatal("old handle changed on replace")
	}
	fromGo := NewImage(pixels, 1, 1)
	pixels[0] = 0
	id = table.Add(fromGo)
	if rows := table.Names(); len(rows) != 1 || rows[0].Name != "tauri::image::Image" {
		t.Fatal(rows)
	}
	if rgba, err := image.RGBACmd(table.table, id); err != nil || rgba[0] != 1 {
		t.Fatal(rgba, err)
	}
	if err := table.Close(id); err != nil {
		t.Fatal(err)
	}
	var bad *BadResourceIDError
	if _, err := GetResource[*Image](table, id); !errors.As(err, &bad) || bad.ID != id {
		t.Fatal(err)
	}
}

func TestNativeImageConcurrentTake(t *testing.T) {
	table := &ResourceTable{resources.NewTable()}
	v := NewImage([]byte{1, 2, 3, 4}, 1, 1)
	id := table.Add(v)
	_, entry, err := lookupResource[*Image](table, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := table.Replace(id, v); err != nil {
		t.Fatal(err)
	}
	if resources.SwapIf(table.table, id, entry, nil) {
		t.Fatal("took a later registration of the same image")
	}
	var group sync.WaitGroup
	winners := make(chan bool, 12)
	for range 12 {
		group.Go(func() {
			if _, err := TakeResource[*Image](table, id); err == nil {
				winners <- true
			}
		})
	}
	group.Wait()
	if len(winners) != 1 {
		t.Fatal("owners", len(winners))
	}
}

func TestImageMissingManager(t *testing.T) {
	if DefaultWindowIcon(nil) != nil {
		t.Fatal("icon without owner")
	}
	if _, err := ImageFromBytes(nil, nil); err == nil {
		t.Fatal("decoder without owner")
	}
	if _, err := ImageFromPath("main", "missing.png"); err == nil {
		t.Fatal("decoder with bare label")
	}
}
