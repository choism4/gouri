//go:build !android

package desktopadapter

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri"
)

type gtkWindowReference struct{ releases int }

func (r *gtkWindowReference) Get() uintptr {
	if r.releases != 0 {
		panic("read after release")
	}
	return 17
}
func (r *gtkWindowReference) Release() { r.releases++ }

func TestGTKAddressBorrowsTemporaryReference(t *testing.T) {
	ref := &gtkWindowReference{}
	if p, err := gtkAddress(ref, nil); err != nil || p != 17 || ref.releases != 1 {
		t.Fatalf("address %d, releases %d, err %v", p, ref.releases, err)
	}
	ref = &gtkWindowReference{}
	closed := errors.New("closed")
	if p, err := gtkAddress(ref, closed); err != closed || p != 0 || ref.releases != 1 {
		t.Fatalf("address %d, releases %d, err %v", p, ref.releases, err)
	}
	if p, err := gtkAddress(uintptr(21), nil); err != nil || p != 21 {
		t.Fatal(p, err)
	}
	if p, err := gtkAddress(nil, nil); err == nil || p != 0 {
		t.Fatal(p, err)
	}
}

func TestWebkitWebviewBorrow(t *testing.T) {
	type webkit uintptr
	if got := platformWebview(tauri.PlatformWebview{Inner: webkit(47)}); got != (PlatformWebview{Inner: 47}) {
		t.Fatal(got)
	}
}
