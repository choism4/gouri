//go:build windows && gouri_port

package windows

import "github.com/choism4/gouri/internal/desktopowner"

// NewApp selects the shared port owner. No legacy initialization runs here.
func NewApp(_ ...Option) (*App, error) { return desktopowner.Unavailable[*App]() }
