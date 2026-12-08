//go:build linux

package plugin

import "context"

type linuxShellBackend struct{}

func newDefaultShellBackend() ShellBackend {
	return &linuxShellBackend{}
}

func (b *linuxShellBackend) Open(ctx context.Context, path, openWith string) error {
	return runLinuxOpen(ctx, path, openWith, "shell open")
}
