// Copyright Gouri contributors
// SPDX-License-Identifier: Apache-2.0 OR MIT
//
// The scenario "macos": what only macOS has. The steps are those of probe/src/macos.rs, line for line.

//go:build darwin && !ios

package main

import (
	"errors"
	"strings"
	"time"

	o "github.com/ebitengine/purego/objc"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/sys/objc"
	rt "github.com/choism4/gouri/internal/port/tauriruntime"
	"github.com/choism4/gouri/internal/port/tauriruntimewry"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

func area(r objc.NSRect) []float64 {
	return []float64{r.Origin.X, r.Origin.Y, r.Size.Width, r.Size.Height}
}

// native is what AppKit says about the window of the web view, on the main thread.
func native(webview, window o.ID) object {
	out := object{}
	sel := objc.Sel
	switch first := window.Send(sel("firstResponder")); {
	case first == 0:
		out["first responder"] = "none"
	case first == webview:
		out["first responder"] = "page"
	case first == window:
		out["first responder"] = "window"
	case objc.IsKindOfClass(first, objc.Class("NSView")):
		out["first responder"] = "other view"
	default:
		out["first responder"] = "other"
	}
	out["key"] = objc.SendBool(window, sel("isKeyWindow"))
	out["can become key"] = objc.SendBool(window, sel("canBecomeKeyWindow"))
	out["transparent title bar"] = objc.SendBool(window, sel("titlebarAppearsTransparent"))
	out["shadow"] = objc.SendBool(window, sel("hasShadow"))
	out["title visibility"] = o.Send[int](window, sel("titleVisibility"))
	out["level"] = o.Send[int](window, sel("level"))
	out["style mask"] = o.Send[uint](window, sel("styleMask"))
	out["collection behavior"] = o.Send[uint](window, sel("collectionBehavior"))
	out["sharing"] = o.Send[uint](window, sel("sharingType"))
	out["sheet"] = window.Send(sel("attachedSheet")) != 0
	out["content view"] = area(objc.SendRect(window.Send(sel("contentView")), sel("frame")))
	out["page view"] = area(objc.SendRect(webview, sel("frame")))
	for kind, name := range []string{"close button", "minimize button", "zoom button"} {
		button := window.Send(sel("standardWindowButton:"), uint(kind))
		if button == 0 {
			out[name] = nil
			continue
		}
		place := o.Send[objc.NSRect](button, sel("convertRect:toView:"), objc.SendRect(button, sel("bounds")), o.ID(0))
		out[name] = []any{area(place), objc.SendBool(button, sel("isEnabled")), objc.SendBool(button, sel("isHidden"))}
	}
	app := o.ID(objc.Class("NSApplication")).Send(sel("sharedApplication"))
	out["activation policy"] = o.Send[int](app, sel("activationPolicy"))
	out["application hidden"] = objc.SendBool(app, sel("isHidden"))
	out["badge"] = nil
	if label := app.Send(sel("dockTile")).Send(sel("badgeLabel")); label != 0 {
		out["badge"] = objc.GoString(label)
	}
	return out
}

func macosFacts(rec *recorder, w rt.DetachedWindow) {
	windowFacts(rec, w)
	values := make(chan object, 1)
	err := w.Webview.Webview.Dispatcher.WithWebview(func(v any) {
		m := v.(tauriruntimewry.WebviewMacOS)
		values <- native(o.ID(m.Webview), o.ID(m.NSWindow))
	})
	if err == nil {
		select {
		case all := <-values:
			for name, value := range all {
				rec.fact(w.Label+"."+name, value, nil)
			}
			return
		case <-time.After(patience):
			err = errors.New("no answer")
		}
	}
	rec.fact(w.Label+".native", nil, err)
}

func init() {
	macosFirstWindow = func(b rt.WindowBuilder) rt.WindowBuilder {
		return b.TitleBarStyle(tauriutils.TitleBarStyleOverlay).
			HiddenTitle(true).
			TrafficLightPosition(dpi.LogicalPosition{X: 20, Y: 30})
	}
	macosScript = scriptMacOS
}

// scriptMacOS is what the application does, on a goroutine of its own.
func scriptMacOS(rec *recorder, runtimeType rt.RuntimeType, handle rt.RuntimeHandle, main rt.DetachedWindow) {
	loaded := func(label, file string) event {
		return event{"ipc", object{"label": label, "body": "loaded " + strings.TrimSuffix(file, ".html"), "uri": address(file)}}
	}
	rec.settle(loaded("main", "first.html"))
	macosFacts(rec, main)

	d := main.Dispatcher
	page := main.Webview.Webview.Dispatcher
	three, label, dark := int64(3), "new", tauriutils.ThemeDark
	// Name, the time that an animation takes, and the call.
	for _, step := range []struct {
		name   string
		millis time.Duration
		call   func() error
	}{
		{"title", 0, func() error { return d.SetTitle("Second") }},
		{"not resizable", 0, func() error { return d.SetResizable(false) }},
		{"resizable", 0, func() error { return d.SetResizable(true) }},
		{"not minimizable", 0, func() error { return d.SetMinimizable(false) }},
		{"minimizable", 0, func() error { return d.SetMinimizable(true) }},
		{"not closable", 0, func() error { return d.SetClosable(false) }},
		{"closable", 0, func() error { return d.SetClosable(true) }},
		{"not maximizable", 0, func() error { return d.SetMaximizable(false) }},
		{"maximizable", 0, func() error { return d.SetMaximizable(true) }},
		{"focus the page", 0, func() error { return page.SetFocus() }},
		{"undecorated", 0, func() error { return d.SetDecorations(false) }},
		{"decorated", 0, func() error { return d.SetDecorations(true) }},
		{"transparent bar", 0, func() error { return d.SetTitleBarStyle(tauriutils.TitleBarStyleTransparent) }},
		{"visible bar", 0, func() error { return d.SetTitleBarStyle(tauriutils.TitleBarStyleVisible) }},
		{"overlay bar", 0, func() error { return d.SetTitleBarStyle(tauriutils.TitleBarStyleOverlay) }},
		{"traffic lights", 0, func() error { return d.SetTrafficLightPosition(dpi.LogicalPosition{X: 12, Y: 18}) }},
		{"size", 0, func() error { return d.SetSize(dpi.LogicalSize{Width: 500, Height: 400}) }},
		{"focus the page again", 0, func() error { return page.SetFocus() }},
		{"maximize", 1000, func() error { return d.Maximize() }},
		{"unmaximize", 1000, func() error { return d.Unmaximize() }},
		{"fullscreen", 3000, func() error { return d.SetFullscreen(true) }},
		{"leave fullscreen", 3000, func() error { return d.SetFullscreen(false) }},
		{"simple fullscreen", 1000, func() error { return d.SetSimpleFullscreen(true) }},
		{"leave simple fullscreen", 1000, func() error { return d.SetSimpleFullscreen(false) }},
		{"minimize", 1500, func() error { return d.Minimize() }},
		{"unminimize", 1500, func() error { return d.Unminimize() }},
		{"hide", 0, func() error { return d.Hide() }},
		{"show", 0, func() error { return d.Show() }},
		{"focus", 0, func() error { return d.SetFocus() }},
		{"no shadow", 0, func() error { return d.SetShadow(false) }},
		{"shadow", 0, func() error { return d.SetShadow(true) }},
		{"on top", 0, func() error { return d.SetAlwaysOnTop(true) }},
		{"at the bottom", 0, func() error { return d.SetAlwaysOnBottom(true) }},
		{"in the middle", 0, func() error { return d.SetAlwaysOnBottom(false) }},
		{"all workspaces", 0, func() error { return d.SetVisibleOnAllWorkspaces(true) }},
		{"one workspace", 0, func() error { return d.SetVisibleOnAllWorkspaces(false) }},
		{"protected", 0, func() error { return d.SetContentProtected(true) }},
		{"not protected", 0, func() error { return d.SetContentProtected(false) }},
		{"disabled", 1000, func() error { return d.SetEnabled(false) }},
		{"enabled", 1000, func() error { return d.SetEnabled(true) }},
		{"not focusable", 0, func() error { return d.SetFocusable(false) }},
		{"focusable", 0, func() error { return d.SetFocusable(true) }},
		{"badge count", 0, func() error { return d.SetBadgeCount(&three, nil) }},
		{"badge label", 0, func() error { return d.SetBadgeLabel(&label) }},
		{"no badge", 0, func() error { return d.SetBadgeLabel(nil) }},
		{"dark", 0, func() error { return d.SetTheme(&dark) }},
		{"theme of the system", 0, func() error { return d.SetTheme(nil) }},
		{"background", 0, func() error { return d.SetBackgroundColor(&tauriutils.Color{R: 10, G: 20, B: 30, A: 255}) }},
		{"center", 0, func() error { return d.Center() }},
		{"accessory", 1000, func() error { return handle.SetActivationPolicy(rt.ActivationPolicyAccessory) }},
		{"regular", 1000, func() error { return handle.SetActivationPolicy(rt.ActivationPolicyRegular) }},
		{"application hidden", 1000, func() error { return handle.Hide() }},
		{"application shown", 1000, func() error { return handle.Show() }},
	} {
		rec.cut(step.name)
		rec.fact("call", "ok", step.call())
		switch step.name {
		case "minimize":
			rec.until("minimized", d.IsMinimized)
		case "unminimize":
			rec.until("not minimized", func() (bool, error) { minimized, err := d.IsMinimized(); return !minimized, err })
		}
		time.Sleep(step.millis * time.Millisecond)
		rec.settle(event{})
		macosFacts(rec, main)
	}

	// How a window begins.
	builder := func() rt.WindowBuilder {
		return runtimeType.NewWindowBuilder().InnerSize(420, 300).Position(200, 150)
	}
	for _, w := range []struct {
		label   string
		millis  time.Duration
		builder rt.WindowBuilder
	}{
		{"plain", 0, builder()},
		{"centered", 0, builder().Center()},
		{"undecorated", 0, builder().Decorations(false)},
		{"transparent-bar", 0, builder().TitleBarStyle(tauriutils.TitleBarStyleTransparent)},
		{"fullscreen", 3000, builder().Fullscreen(true)},
		{"maximized", 1000, builder().Maximized(true)},
		{"fixed", 0, builder().Resizable(false).Minimizable(false)},
		{"unfocused", 0, builder().Focused(false)},
	} {
		rec.cut("window " + w.label)
		pending := must(rt.NewPendingWindow(w.builder, w.label))
		pending.SetWebview(pendingWebview(rec, w.label, "second.html"))
		window := must(handle.CreateWindow(pending, nil))
		listen(rec, window)
		rec.settle(loaded(w.label, "second.html"))
		time.Sleep(w.millis * time.Millisecond)
		rec.settle(event{})
		macosFacts(rec, window)
		rec.cut("window " + w.label + " ends")
		rec.fact("call", "ok", window.Dispatcher.Destroy())
		rec.settle(event{"listener", object{"label": w.label, "event": "Destroyed"}})
		if w.label == "fullscreen" {
			// Its space goes away with an animation, and only then the first window gets the focus.
			time.Sleep(3000 * time.Millisecond)
			rec.settle(event{})
		}
	}

	// The red button.
	rec.cut("close button")
	rec.fact("call", "ok", page.WithWebview(func(v any) {
		o.ID(v.(tauriruntimewry.WebviewMacOS).NSWindow).Send(objc.Sel("performClose:"), o.ID(0))
	}))
	rec.settle(event{"ExitRequested", nil})
	rec.cut("exit")
	rec.fact("exit", "ok", handle.RequestExit(7))
}
