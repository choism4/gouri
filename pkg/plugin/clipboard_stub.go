//go:build !darwin

package plugin

import "context"

type stubClipboardBackend struct{}

func newDefaultClipboardBackend() ClipboardBackend {
	return &stubClipboardBackend{}
}

func (b *stubClipboardBackend) WriteText(_ context.Context, _ string) error {
	return codedErr(ErrCodeUnsupported, "native clipboard plugin is only implemented on darwin")
}

func (b *stubClipboardBackend) ReadText(_ context.Context) (string, error) {
	return "", codedErr(ErrCodeUnsupported, "native clipboard plugin is only implemented on darwin")
}
