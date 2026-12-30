//go:build linux

package main

import "errors"

// closeButton is not used on Linux: the window manager draws the decorations,
// so the scenario closes the window with the window manager's Alt+F4 binding,
// which sends the same WM_DELETE_WINDOW request as the close button.
func (h *harness) closeButton(string) (float64, float64, error) {
	return 0, 0, errors.New("close button position is not available on Linux; close through the window manager (Alt+F4)")
}

func (h *harness) fileChooserReady(string) (bool, error) {
	return false, errors.New("file-chooser-ready is unavailable on Linux")
}
