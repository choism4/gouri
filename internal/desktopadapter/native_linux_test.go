//go:build !android

package desktopadapter

import (
	"errors"
	"testing"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauriruntime/runtimetest"
	"github.com/choism4/gouri/internal/port/tauriutils"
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

func TestTransientForRawWebviewWindow(t *testing.T) {
	guitest.Headless(t, "in-memory builder, without GTK")
	app, err := tauri.AdapterBuilderForTest(&runtimetest.Fake{}).Build(&tauri.Context{HostCreatesWindows: true})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	cfg := &tauriutils.WindowConfig{Label: "child", URL: tauriutils.DefaultWebviewUrl()}
	b := NewWebviewWindowBuilder(nil, "child", "index.html").TransientForRaw(0)
	got, err := b.start(app.Handle(), cfg)
	var e *tauri.Error
	if got != nil {
		got.Close()
	}
	if got != nil || !errors.As(err, &e) || e.Kind != tauri.ErrKindInvalidWindowHandle {
		t.Fatalf("missing handle: builder %v, err %v", got, err)
	}
	b = NewWebviewWindowBuilder(nil, "child", "index.html").TransientForRaw(15).TransientForRaw(16)
	got, err = b.start(app.Handle(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	got.Close()
}
