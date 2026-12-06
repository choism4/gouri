//go:build darwin

package plugin

import (
	"context"
	"os/exec"
	"strings"
)

type darwinShellBackend struct{}

func newDefaultShellBackend() ShellBackend {
	return &darwinShellBackend{}
}

func (b *darwinShellBackend) Open(ctx context.Context, path, openWith string) error {
	args := make([]string, 0, 3)
	if openWith != "" {
		args = append(args, "-a", openWith)
	}
	args = append(args, path)

	cmd := exec.CommandContext(ctx, "/usr/bin/open", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return codedErrf(ErrCodeInternal, "shell open %q: %v (%s)", path, err, msg)
		}
		return codedErrf(ErrCodeInternal, "shell open %q: %v", path, err)
	}
	return nil
}
