//go:build linux

package plugin

import (
	"context"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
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

func runLinuxOpen(ctx context.Context, target, openWith, op string) error {
	bin := "xdg-open"
	if openWith != "" {
		bin = openWith
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return codedErrf(ErrCodeUnsupported, "opener %s requires %q: %v", op, bin, err)
	}
	cmd := exec.CommandContext(ctx, resolved, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return codedErrf(ErrCodeInternal, "opener %s %q: %v (%s)", op, target, err, msg)
		}
		return codedErrf(ErrCodeInternal, "opener %s %q: %v", op, target, err)
	}
	return nil
}
