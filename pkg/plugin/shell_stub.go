//go:build !darwin

package plugin

import "context"

type stubShellBackend struct{}

func newDefaultShellBackend() ShellBackend {
	return &stubShellBackend{}
}

func (b *stubShellBackend) Open(_ context.Context, _, _ string) error {
	return codedErr(ErrCodeUnsupported, "native shell plugin is only implemented on darwin")
}
