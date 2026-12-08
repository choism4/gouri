//go:build windows

package plugin

import "context"

type windowsShellBackend struct{}

func newDefaultShellBackend() ShellBackend {
	return &windowsShellBackend{}
}

func (b *windowsShellBackend) Open(_ context.Context, path, openWith string) error {
	if err := winShellExecuteOpen(path, openWith); err != nil {
		return codedErrf(ErrCodeInternal, "shell open %q: %v", path, err)
	}
	return nil
}
