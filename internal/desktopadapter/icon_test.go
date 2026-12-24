package desktopadapter

import (
	"bytes"
	"testing"

	"github.com/choism4/gouri/internal/port/tauri/image"
)

func TestLoadDefaultWindowIcon(t *testing.T) {
	prev := defaultWindowIconFromResource
	t.Cleanup(func() { defaultWindowIconFromResource = prev })

	calls := 0
	wantRGBA := []byte{1, 2, 3, 255}
	defaultWindowIconFromResource = func() (image.Image, bool) {
		calls++
		return image.NewOwned(wantRGBA, 1, 1), true
	}

	if got := loadDefaultWindowIcon("darwin"); got != nil || calls != 0 {
		t.Fatalf("darwin: got=%v calls=%d, want nil and 0", got, calls)
	}
	if got := loadDefaultWindowIcon("linux"); got != nil || calls != 0 {
		t.Fatalf("linux: got=%v calls=%d, want nil and 0", got, calls)
	}

	got := loadDefaultWindowIcon("windows")
	if got == nil || calls != 1 {
		t.Fatalf("windows: got=%v calls=%d, want non-nil and 1", got, calls)
	}
	if got.Width != 1 || got.Height != 1 || !bytes.Equal(got.RGBA, wantRGBA) {
		t.Fatalf("windows icon mismatch: %+v", got)
	}

	defaultWindowIconFromResource = func() (image.Image, bool) {
		calls++
		return image.Image{}, false
	}
	if got := loadDefaultWindowIcon("windows"); got != nil || calls != 2 {
		t.Fatalf("windows missing resource: got=%v calls=%d, want nil and 2", got, calls)
	}
}
