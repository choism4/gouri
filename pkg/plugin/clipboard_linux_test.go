//go:build linux

package plugin

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// writeSecret writes the text (with wl-copy's --sensitive hint on Wayland)
// and clear empties the clipboard.
func TestLinuxClipboardWriteSecretAndClear(t *testing.T) {
	guitest.Require(t)
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" && strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
		t.Skip("no display: run under xvfb-run")
	}
	b := newDefaultClipboardBackend().(*linuxClipboardBackend)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.WriteSecret(ctx, "secret probe"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	if got, err := b.ReadText(ctx); err != nil || got != "secret probe" {
		t.Fatalf("ReadText after WriteSecret = %q, %v", got, err)
	}
	if err := b.Clear(ctx); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got, _ := b.ReadText(ctx); got != "" {
		t.Fatalf("ReadText after Clear = %q, want nothing", got)
	}
}

// The writers fork, and the command ends before the X server knows the new
// owner. A read right after the write must not get what was there before.
func TestLinuxClipboardReadsWhatItJustWrote(t *testing.T) {
	guitest.Require(t)
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" {
		t.Skip("no X display: run under xvfb-run")
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	b := &linuxClipboardBackend{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const rounds = 200
	wrong := 0
	for i := range rounds {
		for _, text := range []string{"", fmt.Sprintf("text %d", i), fmt.Sprintf("next %d", i)} {
			if err := b.WriteText(ctx, text); err != nil {
				t.Fatalf("round %d: WriteText(%q): %v", i, text, err)
			}
			got, err := b.ReadText(ctx)
			if err != nil {
				t.Fatalf("round %d: ReadText: %v", i, err)
			}
			if got != text {
				if wrong++; wrong <= 3 {
					t.Errorf("round %d: wrote %q, read %q", i, text, got)
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d of %d reads did not get the text just written", wrong, 3*rounds)
	}
}

// noDisplay is a session without a server, so that no real clipboard is asked
// about what the fake tools write.
const noDisplay = ":4711"

// fakeClipboardTools puts scripts named after the clipboard tools on a PATH
// of their own. Each appends "<name> <args>" to the log and runs body.
func fakeClipboardTools(t *testing.T, tools map[string]string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	for name, body := range tools {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> " + logPath + "\nwhile read -r _; do :; done\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return logPath
}

func fakeCalls(t *testing.T, logPath string) []string {
	t.Helper()
	b, _ := os.ReadFile(logPath)
	return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "_"))
}

func TestLinuxClipboardToolsFollowSession(t *testing.T) {
	names := func() string {
		var out []string
		for _, tool := range linuxClipboardTools() {
			out = append(out, tool.writeCmd)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct{ wayland, display, want string }{
		{"wayland-0", "", "wl-copy"},
		{"wayland-0", ":0", "wl-copy,xclip,xsel"}, // XWayland
		{"", ":0", "xclip,xsel"},                  // X11: wl-copy cannot connect
		{"", "", "wl-copy,xclip,xsel"},
	} {
		t.Setenv("WAYLAND_DISPLAY", c.wayland)
		t.Setenv("DISPLAY", c.display)
		if got := names(); got != c.want {
			t.Errorf("WAYLAND_DISPLAY=%q DISPLAY=%q: tools %s, want %s", c.wayland, c.display, got, c.want)
		}
	}
}

// An X11 session with xclip and wl-clipboard installed but no xsel: clear
// must not pick wl-copy, which cannot connect there.
func TestLinuxClipboardClearOnX11WithoutXsel(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", noDisplay)
	log := fakeClipboardTools(t, map[string]string{
		"xclip":   "exit 0",
		"wl-copy": "echo 'Failed to connect to a Wayland server' >&2; exit 1",
	})
	b := &linuxClipboardBackend{}
	if err := b.Clear(context.Background()); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got := fakeCalls(t, log); strings.Join(got, ",") != "xclip_-selection_clipboard" {
		t.Fatalf("calls = %v, want xclip writing empty text only", got)
	}
}

// Every installed tool of the session is tried before clear gives up.
func TestLinuxClipboardClearFallsBackAcrossTools(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", noDisplay)
	log := fakeClipboardTools(t, map[string]string{
		"xsel":  "exit 1",
		"xclip": "exit 0",
	})
	if err := (&linuxClipboardBackend{}).Clear(context.Background()); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got := strings.Join(fakeCalls(t, log), ","); got != "xsel_--clipboard_--clear,xclip_-selection_clipboard" {
		t.Fatalf("calls = %s", got)
	}
}

func TestLinuxClipboardWriteSecretHintAndDegradation(t *testing.T) {
	ctx := context.Background()
	t.Run("wl-copy 2.3.0+ offers the hint", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "wayland-0")
		t.Setenv("DISPLAY", "")
		log := fakeClipboardTools(t, map[string]string{"wl-copy": "exit 0"})
		if err := (&linuxClipboardBackend{}).WriteSecret(ctx, "s"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(fakeCalls(t, log), ","); got != "wl-copy_--sensitive" {
			t.Fatalf("calls = %s", got)
		}
	})
	t.Run("older wl-copy writes plain text", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "wayland-0")
		t.Setenv("DISPLAY", "")
		log := fakeClipboardTools(t, map[string]string{"wl-copy": `case "$*" in *--sensitive*) echo "wl-copy: unrecognized option '--sensitive'" >&2; exit 1;; esac; exit 0`})
		if err := (&linuxClipboardBackend{}).WriteSecret(ctx, "s"); err != nil {
			t.Fatalf("WriteSecret failed where plain text can be written: %v", err)
		}
		if got := strings.Join(fakeCalls(t, log), ","); got != "wl-copy_--sensitive,wl-copy" {
			t.Fatalf("calls = %s", got)
		}
	})
	t.Run("X11 writes plain text", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("DISPLAY", noDisplay)
		log := fakeClipboardTools(t, map[string]string{"xclip": "exit 0", "wl-copy": "exit 1"})
		if err := (&linuxClipboardBackend{}).WriteSecret(ctx, "s"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(fakeCalls(t, log), ","); got != "xclip_-selection_clipboard" {
			t.Fatalf("calls = %s", got)
		}
	})
	t.Run("no tool", func(t *testing.T) {
		fakeClipboardTools(t, nil)
		if err := (&linuxClipboardBackend{}).WriteSecret(ctx, "s"); err == nil || !strings.Contains(err.Error(), "ERR_UNSUPPORTED") {
			t.Fatalf("err = %v", err)
		}
	})
}

// The reviewer's setup on a real X server: xclip and wl-clipboard
// installed, no xsel, no Wayland session.
func TestLinuxClipboardRealX11WithoutXsel(t *testing.T) {
	guitest.Require(t)
	if strings.TrimSpace(os.Getenv("DISPLAY")) == "" {
		t.Skip("no X display: run under xvfb-run")
	}
	xclip, err := exec.LookPath("xclip")
	if err != nil {
		t.Skip("xclip not installed")
	}
	dir := t.TempDir()
	links := map[string]string{"xclip": xclip}
	if wl, err := exec.LookPath("wl-copy"); err == nil {
		links["wl-copy"] = wl
		if wp, err := exec.LookPath("wl-paste"); err == nil {
			links["wl-paste"] = wp
		}
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	b := &linuxClipboardBackend{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.WriteSecret(ctx, "secret probe"); err != nil {
		t.Fatalf("WriteSecret: %v", err)
	}
	if got, err := b.ReadText(ctx); err != nil || got != "secret probe" {
		t.Fatalf("ReadText after WriteSecret = %q, %v", got, err)
	}
	if err := b.Clear(ctx); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if got, _ := b.ReadText(ctx); got != "" {
		t.Fatalf("ReadText after Clear = %q, want nothing", got)
	}
}
