// Package desktopadapter owns the process-wide desktop runtime selection.
package desktopadapter

import (
	"errors"
	"sync/atomic"
)

var (
	ErrUnavailable = errors.New("runtime: gouri_port requires the Tauri application and tauriruntimewry adapter")
	ErrOwnerExists = errors.New("runtime: a gouri_port application already owns this process")
	process        owner
)

type owner struct{ taken atomic.Bool }

// Construct reserves the process before any initialization callback can reenter.
// Failure or panic permits a retry. Success keeps ownership until process exit.
func Construct[T any](build func() (T, error)) (T, error) {
	return construct(&process, build)
}

func construct[T any](o *owner, build func() (T, error)) (T, error) {
	var zero T
	if !o.taken.CompareAndSwap(false, true) {
		return zero, ErrOwnerExists
	}
	committed := false
	defer func() {
		if !committed {
			o.taken.Store(false)
		}
	}()
	value, err := build()
	if err != nil {
		return zero, err
	}
	committed = true
	return value, nil
}

// Unavailable uses the same reservation as the future native factory.
func Unavailable[T any]() (T, error) {
	return Construct(func() (T, error) { var zero T; return zero, ErrUnavailable })
}
