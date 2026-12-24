// Package desktopowner knows the one desktop application of the process.
package desktopowner

import (
	"errors"
	"sync/atomic"
)

var (
	ErrUnavailable = errors.New("runtime: not available")
	ErrOwnerExists = errors.New("runtime: this process already has an application")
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

// Unavailable refuses under the same reservation as Construct.
func Unavailable[T any]() (T, error) {
	return Construct(func() (T, error) { var zero T; return zero, ErrUnavailable })
}
