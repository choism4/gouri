//go:build linux

package plugin

import (
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type linuxOpenerBackend struct{}

func newDefaultOpenerBackend() OpenerBackend {
	return &linuxOpenerBackend{}
}

func (b *linuxOpenerBackend) OpenURL(ctx context.Context, targetURL, openWith string) error {
	return runLinuxOpen(ctx, targetURL, openWith, "open_url")
}

func (b *linuxOpenerBackend) OpenPath(ctx context.Context, path, openWith string) error {
	return runLinuxOpen(ctx, filepath.Clean(path), openWith, "open_path")
}

func (b *linuxOpenerBackend) RevealItemInDir(ctx context.Context, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	if dbusBin, err := exec.LookPath("dbus-send"); err == nil {
		fileURI := (&url.URL{Scheme: "file", Path: abs}).String()
		cmd := exec.CommandContext(ctx, dbusBin,
			"--session",
			"--dest=org.freedesktop.FileManager1",
			"--type=method_call",
			"/org/freedesktop/FileManager1",
			"org.freedesktop.FileManager1.ShowItems",
			"array:string:"+fileURI,
			"string:",
		)
		if cmd.Run() == nil {
			return nil
		}
	}
	parent := filepath.Dir(abs)
	return runLinuxOpen(ctx, parent, "", "reveal_item_in_dir")
}

// linuxOpenFailWindow is how long runLinuxOpen waits for the launcher to
// fail before treating the launch as successful.
const linuxOpenFailWindow = 1500 * time.Millisecond

// runLinuxOpen launches the opener detached, like upstream's
// open::that_detached: the launched application must not be tied to the
// request (no pipes it can hold open, no context-driven kill, its own
// session). xdg-open itself usually exits within the fail window, so its exit
// status and stderr are still reported; a launcher that keeps running (an
// application passed as openWith) counts as launched.
func runLinuxOpen(ctx context.Context, target, openWith, op string) error {
	bin := "xdg-open"
	if openWith != "" {
		bin = openWith
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return codedErrf(ErrCodeUnsupported, "opener %s requires %q: %v", op, bin, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return codedErrf(ErrCodeInternal, "opener %s %q: %v", op, target, err)
	}
	errFile, err := os.CreateTemp("", "opener-stderr-*")
	if err != nil {
		return codedErrf(ErrCodeInternal, "opener %s: create stderr file: %v", op, err)
	}
	// Unlinked right away: the launcher keeps its descriptor, we keep ours to
	// read a failure message.
	_ = os.Remove(errFile.Name())
	cmd := exec.Command(resolved, target)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = errFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = errFile.Close()
		return codedErrf(ErrCodeInternal, "opener %s %q: %v", op, target, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(linuxOpenFailWindow)
	defer timer.Stop()
	select {
	case waitErr := <-done:
		defer errFile.Close()
		if waitErr == nil {
			return nil
		}
		msg := ""
		if _, err := errFile.Seek(0, io.SeekStart); err == nil {
			raw, _ := io.ReadAll(io.LimitReader(errFile, 4096))
			msg = strings.TrimSpace(string(raw))
		}
		if msg != "" {
			return codedErrf(ErrCodeInternal, "opener %s %q: %v (%s)", op, target, waitErr, msg)
		}
		return codedErrf(ErrCodeInternal, "opener %s %q: %v", op, target, waitErr)
	case <-timer.C:
	case <-ctx.Done():
	}
	// Still running: the launch went through. Keep reaping it in the
	// background so it does not become a zombie.
	go func() {
		<-done
		_ = errFile.Close()
	}()
	return nil
}
