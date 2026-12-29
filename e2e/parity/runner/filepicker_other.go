//go:build !darwin

package main

import "time"

func (a *app) waitForPicker() error {
	// Chromium runs its file dialog outside the app process.
	time.Sleep(1200 * time.Millisecond)
	return nil
}
