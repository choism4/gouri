//go:build darwin

package plugin

import (
	"context"
	"os/exec"
	"strings"
)

type darwinOpenerBackend struct{}

func newDefaultOpenerBackend() OpenerBackend {
	return &darwinOpenerBackend{}
}

func (b *darwinOpenerBackend) OpenURL(ctx context.Context, targetURL, openWith string) error {
	return runDarwinOpen(ctx, targetURL, openWith, false, "open_url")
}

func (b *darwinOpenerBackend) OpenPath(ctx context.Context, path, openWith string) error {
	return runDarwinOpen(ctx, path, openWith, false, "open_path")
}

func (b *darwinOpenerBackend) RevealItemInDir(ctx context.Context, path string) error {
	return runDarwinOpen(ctx, path, "", true, "reveal_item_in_dir")
}

func runDarwinOpen(ctx context.Context, target, openWith string, reveal bool, op string) error {
	args := make([]string, 0, 4)
	if reveal {
		args = append(args, "-R")
	} else if openWith != "" {
		args = append(args, "-a", openWith)
	}
	args = append(args, target)

	cmd := exec.CommandContext(ctx, "/usr/bin/open", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return codedErrf(ErrCodeInternal, "opener %s %q: %v (%s)", op, target, err, msg)
		}
		return codedErrf(ErrCodeInternal, "opener %s %q: %v", op, target, err)
	}
	return nil
}
