//go:build linux && !android

package arboard

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/port/x11rb"
)

// start runs a display server that only the test has, so the clipboard of the person stays as it is.
func start(t *testing.T, name string, args, env []string) *exec.Cmd {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skip(err)
	}
	cmd := exec.Command(path, args...)
	cmd.Env = append(os.Environ(), env...)
	return cmd
}

func run(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}

func startX(t *testing.T) {
	t.Helper()
	cmd := start(t, "Xvfb", []string{"-displayfd", "3", "-screen", "0", "64x64x24", "-nolisten", "tcp"}, nil)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cmd.ExtraFiles = []*os.File{w}
	run(t, cmd)
	_ = w.Close()
	_ = r.SetReadDeadline(time.Now().Add(20 * time.Second))
	var number [16]byte
	n, err := r.Read(number[:])
	if err != nil {
		t.Fatal("Xvfb: ", err)
	}
	t.Setenv("DISPLAY", ":"+strings.TrimSpace(string(number[:n])))
	t.Setenv("WAYLAND_DISPLAY", "") // Restores it after the test.
	_ = os.Unsetenv("WAYLAND_DISPLAY")
	// A server without clients begins anew. This one stays until the end.
	x, err := x11rb.Dial()
	if err != nil {
		t.Fatalf("display %q: %v", os.Getenv("DISPLAY"), err)
	}
	t.Cleanup(func() { _ = x.Close() })
}

func startWayland(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	cmd := start(t, "labwc", nil, []string{"XDG_RUNTIME_DIR=" + dir, "WLR_BACKENDS=headless", "WLR_RENDERER=pixman", "WLR_LIBINPUT_NO_DEVICES=1", "WAYLAND_DISPLAY="})
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	cmd.Env = append(cmd.Env, "DISPLAY=")
	run(t, cmd)
	socket := filepath.Join(dir, "wayland-0")
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the compositor has not started")
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
}

func connect(t *testing.T) *Clipboard {
	t.Helper()
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestLinuxClipboardX11(t *testing.T) {
	startX(t)
	c := connect(t)
	if _, ok := c.backend.(*x11Clipboard); !ok {
		t.Fatalf("%T", c.backend)
	}
	exchange(t, c, connect(t))
}

func TestLinuxClipboardWayland(t *testing.T) {
	startWayland(t)
	c := connect(t)
	if _, ok := c.backend.(*waylandClipboard); !ok {
		t.Fatalf("%T", c.backend)
	}
	exchange(t, c, connect(t))
}

// exchange uses one clipboard as two programs do.
func exchange(t *testing.T, a, b *Clipboard) {
	nothing := func(when string) {
		t.Helper()
		for _, c := range []*Clipboard{a, b} {
			if s, err := c.Text(); err != ErrContentNotAvailable {
				t.Errorf("text %s: %q, %v", when, s, err)
			}
		}
	}
	noImage := func() {
		t.Helper()
		for _, c := range []*Clipboard{a, b} {
			if _, err := c.Image(); err != ErrContentNotAvailable {
				t.Error(err)
			}
		}
	}
	text := func(want string) {
		t.Helper()
		for _, c := range []*Clipboard{a, b} {
			if got, err := c.Text(); err != nil || got != want {
				t.Errorf("%.60q, %v, want %.60q", got, err, want)
			}
		}
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	nothing("at the start")
	noImage()
	for _, want := range []string{"한국어 😀\r\nline", "nul\x00nul", strings.Repeat("long ", 200_000)} {
		do(a.SetText(want))
		text(want)
	}
	noImage()
	do(b.SetText("of the other one")) // a is not the owner any more.
	text("of the other one")
	do(a.SetSecret("s3"))
	text("s3")
	alt := "é"
	do(b.SetHTML("<b>é</b>", &alt))
	text(alt)
	for _, want := range []ImageData{sample(37, 23), sample(700, 500)} {
		do(a.SetImage(want))
		for _, c := range []*Clipboard{a, b} {
			got, err := c.Image()
			same3(t, got, want, err)
		}
	}
	nothing("beside an image")
	do(b.Clear())
	nothing("after a program has emptied it")
	noImage()
}

// xclip sends much data in pieces, which arboard and this package do only when they read.
func TestLinuxClipboardPieces(t *testing.T) {
	startX(t)
	want := sample(900, 700)
	b, err := encodePNG(want)
	if err != nil {
		t.Fatal(err)
	}
	cmd := start(t, "xclip", []string{"-quiet", "-selection", "clipboard", "-t", "image/png", "-i"}, nil)
	cmd.Stdin = bytes.NewReader(b)
	run(t, cmd)
	c := connect(t)
	var got ImageData
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if got, err = c.Image(); err != ErrContentNotAvailable {
			break
		}
	}
	same3(t, got, want, err)
}

func TestLinuxClipboardWithoutDisplay(t *testing.T) {
	t.Setenv("DISPLAY", ":7654")
	t.Setenv("WAYLAND_DISPLAY", "none")
	if c, err := New(); err == nil {
		c.Close()
		t.Error("there is a clipboard without a display")
	}
}

// The content outlives the application if there is a program that keeps it, except for a secret.
func TestLinuxClipboardManager(t *testing.T) {
	startX(t)
	manager, err := newContext()
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	atoms, err := newAtoms(manager.Conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Send(x11rb.SetSelectionOwner, 0, manager.window, atoms.clipboardManager, uint32(0)); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(); err != nil {
		t.Fatal(err)
	}
	reader := connect(t)
	kept := make(chan string, 2)
	go func() {
		for {
			e, err := manager.Next(time.Now().Add(time.Minute))
			if err != nil || e == nil {
				close(kept)
				return
			}
			if e.Kind() != x11rb.SelectionRequest || e.U32(20) != atoms.saveTargets {
				continue
			}
			text, _ := reader.Text()
			kept <- text
			var n x11rb.Event
			n[0] = x11rb.SelectionNotify
			for i, v := range []uint32{e.U32(4), e.U32(12), e.U32(16), e.U32(20), e.U32(24)} {
				le.PutUint32(n[4+4*i:], v)
			}
			_ = manager.Send(x11rb.SendEvent, 0, e.U32(12), uint32(0), n[:])
		}
	}()
	for _, secret := range []bool{true, false} { // The secret first: nothing may arrive before the other text.
		c, err := New()
		if err != nil {
			t.Fatal(err)
		}
		if secret {
			err = c.SetSecret("s3")
		} else {
			err = c.SetText("to keep")
		}
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	select {
	case got := <-kept:
		if got != "to keep" {
			t.Errorf("%q", got)
		}
	case <-time.After(20 * time.Second):
		t.Error("the manager was not asked")
	}
	if _, err := reader.Text(); err != ErrContentNotAvailable {
		t.Error(err)
	}
}

// A program that offers text and never writes it must not hold the clipboard for ever, and one that never reads must not
// hold a goroutine and a file.
func TestSilentPrograms(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	start := time.Now()
	if _, err := readAll(r, 50*time.Millisecond, time.Second); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("after %v: %v", time.Since(start), err)
	}
	stop := make(chan bool)
	go func() { // one that writes a little again and again
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
				_, _ = w.Write([]byte("a"))
			}
		}
	}()
	start = time.Now()
	if _, err := readAll(r, 200*time.Millisecond, 500*time.Millisecond); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("drops: after %v: %v", time.Since(start), err)
	}
	close(stop)
	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Close()
	fd, err := syscall.Dup(int(w2.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	_ = w2.Close()
	done := make(chan bool)
	go func() { writeTo(fd, make([]byte, 1<<20), 50*time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the writer still waits")
	}
}
