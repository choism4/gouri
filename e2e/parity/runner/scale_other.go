//go:build !windows && !darwin

package main

// The comparison runs on Windows and macOS.
func changeScale() (func() error, error) {
	return nil, constraint{"there is no second scale to move to on this system"}
}

func (r *run) toMainDisplay() error { return nil }

func addSecondDisplay() (displayRect, displayRect, func() error, error) {
	return displayRect{}, displayRect{}, nil, constraint{"there is no second display to move to on this system"}
}
