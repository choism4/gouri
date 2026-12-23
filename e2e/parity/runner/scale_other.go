//go:build !windows

package main

// changeScale needs a second display or a HiDPI mode. Hosted macOS runners have
// one virtual display at 1x.
func changeScale() (func() error, error) {
	return nil, constraint{"the runner has a single 1x display; there is no second scale to move to"}
}
