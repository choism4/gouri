//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2021 Jonas Kruckenberg
// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-positioner 2.4.0, src/lib.rs.

// Package tauripluginpositioner translates tauri-plugin-positioner 2.4.0.
package tauripluginpositioner

import (
	_ "embed"
	"encoding/json"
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

// Tray has the place of the tray icon, or nil until something has told it.
type Tray struct {
	mu   sync.Mutex
	rect *trayRect
}

// Set is on_tray_event.
func (t *Tray) Set(position PhysicalPosition, size PhysicalSize) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rect = &trayRect{position, size}
}

// MoveWindow is move_window, or move_window_constrained, of WindowExt.
func (t *Tray) MoveWindow(w *tauri.Window, p Position, constrained bool) error {
	return moveWindow(w, t.get(), p, constrained)
}

func (t *Tray) get() *trayRect {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.rect
}

// Init enables the tray-icon feature for Go callers.
func Init() *tauri.Plugin { return InitWithTrayIcon(true) }

// InitWithTrayIcon mirrors the commands compiled for the dependency in Cargo.toml.
func InitWithTrayIcon(trayIcon bool) *tauri.Plugin {
	icon := &Tray{}
	move := func(constrained bool) plugincommand.Command {
		return func(c *plugincommand.Call) (any, error) {
			var p Position
			if err := c.Args("position", &p); err != nil {
				return nil, err
			}
			return nil, icon.MoveWindow(c.Webview.Window(), p, constrained)
		}
	}
	commands := map[string]plugincommand.Command{}
	if trayIcon {
		commands["move_window"] = move(false)
		commands["move_window_constrained"] = move(true)
		commands["set_tray_icon_state"] = func(c *plugincommand.Call) (any, error) {
			var r trayRect
			if err := c.Args("position", &r.position, "size", &r.size); err != nil {
				return nil, err
			}
			icon.Set(r.position, r.size)
			return nil, nil
		}
	} else {
		commands["move_window"] = func(c *plugincommand.Call) (any, error) {
			var p screenPosition
			if err := c.Args("position", &p); err != nil {
				return nil, err
			}
			return nil, moveWindow(c.Webview.Window(), nil, Position(p), false)
		}
	}
	return &tauri.Plugin{
		Name:      "positioner",
		GlobalAPI: globalAPI,
		Initialize: func(app *tauri.AppHandle, _ json.RawMessage) error {
			tauri.Manage(app, icon)
			return nil
		},
		ExtendAPI: plugincommand.Handler(commands, "set_tray_icon_state"),
	}
}
