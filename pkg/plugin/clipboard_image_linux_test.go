//go:build linux

package plugin

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

// writeImage and readImage round-trip through the real X11/Wayland
// selection as image/png, and text on the clipboard is not an image.
func TestLinuxClipboardImageRoundTrip(t *testing.T) {
	guitest.Require(t)
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		t.Skip("no display: run under xvfb-run")
	}
	if _, err := exec.LookPath("xclip"); err != nil {
		if _, err := exec.LookPath("wl-copy"); err != nil {
			t.Skip("neither xclip nor wl-copy installed")
		}
	}
	b := newDefaultClipboardBackend().(*linuxClipboardBackend)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	want := &Image{RGBA: []byte{255, 0, 0, 255, 0, 255, 0, 128, 0, 0, 255, 0, 9, 8, 7, 6}, Width: 2, Height: 2}
	start := time.Now()
	if err := b.WriteImage(ctx, want); err != nil {
		t.Fatalf("WriteImage: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("WriteImage took %s; it waited for the selection-serving child", d)
	}
	got, err := b.ReadImage(ctx)
	if err != nil {
		t.Fatalf("ReadImage: %v", err)
	}
	if got.Width != 2 || got.Height != 2 || !bytes.Equal(got.RGBA, want.RGBA) {
		t.Fatalf("ReadImage = %dx%d %v, want %v", got.Width, got.Height, got.RGBA, want.RGBA)
	}

	if err := b.WriteText(ctx, "not an image"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ReadImage(ctx); err == nil || !strings.Contains(err.Error(), ClipboardContentNotAvailableMessage) {
		t.Fatalf("ReadImage of text = %v, want %q", err, ClipboardContentNotAvailableMessage)
	}
}
