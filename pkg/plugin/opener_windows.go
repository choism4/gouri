//go:build windows

package plugin

import (
	"context"
	"os/exec"
	"path/filepath"
)

type windowsOpenerBackend struct{}

func newDefaultOpenerBackend() OpenerBackend {
	return &windowsOpenerBackend{}
}

func (b *windowsOpenerBackend) OpenURL(_ context.Context, targetURL, openWith string) error {
	if err := winShellExecuteOpen(targetURL, openWith); err != nil {
		return codedErrf(ErrCodeInternal, "opener open_url %q: %v", targetURL, err)
	}
	return nil
}

func (b *windowsOpenerBackend) OpenPath(_ context.Context, path, openWith string) error {
	if err := winShellExecuteOpen(filepath.Clean(path), openWith); err != nil {
		return codedErrf(ErrCodeInternal, "opener open_path %q: %v", path, err)
	}
	return nil
}

func (b *windowsOpenerBackend) RevealItemInDir(ctx context.Context, path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	cmd := exec.CommandContext(ctx, "explorer.exe", "/select,"+abs)
	if err := cmd.Start(); err != nil {
		return codedErrf(ErrCodeInternal, "opener reveal_item_in_dir %q: %v", path, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
