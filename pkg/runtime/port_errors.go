package runtime

import "github.com/choism4/gouri/internal/desktopowner"

// ErrPortUnavailable means that this system has no desktop application (Android), or that an option asks for something
// that the runtime cannot do. The constructors of pkg/runtime/darwin, linux and windows return the same error.
var ErrPortUnavailable = desktopowner.ErrUnavailable

// ErrPortOwnerExists means that this process already has an application.
var ErrPortOwnerExists = desktopowner.ErrOwnerExists
