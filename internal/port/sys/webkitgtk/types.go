// SPDX-License-Identifier: Apache-2.0 OR MIT

// Package webkitgtk binds WebKitGTK 4.1 with its JavaScriptCore and libsoup 3, and the GTK 3 and Xlib calls
// that the web view needs. These are the libraries that the webkit2gtk crate 2.0.2 links; there is no other
// generation it falls back to. References, idle sources and the plain signals come from package gobject.
//
// Everything belongs to the thread that called Load, except IsMainThread and Idle. Native code keeps integer
// tokens only, never Go pointers. A panic does not leave a callback: it is logged, and the callback answers
// "not handled".
package webkitgtk

// ID is a native object; 0 is none.
type ID = uintptr

// Values of WebKitLoadEvent.
const (
	LoadStarted    = 0
	LoadRedirected = 1
	LoadCommitted  = 2
	LoadFinished   = 3
)

// PolicyNavigationAction is WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION.
const PolicyNavigationAction = 0

// Values of SoupSameSitePolicy.
const (
	SameSiteNone   = 0
	SameSiteLax    = 1
	SameSiteStrict = 2
)

// Bits of GdkModifierType and GdkEventMask.
const (
	ShiftMask   uint32 = 1 << 0
	ControlMask uint32 = 1 << 2
	Mod1Mask    uint32 = 1 << 3
	Button1Mask uint32 = 1 << 8
	Button2Mask uint32 = 1 << 9
	Button3Mask uint32 = 1 << 10
	SuperMask   uint32 = 1 << 26

	Button1MotionMask uint32 = 1 << 5
	ButtonPressMask   uint32 = 1 << 8
)

// PermissionRequest is the class of a WebKitPermissionRequest.
type PermissionRequest int

const (
	RequestOther PermissionRequest = iota
	RequestUserMedia
	RequestGeolocation
	RequestNotification
	RequestPointerLock
)

// ViewOptions are the construct properties of a web view.
type ViewOptions struct {
	Automation    bool
	AllowAutoplay bool
	Related       ID // if not 0, Context is not used
	Context       ID
}

// ButtonEvent is what is read of a GdkEventButton.
type ButtonEvent struct {
	Button     uint32
	X, Y       float64
	State      uint32
	ClickCount *uint32 // nil if GDK does not say
}

// Cookie is a SoupCookie. MaxAge is only for a cookie that is made: -1 is a session cookie.
type Cookie struct {
	Name, Value      string
	Domain, Path     *string
	HTTPOnly, Secure *bool
	SameSite         *int
	Expires          *int64 // seconds since 1970
	MaxAge           int32
}

// Error is a GError.
type Error struct {
	Domain  uint32
	Code    int32
	Message string
}

func (e *Error) Error() string { return e.Message }

// WindowGeometry is what is read of XWindowAttributes.
type WindowGeometry struct {
	X, Y, Width, Height       int32
	ScreenWidth, ScreenMillis int32
}
