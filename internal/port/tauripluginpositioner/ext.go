//go:build (darwin && !ios) || windows || (linux && !android)

// Copyright 2021 Jonas Kruckenberg
// Copyright 2019-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from tauri-plugin-positioner 2.4.0, src/ext.rs.

package tauripluginpositioner

import (
	"errors"
	"fmt"
	"math"
	"runtime"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauri"
	"github.com/choism4/gouri/internal/port/tauri/ipc"
)

// Position is a well known position of a window.
type Position uint16

// The positions of Tray are beside the tray icon, the others are on the current screen.
const (
	TopLeft Position = iota
	TopRight
	BottomLeft
	BottomRight
	TopCenter
	BottomCenter
	LeftCenter
	RightCenter
	Center
	TrayLeft
	TrayBottomLeft
	TrayRight
	TrayBottomRight
	TrayCenter
	TrayBottomCenter
)

// UnmarshalJSON is what serde_repr derives.
func (p *Position) UnmarshalJSON(data []byte) error {
	return p.decode(data, true)
}

// screenPosition is the same enum compiled without the tray-icon feature.
type screenPosition Position

func (p *screenPosition) UnmarshalJSON(data []byte) error {
	return (*Position)(p).decode(data, false)
}

func (p *Position) decode(data []byte, trayIcon bool) error {
	v, err := serdejson.Parse(data)
	if err != nil {
		return err
	}
	var n uint16
	if err := ipc.DecodeValue(v, &n); err != nil {
		return err
	}
	*p = Position(n)
	if !trayIcon && *p > Center {
		return fmt.Errorf("invalid value: %d, expected one of: 0, 1, 2, 3, 4, 5, 6, 7, 8", n)
	}
	if *p > TrayBottomCenter {
		return fmt.Errorf("invalid value: %d, expected one of: 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14", n)
	}
	return nil
}

// window is what the plugin needs of a tauri.Window.
type window interface {
	CurrentMonitor() (*tauri.Monitor, error)
	MonitorFromPoint(x, y float64) (*tauri.Monitor, error)
	OuterSize() (dpi.PhysicalSize, error)
	SetPosition(dpi.Position) error
}

// moveWindow is move_window and move_window_constrained.
func moveWindow(w window, tray *trayRect, p Position, constrained bool) error {
	at, err := calculatePosition(w, tray, p, runtime.GOOS)
	if err != nil {
		return err
	}
	if constrained && p >= TrayLeft {
		if at, err = constrain(w, tray, at); err != nil {
			return err
		}
	}
	return w.SetPosition(at)
}

// constrain keeps a window beside the tray icon on the screen of the icon.
func constrain(w window, tray *trayRect, at dpi.PhysicalPosition) (dpi.PhysicalPosition, error) {
	screen, err := w.MonitorFromPoint(tray.position.X, tray.position.Y)
	if err != nil || screen == nil {
		return at, err
	}
	size, err := w.OuterSize()
	if err != nil {
		return at, err
	}
	keep := func(at, size, from, length float64) int32 {
		if at < from {
			at = from
		} else if at+size > from+length {
			at = from + length - size
		}
		return toI32(at)
	}
	return dpi.PhysicalPosition{
		X: keep(float64(at.X), float64(size.Width), float64(screen.Position.X), float64(screen.Size.Width)),
		Y: keep(float64(at.Y), float64(size.Height), float64(screen.Position.Y), float64(screen.Size.Height)),
	}, nil
}

// calculatePosition is calculate_position on the system goos.
func calculatePosition(w window, tray *trayRect, p Position, goos string) (dpi.PhysicalPosition, error) {
	screen, err := w.CurrentMonitor()
	if err != nil {
		return dpi.PhysicalPosition{}, err
	}
	if screen == nil {
		return dpi.PhysicalPosition{}, errors.New("No monitor found for the window") //nolint:staticcheck // the text of upstream
	}
	outer, err := w.OuterSize()
	if err != nil {
		return dpi.PhysicalPosition{}, err
	}
	left, top := screen.Position.X, screen.Position.Y
	screenWidth, screenHeight := int32(screen.Size.Width), int32(screen.Size.Height)
	width, height := int32(outer.Width), int32(outer.Height)
	right, bottom := left+(screenWidth-width), screenHeight-(height-top)
	centerX, centerY := left+(screenWidth/2-width/2), top+screenHeight/2-height/2

	switch p {
	case TopLeft:
		return dpi.PhysicalPosition{X: left, Y: top}, nil
	case TopRight:
		return dpi.PhysicalPosition{X: right, Y: top}, nil
	case BottomLeft:
		return dpi.PhysicalPosition{X: left, Y: bottom}, nil
	case BottomRight:
		return dpi.PhysicalPosition{X: right, Y: bottom}, nil
	case TopCenter:
		return dpi.PhysicalPosition{X: centerX, Y: top}, nil
	case BottomCenter:
		return dpi.PhysicalPosition{X: centerX, Y: bottom}, nil
	case LeftCenter:
		return dpi.PhysicalPosition{X: left, Y: centerY}, nil
	case RightCenter:
		return dpi.PhysicalPosition{X: right, Y: centerY}, nil
	case Center:
		return dpi.PhysicalPosition{X: centerX, Y: centerY}, nil
	}

	if tray == nil {
		return dpi.PhysicalPosition{}, errors.New("Tray position not set") //nolint:staticcheck // the text of upstream
	}
	x, y := toI32(tray.position.X), toI32(tray.position.Y)
	trayWidth, trayHeight := toI32(tray.size.Width), toI32(tray.size.Height)
	switch p {
	case TrayRight, TrayBottomRight:
		x += trayWidth
	case TrayCenter, TrayBottomCenter:
		x += trayWidth/2 - width/2
	}
	switch p {
	case TrayLeft, TrayRight, TrayCenter:
		above := y - height
		switch {
		case above >= 0 || goos != "windows" && goos != "darwin":
			y = above
		case goos == "windows":
			y += trayHeight
		}
	}
	return dpi.PhysicalPosition{X: x, Y: y}, nil
}

// toI32 is the conversion of Rust: a number that is too large becomes the largest one.
func toI32(f float64) int32 { return int32(min(max(f, math.MinInt32), math.MaxInt32)) }
