//go:build darwin

package main

import "time"

func (a *app) waitForPicker() error {
	var last map[string]any
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := a.snapshot()
		if err != nil {
			return err
		}
		last = snap
		if snap["fileChooserReady"] == true {
			return nil
		}
		time.Sleep(30 * time.Millisecond)
	}
	return findingf("file chooser did not acquire key focus (key=%v responder=%v ready=%v)", last["chooserKeyClass"], last["chooserKeyResponder"], last["fileChooserReady"])
}
