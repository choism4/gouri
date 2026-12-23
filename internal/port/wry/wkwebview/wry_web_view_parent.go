// Copyright 2020-2024 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/wkwebview/class/wry_web_view_parent.rs.

package wkwebview

import (
	"log/slog"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
)

type wryWebViewParentIvars struct {
	trafficLightInset *dpi.LogicalPosition
}

// parentKeyDown is keyDown:. A key the page did not use goes to the main menu.
func parentKeyDown(self, event ID) {
	enterObject(parents, self, "keyDown", func(*wryWebViewParentIvars) {
		mac.MainMenuPerformKeyEquivalent(event)
	})
}

// parentDrawRect is drawRect:. AppKit lays the title bar out again whenever it likes, so the
// buttons are moved with every drawing.
func parentDrawRect(self ID) {
	enterObject(parents, self, "drawRect", func(p *wryWebViewParentIvars) {
		if p.trafficLightInset == nil {
			return
		}
		if window := sys.ViewWindow(self); window != 0 {
			defer sys.Release(window)
			insetTrafficLights(window, p.trafficLightInset.X, p.trafficLightInset.Y)
		}
	})
}

// newWryWebViewParent returns an owned object, or 0.
func newWryWebViewParent() ID {
	return newObject(parents, &wryWebViewParentIvars{}, sys.AllocWryWebViewParent, sys.InitObject, func() {})
}

func parentSetTrafficLightInset(parent, window ID, position tao.Position) error {
	logical, err := toLogicalPosition(position, mac.WindowBackingScaleFactor(window))
	if err != nil {
		return err
	}
	if p, ok := parents[parent]; ok {
		p.trafficLightInset = &logical
	}
	insetTrafficLights(window, logical.X, logical.Y)
	return nil
}

func insetTrafficLights(window ID, x, y float64) {
	closeButton := mac.WindowStandardWindowButton(window, nsWindowCloseButton)
	if closeButton == 0 {
		slog.Warn("wry: skipping inset_traffic_lights, close button not found")
		return
	}
	defer sys.Release(closeButton)
	miniaturize := mac.WindowStandardWindowButton(window, nsWindowMiniaturizeButton)
	if miniaturize == 0 {
		slog.Warn("wry: skipping inset_traffic_lights, miniaturize button not found")
		return
	}
	defer sys.Release(miniaturize)
	zoom := mac.WindowStandardWindowButton(window, nsWindowZoomButton)
	defer sys.Release(zoom)

	titleBar := sys.ViewSuperview(closeButton)
	if titleBar == 0 {
		return
	}
	defer sys.Release(titleBar)
	titleBarContainerView := sys.ViewSuperview(titleBar)
	if titleBarContainerView == 0 {
		return
	}
	defer sys.Release(titleBarContainerView)

	closeRect := sys.ViewFrame(closeButton)
	titleBarFrameHeight := closeRect.Size.Height + y
	titleBarRect := sys.ViewFrame(titleBarContainerView)
	titleBarRect.Size.Height = titleBarFrameHeight
	titleBarRect.Origin.Y = mac.WindowFrame(window).Size.Height - titleBarFrameHeight
	mac.ViewSetFrame(titleBarContainerView, titleBarRect)

	spaceBetween := sys.ViewFrame(miniaturize).Origin.X - closeRect.Origin.X

	for i, button := range []ID{closeButton, miniaturize, zoom} {
		if button == 0 {
			continue
		}
		rect := sys.ViewFrame(button)
		rect.Origin.X = x + float64(i)*spaceBetween
		mac.ViewSetFrameOrigin(button, rect.Origin)
	}
}
