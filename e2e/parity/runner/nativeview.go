package main

import (
	"fmt"
	"image"
	"time"
)

// The page puts native views of the app where elements of it are (the op
// nativeView of app.js, app/nativeview.go and app/src-tauri/src/native_view.rs).
// The rulers read them like the windows: place, order, what is under the mouse.

func nativeViewScenarios() []scenario {
	return []scenario{
		{name: "native-view", title: "Native views above the webview: clicks, keys, resize, fullscreen, close", do: nativeAbove},
		{name: "native-view-below", title: "A native view below a transparent webview",
			windows: []map[string]any{mainWindow(map[string]any{"transparent": true})}, do: nativeBelow},
		{name: "native-view-beside", title: "A native view next to a narrower webview", do: nativeBeside},
		{name: "native-view-dpi", title: "A native view across a DPI change",
			// Small enough for the display at the larger scale.
			windows: []map[string]any{mainWindow(map[string]any{"width": 760, "height": 560})}, blocked: noDPIChange, do: nativeDPI},
		{name: "native-view-close", title: "A native view in a window that closes", do: nativeClose},
	}
}

// addView puts a view over the element that slot names in app.js. A mode is one
// of app/nativeview.go.
func (r *run) addView(label, name, mode, slot string) func() error {
	return func() error {
		v, err := r.app.ask(label, "nativeView", map[string]any{"name": name, "mode": mode, "slot": slot}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("native-view."+name, v)
		return nil
	}
}

// clickView clicks the middle of a native view.
func (r *run) clickView(label, name string) func() error {
	return func() error {
		w, err := r.window(label)
		if err != nil {
			return err
		}
		at, ok := w.Views[name]
		if !ok {
			return findingf("window %q has no native view %q", label, name)
		}
		return r.clickAt(at.center(), 1)
	}
}

func (r *run) resizeTo(w, h int) func() error {
	return r.windowCall("main", "setSize", map[string]any{"logicalSize": []int{w, h}})
}

// Views stretch over the lower part of the page and lie in its upper right corner.
const stretch, corner = "stretch", "corner"

func nativeAbove(r *run) {
	r.activate()
	r.step("add-through", r.addView("main", "corner", "through", corner))
	r.step("click-through", r.clickView("main", "corner"))
	r.step("add-own", r.addView("main", "own", "above", stretch))
	r.step("click-own", r.clickView("main", "own"))
	r.step("click-page", r.click("main", "#btn-noop"))
	r.step("focus-field", r.click("main", "#text"))
	r.step("click-own-again", r.clickView("main", "own"))
	r.step("type", func() error { return r.in.Type("abc") }) // a click on a picture is not to take the keys
	r.step("fullscreen", r.click("main", "#btn-os-fullscreen"))
	r.step("click-through-fullscreen", r.clickView("main", "corner"))
	r.step("fullscreen-leave", r.click("main", "#btn-os-fullscreen"))
	r.step("click-own-after", r.clickView("main", "own"))
	r.step("resize", r.resizeTo(800, 560))
	r.step("click-own-resized", r.clickView("main", "own"))
	r.dragSteps("drag", r.edge(func(f rect) point { return point{f.X + f.W + grip(), f.Y + f.H/2} }), 60, 0)
	r.ends(0)
	r.step("close-button", r.button("main", closeButton))
}

func nativeBelow(r *run) {
	r.activate()
	r.step("add-below", r.addView("main", "under", "below", stretch))
	r.step("click-below", r.clickView("main", "under"))
	r.step("resize", r.resizeTo(800, 560))
	r.step("click-below-resized", r.clickView("main", "under"))
	r.ends(0)
	r.step("close-button", r.button("main", closeButton))
}

func nativeBeside(r *run) {
	r.activate()
	r.step("add-beside", func() error {
		// Tauri has a call to make a webview smaller. On macOS it does nothing for
		// the only webview of a window, so there the host does it.
		v, err := r.app.ask("main", "nativeView", map[string]any{"name": "side", "mode": "beside", "leave": 200, "shrink": win}, 10*time.Second)
		if err != nil {
			return err
		}
		r.putFactMap("native-view.side", v)
		return nil
	})
	r.step("click-side", r.clickView("main", "side"))
	r.step("click-page", r.click("main", "#btn-noop"))
	r.step("resize", r.resizeTo(800, 560))
	r.step("click-side-resized", r.clickView("main", "side"))
	r.step("click-page-resized", r.click("main", "#cursor-text"))
	r.ends(0)
	r.step("close-button", r.button("main", closeButton))
}

func nativeDPI(r *run) {
	r.activate()
	r.step("add-through", r.addView("main", "corner", "through", corner))
	r.step("add-own", r.addView("main", "own", "above", stretch))
	r.step("scale-up", func() error { return r.scaleUp(changeScale) })
	r.step("click-own", r.clickView("main", "own"))
	r.step("click-through", r.clickView("main", "corner"))
	r.step("scale-back", r.undo.pop)
	r.step("click-own-after", r.clickView("main", "own"))
}

func nativeClose(r *run) {
	r.activate()
	r.expect("main", "second")
	r.step("open", r.click("main", "#btn-second"))
	r.step("add-own", r.addView("second", "own", "above", corner))
	r.step("click-own", r.clickView("second", "own"))
	r.expect("main")
	r.step("close-second", r.button("second", closeButton))
	r.step("click-main", r.click("main", "#btn-noop"))
}

// viewPalette are the colours of app/nativeview.go, by mode.
var viewPalette = map[string][3]int{
	"above": {0x20, 0x60, 0xe0}, "through": {0xe0, 0x80, 0x20}, "below": {0x20, 0xa0, 0x40}, "beside": {0xa0, 0x30, 0xc0},
}

// viewColor names what the screen shows at p: the colour of a view, by its mode,
// or something else, roughly. The colour profile of a display shifts a colour a
// little, much less than the distance between two of them.
func viewColor(img image.Image, p point, scale float64) string {
	at := image.Pt(int(p.X*scale), int(p.Y*scale))
	if !at.In(img.Bounds()) {
		return "outside the screen"
	}
	c := rgb8(img, at)
	for mode, want := range viewPalette {
		if colorDistance(c, want) <= 48 {
			return mode
		}
	}
	return fmt.Sprintf("other #%x%x%x", c[0]>>4, c[1]>>4, c[2]>>4)
}
