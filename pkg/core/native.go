package core

import (
	"strconv"
	"strings"
)

// NativeZOrder specifies the stacking order of a hosted native child surface
// relative to a window's embedded webview.
type NativeZOrder uint32

const (
	// NativeZOrderAbove places the native child surface above the webview.
	NativeZOrderAbove NativeZOrder = 0
	// NativeZOrderBelow places the native child surface behind the webview so
	// transparent webview regions composite over the native child surface.
	NativeZOrderBelow NativeZOrder = 1
)

// NativeWindowProvider exposes the underlying OS native window handle for a Window.
type NativeWindowProvider interface {
	NativeHandle() uintptr
}

// NativeWindowController exposes cross-platform native handle, visibility, and
// backing scale queries across Darwin, Windows, and Linux runtimes.
type NativeWindowController interface {
	WindowNativeHandle(label string) uintptr
	WindowWebViewHandle(label string) uintptr
	WindowToplevelHandle(label string) uintptr
	WindowIsVisible(label string) bool
	WindowBackingScale(label string) float64
}

// NativeChildHost attaches and detaches OS-native child surfaces (NSView* on
// macOS, HWND on Windows) relative to a window's webview.
type NativeChildHost interface {
	AttachNativeChildView(label string, childHandle uintptr, zOrder NativeZOrder) error
	DetachNativeChildView(label string, childHandle uintptr) error
}

// MainThreadDispatcher marshals closures onto the platform UI main thread.
type MainThreadDispatcher interface {
	DispatchMainAsync(fn func())
	DispatchMainSync(fn func())
}

// WindowReloader is an optional Window capability for reloading the active document.
type WindowReloader interface {
	Reload() error
}

// MonitorPosition represents a monitor or work-area origin in physical pixels.
type MonitorPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// MonitorSize represents a monitor or work-area extent in physical pixels.
type MonitorSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// MonitorWorkArea describes the usable display region excluding system bars or docks.
type MonitorWorkArea struct {
	Position MonitorPosition `json:"position"`
	Size     MonitorSize     `json:"size"`
}

// MonitorInfo describes a physical display reported by the OS runtime.
type MonitorInfo struct {
	Name        *string         `json:"name"`
	Position    MonitorPosition `json:"position"`
	Size        MonitorSize     `json:"size"`
	WorkArea    MonitorWorkArea `json:"workArea"`
	ScaleFactor float64         `json:"scaleFactor"`
}

// MonitorProvider queries physical monitor geometry from the active OS runtime.
type MonitorProvider interface {
	CurrentMonitor(label string) (*MonitorInfo, error)
	PrimaryMonitor() (*MonitorInfo, error)
	AvailableMonitors() ([]MonitorInfo, error)
	MonitorFromPoint(x, y float64) (*MonitorInfo, error)
}

// ParseHexColor parses a CSS-style hex color (#RGB, #RGBA, #RRGGBB, or #RRGGBBAA)
// into 8-bit sRGB channels and alpha.
func ParseHexColor(raw string) (r, g, b, a uint8, ok bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	switch len(s) {
	case 3, 4:
		var nib [4]uint8
		nib[3] = 0xFF
		for i := 0; i < len(s); i++ {
			v, err := strconv.ParseUint(s[i:i+1], 16, 8)
			if err != nil {
				return 0, 0, 0, 0, false
			}
			nib[i] = uint8(v*17) // expand 0xN -> 0xNN
		}
		return nib[0], nib[1], nib[2], nib[3], true
	case 6, 8:
		var ch [4]uint8
		ch[3] = 0xFF
		for i := 0; i < len(s)/2; i++ {
			v, err := strconv.ParseUint(s[2*i:2*i+2], 16, 8)
			if err != nil {
				return 0, 0, 0, 0, false
			}
			ch[i] = uint8(v)
		}
		return ch[0], ch[1], ch[2], ch[3], true
	default:
		return 0, 0, 0, 0, false
	}
}
