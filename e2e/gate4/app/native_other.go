//go:build !darwin

package main

import "errors"

// contentRect returns window label's client area in the injector's coordinate
// space (physical screen pixels, top-left origin) using the runtime's
// Tauri-contract metrics (inner_position / inner_size are physical pixels).
func (h *harness) contentRect(label string) (x, y, w, hgt float64, err error) {
	m, ok := h.app.(metrics)
	if !ok {
		return 0, 0, 0, 0, errors.New("runtime does not implement window metrics")
	}
	ix, iy, err := m.WindowInnerPosition(label)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	iw, ih, err := m.WindowInnerSize(label)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	return float64(ix), float64(iy), float64(iw), float64(ih), nil
}

func (h *harness) viewRect(label string) (x, y, w, hgt float64, err error) {
	return h.contentRect(label)
}

// fileChooserOnScreen and trayPointer are only needed on macOS.
func (h *harness) fileChooserOnScreen() (bool, error) {
	return false, errors.New("file-chooser-on-screen is only implemented on macOS")
}

func (h *harness) trayPointer() (entered, exited int, err error) {
	return 0, 0, errors.New("tray-pointer is only implemented on macOS")
}

// trayRect is only implemented on macOS; the tray scenarios are macOS-only.
func (h *harness) trayRect() (x, y, w, hgt float64, err error) {
	return 0, 0, 0, 0, errors.New("tray-rect is only implemented on macOS")
}
