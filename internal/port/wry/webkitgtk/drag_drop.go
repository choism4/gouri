// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from wry 0.57.4, src/webkitgtk/drag_drop.rs.

package webkitgtk

import (
	"log/slog"
	"strings"

	"github.com/choism4/gouri/internal/port/url"
	"github.com/choism4/gouri/internal/port/wry"
)

type dragControllerState int

const (
	dragEntered dragControllerState = iota
	dragLeaving
	dragLeft
)

// dragDropController is DragDropController. For the thread of GTK only.
type dragDropController struct {
	paths    []string
	hasPaths bool // Option
	state    dragControllerState
	position [2]int32
	handler  func(wry.DragDropEvent) bool
}

func newDragDropController(handler func(wry.DragDropEvent) bool) *dragDropController {
	return &dragDropController{handler: handler, state: dragLeft}
}

func (c *dragDropController) storePaths(paths []string) { c.paths, c.hasPaths = paths, true }

func (c *dragDropController) takePaths() ([]string, bool) {
	paths, ok := c.paths, c.hasPaths
	c.paths, c.hasPaths = nil, false
	return paths, ok
}

func (c *dragDropController) storePosition(x, y int32) { c.position = [2]int32{x, y} }

func (c *dragDropController) enter()   { c.state = dragEntered }
func (c *dragDropController) leaving() { c.state = dragLeaving }
func (c *dragDropController) leave()   { c.state = dragLeft }

func (c *dragDropController) call(event wry.DragDropEvent) bool { return c.handler(event) }

// connectDragEvent is connect_drag_event.
//
// GTK has no signal for a drag that is over: it sends drag-leave before drag-drop too. So a leave waits for the
// next idle turn of the loop, and is reported only if no drop has come.
//
// Upstream quirks: what the handler returns counts only for a drop, so it cannot refuse a drag. The answer of
// an idle turn comes also if the web view was closed in between.
func connectDragEvent(webview ID, handler func(wry.DragDropEvent) bool) {
	controller := newDragDropController(handler)

	sys.OnDragDataReceived(webview, func(data ID, info uint32) {
		defer recoverCallback("drag-data-received")
		if info == 2 {
			uris := sys.SelectionURIs(data)
			paths := make([]string, len(uris))
			for i, uri := range uris {
				paths[i] = pathBufFromURI(uri)
			}
			controller.enter()
			// The application gets a list of its own.
			controller.call(wry.DragDropEnter{Paths: append([]string{}, paths...), Position: controller.position})
			controller.storePaths(paths)
		}
	})

	sys.OnDragMotion(webview, func(x, y int32) bool {
		defer recoverCallback("drag-motion")
		if controller.state == dragEntered {
			controller.call(wry.DragDropOver{Position: [2]int32{x, y}})
		} else {
			controller.storePosition(x, y)
		}
		return false
	})

	sys.OnDragDrop(webview, func(context ID, x, y int32, time uint32) bool {
		defer recoverCallback("drag-drop")
		if controller.state == dragLeaving {
			if paths, ok := controller.takePaths(); ok {
				sys.DropFinish(context, true, time)
				controller.leave()
				return controller.call(wry.DragDropDrop{Paths: paths, Position: [2]int32{x, y}})
			}
		}
		return false
	})

	sys.OnDragLeave(webview, func() {
		if controller.state != dragLeft {
			controller.leaving()
			if err := sys.Idle(func() {
				defer recoverCallback("drag-leave")
				if controller.state == dragLeaving {
					controller.leave()
					controller.call(wry.DragDropLeave{})
				}
			}); err != nil {
				slog.Error("wry: a drag that left is not reported", "err", err)
			}
		}
	})
}

// pathBufFromURI is path_buf_from_uri. Upstream quirk: a host in the address stays in front of the path.
func pathBufFromURI(uri string) string {
	return lossy(string(url.PercentDecodeStr(strings.TrimPrefix(uri, "file://"))))
}
