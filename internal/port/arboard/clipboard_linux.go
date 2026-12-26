//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// Copyright 2022 The Arboard contributors
//
// Translated from arboard 3.7.0, src/platform/linux/mod.rs.

package arboard

import "os"

const (
	kdeExclusionMIME = "x-kde-passwordManagerHint"
	kdeExclusionHint = "secret"

	mimePNG  = "image/png"
	mimeHTML = "text/html"
)

// Clipboard is the clipboard of the session: that of the Wayland compositor if it lets programs without a window use
// it, otherwise that of the X server.
type Clipboard struct{ backend }

type backend interface {
	Text() (string, error)
	SetText(text string) error
	// SetSecret is set_text with exclude_from_history: programs that keep a history are asked to leave the text out.
	SetSecret(text string) error
	SetHTML(html string, alt *string) error
	Image() (ImageData, error)
	SetImage(img ImageData) error
	Clear() error
	// Close gives the content to the program that manages the clipboard, if there is one.
	Close()
}

// New connects to the clipboard.
func New() (*Clipboard, error) {
	if _, ok := os.LookupEnv("WAYLAND_DISPLAY"); ok {
		if c, err := newWayland(); err == nil {
			return &Clipboard{c}, nil
		}
	}
	c, err := newX11()
	if err != nil {
		return nil, err
	}
	return &Clipboard{c}, nil
}
