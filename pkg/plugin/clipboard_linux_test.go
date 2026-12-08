//go:build linux

package plugin

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
)

// TestLinuxClipboardWriteDoesNotWaitForSelectionOwner covers the X11/Wayland
// clipboard tools: xclip and wl-copy fork a child that keeps serving the
// selection after the command returns. Capturing their output through pipes
// made WriteText wait until another client took the clipboard over.
func TestLinuxClipboardWriteDoesNotWaitForSelectionOwner(t *testing.T) {
	guitest.Require(t)
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		t.Skip("no display: run under xvfb-run")
	}
	if _, err := exec.LookPath("xclip"); err != nil {
		if _, err := exec.LookPath("wl-copy"); err != nil {
			t.Skip("neither xclip nor wl-copy installed")
		}
	}
	b := newDefaultClipboardBackend()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	if err := b.WriteText(ctx, "gouri clipboard probe"); err != nil {
		t.Fatalf("WriteText: %v (after %s)", err, time.Since(start))
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("WriteText took %s; it waited for the selection-serving child", d)
	}
	got, err := b.ReadText(ctx)
	if err != nil {
		t.Fatalf("ReadText: %v", err)
	}
	if got != "gouri clipboard probe" {
		t.Fatalf("ReadText = %q, want the written text", got)
	}
}
