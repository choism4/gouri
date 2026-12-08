//go:build !darwin && !windows && !linux

package plugin

import "context"

type unsupportedOpenerBackend struct{}

func newDefaultOpenerBackend() OpenerBackend {
	return &unsupportedOpenerBackend{}
}

func (b *unsupportedOpenerBackend) OpenURL(context.Context, string, string) error {
	return codedErr(ErrCodeUnsupported, "opener plugin is not supported on this platform")
}

func (b *unsupportedOpenerBackend) OpenPath(context.Context, string, string) error {
	return codedErr(ErrCodeUnsupported, "opener plugin is not supported on this platform")
}

func (b *unsupportedOpenerBackend) RevealItemInDir(context.Context, string) error {
	return codedErr(ErrCodeUnsupported, "opener plugin is not supported on this platform")
}
