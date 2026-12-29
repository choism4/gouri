// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-clipboard-manager 2.5.0, src/lib.rs and src/desktop.rs.

// Package tauripluginclipboardmanager translates tauri-plugin-clipboard-manager 2.5.0 for the desktop.
package tauripluginclipboardmanager

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

	"github.com/choism4/gouri/internal/port/arboard"
	"github.com/choism4/gouri/internal/port/semver"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/image"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
)

//go:embed api-iife.js
var globalAPI string

// system is what the plugin uses of arboard.Clipboard.
type system interface {
	Text() (string, error)
	SetText(text string) error
	SetSecret(text string) error
	SetHTML(html string, alt *string) error
	Image() (arboard.ImageData, error)
	SetImage(img arboard.ImageData) error
	Clear() error
	Close()
}

var newSystem = func() (system, error) { return arboard.New() } // for tests

// Clipboard gives access to the clipboard. A read must not happen on the main thread: on Linux the text can come from a
// page of the same application, and that needs the main thread.
type Clipboard struct {
	mu        sync.Mutex
	system    system // nil before the plugin is set up and after the application has ended
	err       error  // why there is none
	pngImages bool   // 2.0.0 and 2.0.1 returned PNG in the image resource
}

var errEnded = errors.New("the application has ended")

func legacyPNG(version string) bool {
	v, err := semver.ParseVersion(version)
	return err == nil && v.Major == 2 && v.Minor == 0 && v.Patch < 2
}

func (c *Clipboard) open(version string) {
	s, err := newSystem()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.err = err
		return
	}
	c.system = s
	c.pngImages = legacyPNG(version)
}

// cleanup is for the end of the application. On Linux the content goes to the program that manages the clipboard.
func (c *Clipboard) cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.system != nil {
		c.system.Close()
		c.system, c.err = nil, errEnded
	}
}

func (c *Clipboard) with(f func(system) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.system == nil {
		if c.err == nil {
			return errEnded
		}
		return c.err
	}
	return f(c.system)
}

// WriteText writes plain text.
func (c *Clipboard) WriteText(text string) error {
	return c.with(func(s system) error { return s.SetText(text) })
}

// WriteSecret is WriteText with a mark for the programs that manage the clipboard not to keep the text.
func (c *Clipboard) WriteSecret(text string) error {
	return c.with(func(s system) error { return s.SetSecret(text) })
}

// WriteHTML writes HTML, and alt, if it is not nil, for the programs that cannot show it.
func (c *Clipboard) WriteHTML(html string, alt *string) error {
	return c.with(func(s system) error { return s.SetHTML(html, alt) })
}

// WriteImage writes an image.
func (c *Clipboard) WriteImage(img *image.Image) error {
	return c.with(func(s system) error {
		return s.SetImage(arboard.ImageData{Width: int(img.Width()), Height: int(img.Height()), Bytes: img.RGBA()})
	})
}

// ReadText reads plain text.
func (c *Clipboard) ReadText() (text string, err error) {
	err = c.with(func(s system) (err error) {
		text, err = s.Text()
		return err
	})
	return text, err
}

// ReadImage reads an image.
func (c *Clipboard) ReadImage() (*image.Image, error) {
	var data arboard.ImageData
	var png bool
	err := c.with(func(s system) error {
		var err error
		data, err = s.Image()
		png = c.pngImages
		return err
	})
	if err != nil {
		return nil, err
	}
	pixels := data.Bytes
	if png {
		pixels, err = data.ResourcePNG()
		if err != nil {
			return nil, err
		}
	}
	img := image.NewOwned(pixels, uint32(data.Width), uint32(data.Height))
	return &img, nil
}

// Clear empties the clipboard.
func (c *Clipboard) Clear() error { return c.with(system.Clear) }

// Init makes the plugin.
func Init() *tauri.Plugin {
	c := &Clipboard{}
	return &tauri.Plugin{
		Name:      "clipboard-manager",
		GlobalAPI: globalAPI,
		// Without a clipboard the application starts all the same, and each command gives the error.
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			var version string
			if app != nil {
				version = app.PluginVersion("clipboard-manager")
			}
			c.open(version)
			if app != nil {
				tauri.Manage(app, c)
			}
			return nil
		},
		ExtendAPI: c.invoke,
		OnEvent: func(_ *tauri.AppHandle, event tauri.RunEvent) {
			if _, ok := event.Runtime.(rt.RunEventExit); ok {
				c.cleanup()
			}
		},
	}
}
