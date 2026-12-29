//go:build darwin

package main

import "time"

func (a *app) waitForPicker() error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := a.snapshot()
		if err != nil {
			return err
		}
		if snap["fileChooserReady"] == true {
			return nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return findingf("file chooser did not acquire key focus")
}
