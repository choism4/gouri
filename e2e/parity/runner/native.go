package main

import "strings"

type rect struct{ X, Y, W, H float64 }
type point struct{ X, Y float64 }

func (r rect) center() point { return point{r.X + r.W/2, r.Y + r.H/2} }

// nativeWindow is what the driver needs to aim at a window. Coordinates are in
// OS input units (Quartz points on macOS, physical pixels on Windows).
type nativeWindow struct {
	Handle                uintptr
	Visible, Minimized    bool
	Frame, Content        rect
	Close, Minimize, Zoom point
	// Views are the native views the app put with the webview, see nativeview.go.
	Views map[string]rect
}

// nativeState is one reading of the ruler: Windows for aiming, Facts for the trace.
type nativeState struct {
	Windows      map[string]*nativeWindow
	Facts        map[string]any
	OtherWindows []map[string]any
}

type nativeEvent struct {
	Name string
	Data map[string]any
}

// windowKey names a window after its title, which both apps set identically:
// "Parity App" is main, "Parity <label>" is <label>. Anything else is not one
// of the app's own windows.
func windowKey(title string) string {
	if title == "Parity App" {
		return "main"
	}
	if label, ok := strings.CutPrefix(title, "Parity "); ok {
		return label
	}
	return ""
}
