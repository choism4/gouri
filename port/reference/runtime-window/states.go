// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The scenario "states": what an application does with its windows first. The steps are those of
// probe/src/states.rs, line for line.

//go:build windows || (darwin && !ios)

package main

import (
	"github.com/choism4/gouri/internal/port/dpi"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type state struct {
	name string
	call func() error
}

// What only Windows has. native is what Win32 says about a window, and systemStates are the steps that the
// system or a user begins.
var (
	mainHWND     uintptr // set before the loop runs, 0 elsewhere
	native       func(hwnd uintptr) object
	systemStates func(main, other uintptr) []state
	closeAsUser  func(hwnd uintptr) error
)

func init() { scripts["states"] = scriptStates }

func scriptStates(rec *recorder, runtimeType rt.RuntimeType, handle rt.RuntimeHandle, main rt.DetachedWindow) {
	loaded := func(name, label, file string) event {
		return event{"ipc", object{"label": label, "body": "loaded " + name, "uri": address(file)}}
	}
	ok := func(name string, err error) { rec.fact(name, "ok", err) }
	size := func(w, h float64) dpi.Size { return dpi.LogicalSize{Width: w, Height: h} }
	pixel := func(v float64) dpi.PixelUnit { return dpi.LogicalPixelUnit{Unit: dpi.LogicalUnit{Value: v}} }
	facts := func(w rt.DetachedWindow, hwnd uintptr) {
		windowFacts(rec, w)
		focused, err := w.Dispatcher.IsFocused()
		rec.fact(w.Label+".focused", focused, err)
		webviewFacts(rec, w.Label+" page", w.Webview.Webview)
		if native != nil {
			rec.fact(w.Label+".native", native(hwnd), nil)
		}
	}
	rec.settle(loaded("first", "main", "first.html"))
	facts(main, mainHWND)
	rec.cut("two windows")

	builder := runtimeType.NewWindowBuilder().Title("Other").InnerSize(420, 300).Position(300, 200)
	pending := must(rt.NewPendingWindow(builder, "other"))
	pending.SetWebview(pendingWebview(rec, "other", "second.html"))
	created := make(chan uintptr, 1)
	other := must(handle.CreateWindow(pending, func(raw rt.RawWindow) { created <- raw.HWND }))
	otherHWND := <-created
	listen(rec, other)
	rec.settle(loaded("second", "other", "second.html"))
	facts(main, mainHWND)
	facts(other, otherHWND)

	d, o, page := main.Dispatcher, other.Dispatcher, main.Webview.Webview.Dispatcher
	dark, light := tauriutils.ThemeDark, tauriutils.ThemeLight
	var child *rt.DetachedWebview
	states := []state{
		{"minimum size", func() error { return d.SetMinSize(size(400, 300)) }},
		{"below the minimum", func() error { return d.SetSize(size(200, 100)) }},
		{"maximum size", func() error { return d.SetMaxSize(size(700, 500)) }},
		{"above the maximum", func() error { return d.SetSize(size(900, 600)) }},
		{"other limits", func() error {
			return d.SetSizeConstraints(rt.WindowSizeConstraints{MinWidth: pixel(450), MinHeight: pixel(350), MaxWidth: pixel(600), MaxHeight: pixel(400)})
		}},
		{"between the limits", func() error { return d.SetSize(size(500, 380)) }},
		{"no limits", func() error { return d.SetSizeConstraints(rt.WindowSizeConstraints{}) }},
		{"small size", func() error { return d.SetSize(size(300, 200)) }},
		{"normal size", func() error { return d.SetSize(size(640, 480)) }},

		{"minimize", func() error { return d.Minimize() }},
		{"unminimize", func() error { return d.Unminimize() }},
		{"maximize", func() error { return d.Maximize() }},
		{"minimize a maximized window", func() error { return d.Minimize() }},
		{"unminimize a maximized window", func() error { return d.Unminimize() }},
		{"hide a maximized window", func() error { return d.Hide() }},
		{"show a maximized window", func() error { return d.Show() }},
		{"fixed size while maximized", func() error { return d.SetResizable(false) }},
		{"free size while maximized", func() error { return d.SetResizable(true) }},
		{"unmaximize", func() error { return d.Unmaximize() }},
		{"maximize for a size", func() error { return d.Maximize() }},
		{"size while maximized", func() error { return d.SetSize(size(500, 400)) }},
		{"unmaximize after the size", func() error { return d.Unmaximize() }},

		{"fullscreen", func() error { return d.SetFullscreen(true) }},
		{"leave fullscreen", func() error { return d.SetFullscreen(false) }},
		{"maximize before fullscreen", func() error { return d.Maximize() }},
		{"fullscreen from maximized", func() error { return d.SetFullscreen(true) }},
		{"back to maximized", func() error { return d.SetFullscreen(false) }},
		{"back to normal", func() error { return d.Unmaximize() }},
		{"fullscreen on a monitor", func() error { return d.SetFullscreenOnMonitor(dpi.PhysicalPositionF64{X: 10, Y: 10}) }},
		{"minimize from fullscreen", func() error { return d.Minimize() }},
		{"unminimize to fullscreen", func() error { return d.Unminimize() }},
		{"leave the monitor", func() error { return d.SetFullscreen(false) }},
		{"undecorated", func() error { return d.SetDecorations(false) }},
		{"maximize without decorations", func() error { return d.Maximize() }},
		{"unmaximize without decorations", func() error { return d.Unmaximize() }},
		{"decorated", func() error { return d.SetDecorations(true) }},

		{"focus the other window", func() error { return o.SetFocus() }},
		{"focus the main window", func() error { return d.SetFocus() }},
		{"focus the page", func() error { return page.SetFocus() }},
		{"hide the other window", func() error { return o.Hide() }},
		{"show the other window", func() error { return o.Show() }},
		{"not focusable", func() error { return o.SetFocusable(false) }},
		{"focusable", func() error { return o.SetFocusable(true) }},
		{"disabled", func() error { return o.SetEnabled(false) }},
		{"enabled", func() error { return o.SetEnabled(true) }},

		{"dark window", func() error { return d.SetTheme(&dark) }},
		{"light window", func() error { return d.SetTheme(&light) }},
		{"dark application", func() error { handle.SetTheme(&dark); return nil }},
		{"window without a theme", func() error { return d.SetTheme(nil) }},
		{"application without a theme", func() error { handle.SetTheme(nil); return nil }},

		{"child", func() error {
			p := pendingWebview(rec, "child", "child.html")
			p.WebviewAttributes.Bounds = &rt.Rect{Position: dpi.LogicalPosition{X: 20, Y: 10}, Size: size(200, 150)}
			made, err := o.CreateWebview(p)
			if err != nil {
				return err
			}
			child = &made
			rec.settle(loaded("child", "child", "child.html"))
			return nil
		}},
		{"move the child", func() error { return child.Dispatcher.SetPosition(dpi.LogicalPosition{X: 40, Y: 60}) }},
		{"size of the child", func() error { return child.Dispatcher.SetSize(size(160, 120)) }},
		{"child to the main window", func() error { return child.Dispatcher.Reparent(main.ID) }},
		{"main window gets larger", func() error { return d.SetSize(size(660, 500)) }},
		{"bounds of the child", func() error {
			return child.Dispatcher.SetBounds(rt.Rect{Position: dpi.LogicalPosition{X: 5, Y: 6}, Size: size(180, 90)})
		}},
		{"child back", func() error { return child.Dispatcher.Reparent(other.ID) }},
		{"hide the child", func() error { return child.Dispatcher.Hide() }},
		{"show the child", func() error { return child.Dispatcher.Show() }},
		{"script in the child", func() error {
			err := child.Dispatcher.EvalScript("window.ipc.postMessage('still here')")
			rec.settle(event{"ipc", object{"label": "child", "body": "still here", "uri": address("child.html")}})
			return err
		}},
		{"close the child", func() error {
			c := *child
			child = nil
			return c.Dispatcher.Close()
		}},
	}
	if systemStates != nil {
		states = append(states, systemStates(mainHWND, otherHWND)...)
	}
	for _, s := range states {
		rec.cut(s.name)
		ok("call", s.call())
		rec.settle(event{})
		facts(main, mainHWND)
		facts(other, otherHWND)
		if child != nil {
			webviewFacts(rec, "child", *child)
		}
	}
	rec.cut("close is refused")

	// The application refuses the first request, see record.
	closeOther := func() error {
		if closeAsUser != nil {
			return closeAsUser(otherHWND)
		}
		return o.Close()
	}
	ok("close", closeOther())
	rec.settle(event{"listener", object{"label": "other", "event": "CloseRequested"}})
	facts(other, otherHWND)
	rec.cut("close is accepted")

	ok("close", closeOther())
	rec.settle(event{"listener", object{"label": "other", "event": "Destroyed"}})
	title, err := o.Title()
	rec.fact("other.title after", title, err)
	facts(main, mainHWND)
	rec.cut("exit")

	ok("exit", handle.RequestExit(7))
}
