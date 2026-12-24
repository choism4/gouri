//go:build (!darwin || ios) && !windows && (!linux || android)

package plugin

import "context"

type stubDialogBackend struct{}

func newDefaultDialogBackend() DialogBackend {
	return &stubDialogBackend{}
}

func (b *stubDialogBackend) Open(_ context.Context, _ OpenDialogOptions) ([]string, bool, error) {
	return nil, false, codedErr(ErrCodeUnsupported, "native dialog plugin is only implemented on darwin, windows, and linux")
}

func (b *stubDialogBackend) Save(_ context.Context, _ SaveDialogOptions) (string, bool, error) {
	return "", false, codedErr(ErrCodeUnsupported, "native dialog plugin is only implemented on darwin, windows, and linux")
}

func (b *stubDialogBackend) Ask(_ context.Context, _ AskDialogOptions) (bool, error) {
	return false, codedErr(ErrCodeUnsupported, "native dialog plugin is only implemented on darwin, windows, and linux")
}

func (b *stubDialogBackend) Message(_ context.Context, _ MessageDialogOptions) error {
	return codedErr(ErrCodeUnsupported, "native dialog plugin is only implemented on darwin, windows, and linux")
}
