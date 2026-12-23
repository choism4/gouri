package runtime

import "github.com/choism4/gouri/internal/desktopowner"

// ErrPortUnavailable identifies an opt-in build without a connected adapter.
// Portable and direct platform constructors return the same error.
var ErrPortUnavailable = desktopowner.ErrUnavailable

// ErrPortOwnerExists means a tagged application is starting or already owns this process.
var ErrPortOwnerExists = desktopowner.ErrOwnerExists
