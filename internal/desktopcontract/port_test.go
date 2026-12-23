//go:build gouri_port

package desktopcontract_test

import (
	"errors"
	"github.com/choism4/gouri/pkg/runtime"
)

func awaitingAdapter(err error) bool { return errors.Is(err, runtime.ErrPortUnavailable) }
