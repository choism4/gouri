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

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// fakeClipboardTools puts scripts named after the clipboard tools on a PATH
// of their own. Each appends "<name> <args>" to the log and runs body.
func fakeClipboardTools(t *testing.T, tools map[string]string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	quotedLog := shQuote(logPath)
	for name, body := range tools {
		script := "#!/bin/sh\necho \"" + name + " $*\" >> " + quotedLog + "\nwhile read -r _; do :; done\n" + body + "\n"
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

type fakeX11Watcher struct {
	ready     chan uintptr
	nextFile  string
	noOwnerCh chan bool
	closed    bool
}

func (w *fakeX11Watcher) wait(ctx context.Context, noOwner bool) error {
	if w.noOwnerCh != nil {
		w.noOwnerCh <- noOwner
	}
	if w.nextFile != "" {
		// Simulate the X server reporting the new owner only once the
		// background xclip child finishes committing the selection (.next moved).
		tick := time.NewTicker(2 * time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := os.Stat(w.nextFile); os.IsNotExist(err) {
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
			}
		}
	}
	for {
		select {
		case owner := <-w.ready:
			if owner != 0 || noOwner {
				return nil
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (w *fakeX11Watcher) close() { w.closed = true }

// TestLinuxClipboardLateXclipOwner proves that when xclip forks and exits before
// its child owns the X selection, WriteText/WriteSecret/Clear wait for the X
// server notification instead of returning early (where an immediate ReadText
// would observe stale text or empty clipboard), bound the wait with an error
// without leaking secrets, leave Wayland untouched, and accept owner==0 for
// empty writes (xsel behavior).
func TestLinuxClipboardLateXclipOwner(t *testing.T) {
	saveWatch := watchX11ClipboardFn
	t.Cleanup(func() { watchX11ClipboardFn = saveWatch })

	t.Run("late owner on WriteSecret and Clear", func(t *testing.T) {
		catBin, err := exec.LookPath("cat")
		if err != nil {
			t.Skip("cat not installed")
		}
		sleepBin, err := exec.LookPath("sleep")
		if err != nil {
			t.Skip("sleep not installed")
		}
		mvBin, err := exec.LookPath("mv")
		if err != nil {
			t.Skip("mv not installed")
		}

		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("DISPLAY", noDisplay)
		dir := t.TempDir()
		store := filepath.Join(dir, "clip.txt")
		nextFile := store + ".next"
		// Fake xclip: on -o reads store; on write stages stdin synchronously in
		// .next and exits 0 while a background subshell commits it 80ms later.
		xclipScript := "#!/bin/sh\n" +
			"if [ \"$3\" = \"-o\" ]; then\n" +
			"  if [ -f " + shQuote(store) + " ]; then " + shQuote(catBin) + " " + shQuote(store) + "; fi\n" +
			"  exit 0\n" +
			"fi\n" +
			shQuote(catBin) + " > " + shQuote(nextFile) + "\n" +
			"(" + shQuote(sleepBin) + " 0.08; " + shQuote(mvBin) + " " + shQuote(nextFile) + " " + shQuote(store) + ") </dev/null >/dev/null 2>&1 &\n" +
			"exit 0\n"
		if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte(xclipScript), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)

		var active *fakeX11Watcher
		watchX11ClipboardFn = func() (x11Watcher, error) {
			active = &fakeX11Watcher{nextFile: nextFile}
			return active, nil
		}

		b := &linuxClipboardBackend{}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := b.WriteSecret(ctx, "secret probe"); err != nil {
			t.Fatalf("WriteSecret: %v", err)
		}
		if _, err := os.Stat(nextFile); !os.IsNotExist(err) {
			t.Fatalf("WriteSecret returned while %s still existed (err=%v)", nextFile, err)
		}
		if active == nil || !active.closed {
			t.Fatal("watcher was not closed after WriteSecret")
		}
		if got, err := b.ReadText(ctx); err != nil || got != "secret probe" {
			t.Fatalf("ReadText after WriteSecret = %q, %v", got, err)
		}

		// Clear writes "" via late xclip; without waiting ReadText sees "secret probe".
		if err := b.Clear(ctx); err != nil {
			t.Fatalf("Clear: %v", err)
		}
		if _, err := os.Stat(nextFile); !os.IsNotExist(err) {
			t.Fatalf("Clear returned while %s still existed (err=%v)", nextFile, err)
		}
		if got, err := b.ReadText(ctx); err != nil || got != "" {
			t.Fatalf("ReadText after Clear = %q, %v, want empty", got, err)
		}
	})

	t.Run("owner never arrives returns error without secret", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("DISPLAY", noDisplay)
		fakeClipboardTools(t, map[string]string{"xclip": "exit 0"})
		var active *fakeX11Watcher
		watchX11ClipboardFn = func() (x11Watcher, error) {
			active = &fakeX11Watcher{ready: make(chan uintptr)}
			return active, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
		defer cancel()
		const secret = "top-secret-never-log-me"
		err := (&linuxClipboardBackend{}).WriteSecret(ctx, secret)
		if err == nil {
			t.Fatal("expected timeout error when selection owner never updates")
		}
		if !strings.Contains(err.Error(), "ERR_INTERNAL") {
			t.Fatalf("err = %v, want ERR_INTERNAL", err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret text: %v", err)
		}
		if active == nil || !active.closed {
			t.Fatal("watcher was not closed on timeout")
		}
	})

	t.Run("empty write accepts owner==0", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("DISPLAY", noDisplay)
		fakeClipboardTools(t, map[string]string{"xsel": "exit 0"})
		seenNoOwner := make(chan bool, 1)
		watchX11ClipboardFn = func() (x11Watcher, error) {
			w := &fakeX11Watcher{ready: make(chan uintptr, 1), noOwnerCh: seenNoOwner}
			w.ready <- 0
			return w, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := (&linuxClipboardBackend{}).WriteText(ctx, ""); err != nil {
			t.Fatalf("WriteText empty: %v", err)
		}
		if got := <-seenNoOwner; !got {
			t.Fatal("expected noOwner=true for empty write")
		}
	})

	t.Run("wayland does not touch X11 watcher", func(t *testing.T) {
		t.Setenv("WAYLAND_DISPLAY", "wayland-0")
		t.Setenv("DISPLAY", "")
		fakeClipboardTools(t, map[string]string{"wl-copy": "exit 0"})
		called := false
		watchX11ClipboardFn = func() (x11Watcher, error) {
			called = true
			return nil, nil
		}
		if err := (&linuxClipboardBackend{}).WriteText(context.Background(), "hi"); err != nil {
			t.Fatalf("WriteText: %v", err)
		}
		if called {
			t.Fatal("Wayland write must not call watchX11Clipboard")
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
