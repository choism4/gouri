//go:build linux && gouri_port

package linux

import "github.com/choism4/gouri/internal/desktopadapter"

// NewApp selects the shared port owner. No legacy initialization runs here.
func NewApp(_ ...Option) (*App, error) { return desktopadapter.Unavailable[*App]() }
