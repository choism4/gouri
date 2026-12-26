//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2021 Jonas Kruckenberg
// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-positioner 2.4.0, src/lib.rs.

// Package tauripluginpositioner translates tauri-plugin-positioner 2.4.0 with its feature tray-icon.
package tauripluginpositioner

import (
	_ "embed"
	"sync"

	"github.com/choism4/gouri/internal/port/plugincommand"
	"github.com/choism4/gouri/internal/port/tauri"
)

//go:embed api-iife.js
var globalAPI string

// PhysicalPosition and PhysicalSize are those of dpi with f64.
type (
	PhysicalPosition struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	PhysicalSize struct {
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	}
)

type trayRect struct {
	position PhysicalPosition
	size     PhysicalSize
}

// tray has the place of the tray icon, or nil until the page has told it.
type tray struct {
	mu   sync.Mutex
	rect *trayRect
}

func (t *tray) get() *trayRect {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rect
}

// Init is init.
func Init() *tauri.Plugin {
	var icon tray
	move := func(constrained bool) plugincommand.Command {
		return func(c *plugincommand.Call) (any, error) {
			var p Position
			if err := c.Args("position", &p); err != nil {
				return nil, err
			}
			return nil, moveWindow(c.Webview.Window(), icon.get(), p, constrained)
		}
	}
	return &tauri.Plugin{
		Name:      "positioner",
		GlobalAPI: globalAPI,
		ExtendAPI: plugincommand.Handler(map[string]plugincommand.Command{
			"move_window":             move(false),
			"move_window_constrained": move(true),
			"set_tray_icon_state": func(c *plugincommand.Call) (any, error) {
				var r trayRect
				if err := c.Args("position", &r.position, "size", &r.size); err != nil {
					return nil, err
				}
				icon.mu.Lock()
				defer icon.mu.Unlock()
				icon.rect = &r
				return nil, nil
			},
		}, "set_tray_icon_state"),
	}
}
