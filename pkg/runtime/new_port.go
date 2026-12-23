//go:build gouri_port && ((darwin && !ios) || windows || linux)

package runtime

import (
	"github.com/choism4/gouri/internal/desktopadapter"
	"github.com/choism4/gouri/pkg/core"
)

// NewApp reserves the process before applying options. An option can call
// another constructor, so the reservation must precede user callbacks.
func NewApp(opts ...AppOption) (core.App, error) {
	return desktopadapter.Construct(func() (core.App, error) {
		_ = collectOptions(opts...)
		return nil, ErrPortUnavailable
	})
}
