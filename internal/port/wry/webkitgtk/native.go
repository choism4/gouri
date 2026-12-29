// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Not in upstream: the system calls the translated files make, behind one interface.

package webkitgtk

import (
	"errors"
	"log/slog"
	"runtime/debug"
	"unicode/utf8"

	native "github.com/choism4/gouri/internal/port/sys/webkitgtk"
	"github.com/choism4/gouri/internal/port/wry"
)

// ID is a native object; 0 is none.
type ID = native.ID

// webkit is what the translation needs of GObject, GTK, WebKitGTK and Xlib. *native.API has these methods,
// and says there what each one does.
//
// A method called New returns a reference the caller owns. Every other ID is borrowed: from the object it was
// asked of, or for the time of the callback. A callback given to an On method lives as long as the object has
// it, and GTK takes all of them off an object that is destroyed. Everything is for the thread of GTK, except
// IsMainThread and Idle.
type webkit interface {
	Ref(ID) ID // 0 for 0
	Unref(ID)  // nothing for 0
	IsMainThread() bool
	// Idle runs fn once from the loop. With an error, fn will not run.
	Idle(fn func()) error
	MainIteration()
	OnDisposed(obj ID, fn func())
	TypeName(ID) string
	IsContainer(ID) bool
	IsApplicationWindow(ID) bool
	Version() (major, minor, micro uint32)

	NewWebsiteDataManager(directory string) ID
	NewWebContext(manager ID) ID
	NewEphemeralWebContext() ID
	ContextSwapsProcesses(ctx ID) bool
	ContextSetAutomationAllowed(ctx ID, on bool)
	ContextSetWebExtensionsDirectory(ctx ID, path string)
	ContextSetSystemScrollbars(ctx ID, on bool)
	ContextWebsiteDataManager(ctx ID) ID
	ContextSecurityManager(ctx ID) ID
	SecurityRegisterSecure(manager ID, scheme string)
	ContextRegisterURIScheme(ctx ID, scheme string, fn func(request ID))
	DataManagerSetProxy(manager ID, uri string)
	DataManagerClearAll(manager ID)
	DataManagerCookieManager(manager ID) ID
	CookieManagerSetTextStorage(manager ID, path string)

	NewApplicationInfo(name string, major, minor, micro uint64) ID
	ApplicationInfoUnref(info ID)
	OnAutomationStarted(ctx ID, fn func(session ID))
	SessionSetApplicationInfo(session, info ID)
	OnCreateWebView(session ID, fn func() ID) // takes over the reference

	OnDownloadStarted(ctx ID, fn func(download ID))
	OnDecideDestination(download ID, fn func(suggested string) bool)
	OnDownloadFailed(download ID, fn func(*native.Error))
	DownloadWebView(download ID) ID
	OnDownloadFinished(download ID, fn func())
	DownloadURI(download ID) (string, bool)
	DownloadCancel(download ID)
	DownloadSetDestination(download ID, path string)
	DownloadDestination(download ID) (string, bool)

	SchemeRequestURI(request ID) (string, bool)
	SchemeRequestMethod(request ID) (string, bool)
	SchemeRequestWebView(request ID) ID
	SchemeRequestHeaders(request ID, visit func(name, value string))
	SchemeRequestBody(request ID) []byte
	SchemeRequestFinishURIError(request ID, message string)
	SchemeRequestFinishFileError(request ID, message string)
	SchemeRequestFinish(request ID, body []byte, status uint32, contentType *string, headers [][2]string)

	NewWebView(native.ViewOptions) ID
	ViewContext(view ID) ID
	ViewWebsiteDataManager(view ID) ID
	ViewDisablePreedit(view ID)
	ViewSetBackgroundColor(view ID, red, green, blue, alpha float64)
	ViewURI(view ID) (string, bool)
	ViewTitle(view ID) (string, bool)
	ViewLoadURI(view ID, uri string)
	ViewLoadHTML(view ID, html string)
	ViewLoadRequest(view ID, uri string, headers [][2]string)
	ViewReload(view ID)
	ViewGoBack(view ID)
	ViewGoForward(view ID)
	ViewCanGoBack(view ID) bool
	ViewCanGoForward(view ID) bool
	ViewSetZoomLevel(view ID, level float64)
	ViewZoomLevel(view ID) float64
	ViewRunJavaScript(view ID, script string, done func(result string))
	ViewPrint(view ID) // runs the loop
	OnClose(view ID, fn func())
	OnTitle(view ID, fn func())
	OnLoadChanged(view ID, fn func(event int))
	OnLoadFailed(view ID, fn func(uri string, e *native.Error))
	OnWebProcessTerminated(view ID, fn func(reason int))
	OnCreate(view ID, fn func(action ID) ID) // takes over the reference
	ActionURI(action ID) (string, bool)
	ActionType(action ID) int
	OnDecidePolicy(view ID, fn func(decision ID, kind int) bool)
	NavigationDecisionURI(decision ID) (string, bool)
	NavigationDecisionType(decision ID) int
	ResponseDecisionSupported(decision ID) bool
	DecisionUse(decision ID)
	DecisionIgnore(decision ID)
	DecisionDownload(decision ID)
	OnPermissionRequest(view ID, fn func(request ID) bool)
	PermissionKind(request ID) native.PermissionRequest
	PermissionMedia(request ID) (audio, video bool)
	PermissionAllow(request ID)
	PermissionDeny(request ID)

	ViewUserContentManager(view ID) ID
	ContentManagerAddScript(manager ID, source string, topFrameOnly bool)
	OnScriptMessage(manager ID, fn func(message string, ok bool))
	ContentManagerRegisterHandler(manager ID, name string)

	ViewSettings(view ID) ID
	SettingsSetUserAgent(settings ID, agent *string)
	SettingsZoomTextOnly(settings ID) bool
	SettingsSetWebGL(settings ID, on bool)
	SettingsSetWebAudio(settings ID, on bool)
	SettingsSetGestures(settings ID, on bool)
	SettingsSetClipboard(settings ID, on bool)
	SettingsSetPageCache(settings ID, on bool)
	SettingsSetDeveloper(settings ID, on bool)
	SettingsSetJavaScript(settings ID, on bool)

	ViewInspector(view ID) ID
	InspectorShow(inspector ID)
	InspectorClose(inspector ID)
	OnInspectorBringToFront(inspector ID, fn func() bool)
	OnInspectorClosed(inspector ID, fn func())

	CookiesForURL(manager ID, uri string, done func([]native.Cookie, error))
	AllCookies(manager ID, done func([]native.Cookie, error))
	AddCookie(manager ID, cookie native.Cookie, done func(error))
	DeleteCookie(manager ID, cookie native.Cookie, done func(error))

	WidgetDestroy(ID)
	WidgetShowAll(ID)
	WidgetHide(ID)
	WidgetGrabFocus(ID)
	WidgetScaleFactor(ID) int32
	WidgetParent(ID) ID
	WidgetToplevel(ID) ID
	WidgetAddEvents(w ID, mask uint32)
	WidgetSetSizeRequest(w ID, width, height int32)
	WidgetSizeAllocate(w ID, x, y, width, height int32)
	WidgetAllocatedSize(w ID) (width, height int32)
	ParentWindowFocus(w ID)
	OnDestroy(w ID, fn func())
	BoxPackStart(box, child ID)
	FixedPut(fixed, child ID, x, y int32)
	FixedMove(fixed, child ID, x, y int32)
	FixedBounds(fixed, child ID) (x, y, width, height int32)
	ContainerAdd(container, child ID)
	ContainerRemove(container, child ID)
	NewVerticalBox() ID
	NewApplicationWindow(app ID, title string) ID
	ApplicationWindowID(window ID) uint32
	WindowApplication(window ID) ID

	OnButton(w ID, pressed bool, fn func(native.ButtonEvent) bool)
	OnDragDataReceived(w ID, fn func(data ID, info uint32))
	OnDragMotion(w ID, fn func(x, y int32) bool)
	OnDragDrop(w ID, fn func(context ID, x, y int32, time uint32) bool)
	OnDragLeave(w ID, fn func())
	DropFinish(context ID, success bool, time uint32)
	SelectionURIs(data ID) []string

	// X11Open comes before the others of X11.
	X11Open() error
	X11Display() (display ID, xdisplay uintptr, ok bool)
	X11WindowGeometry(xdisplay, window uintptr) (native.WindowGeometry, bool)
	X11CreateWindow(xdisplay, parent uintptr, x, y int32, width, height uint32) uintptr
	X11MapWindow(xdisplay, window uintptr)
	X11UnmapWindow(xdisplay, window uintptr)
	X11DestroyWindow(xdisplay, window uintptr)
	NewX11ForeignWindow(display ID, window uintptr) ID // 0 if there is no such window
	NewToplevel() ID
	OnRealize(w ID, fn func())
	WidgetSetWindow(w, window ID) // takes over a reference to window
	WidgetSetHasWindow(w ID, on bool)
	WidgetRealize(ID)
	WindowClose(ID)
	WindowMove(window ID, x, y int32)
	WindowResize(window ID, width, height int32)
}

// sys is set by Load, and by the tests.
var sys webkit

// Errors that upstream does not have, because it panics, the type system rules them out, or the linker does.
var (
	ErrNotLoaded          = errors.New("webkitgtk: Load has not succeeded")
	ErrWebViewClosed      = errors.New("webkitgtk: the web view is closed")
	ErrContextClosed      = errors.New("webkitgtk: the web context is closed, or was not made by this package")
	ErrNotAContainer      = errors.New("webkitgtk: this is not a GTK container")
	ErrNoWindow           = errors.New("webkitgtk: the X11 window does not exist")
	ErrNoContentManager   = errors.New("webkitgtk: the web view has no user content manager")
	ErrNoCookieManager    = errors.New("webkitgtk: the web view has no cookie manager")
	ErrCookieDateNotValid = errors.New("webkitgtk: the cookie expires outside of the years 1 to 9999")
)

// ready is asked by everything that can be called first. gtk-rs panics on another thread, or if GTK has not
// been initialized.
func ready() error {
	if sys == nil {
		return ErrNotLoaded
	}
	if !sys.IsMainThread() {
		return wry.NotMainThreadError{}
	}
	return nil
}

func recoverCallback(name string) {
	if r := recover(); r != nil {
		slog.Error("wry: panic in callback", "callback", name, "panic", r, "stack", string(debug.Stack()))
	}
}

// Owned is one reference to a native object that leaves this package or comes into it. Copies are the same
// reference, and Release gives it back once. For the thread of GTK only.
type Owned struct{ *owned }

type owned struct{ id ID }

// NewOwned takes over a reference that the caller owns.
func NewOwned(id ID) Owned { return Owned{&owned{id}} }

// Get returns the object, borrowed, or 0 after Release.
func (o Owned) Get() ID {
	if o.owned == nil {
		return 0
	}
	return o.id
}

// Clone returns another reference to the same object. It is empty if this one is.
func (o Owned) Clone() Owned {
	if o.Get() == 0 {
		return Owned{}
	}
	return NewOwned(sys.Ref(o.id))
}

// take hands the reference over to the caller. o is empty after that, as after Release.
func (o Owned) take() ID {
	id := o.Get()
	if id != 0 {
		o.id = 0
	}
	return id
}

// Release gives the reference back. Later calls do nothing.
func (o Owned) Release() {
	if id := o.take(); id != 0 {
		sys.Unref(id)
	}
}

// FixedContainer is a borrowed GtkFixed using wry 0.58 child geometry.
// The older wry API accepts a bare GTK pointer and reports the last allocation.
type FixedContainer uintptr

func widget(w any) ID {
	switch w := w.(type) {
	case Owned:
		return w.Get()
	case FixedContainer:
		return uintptr(w)
	case uintptr:
		return w
	}
	return 0
}

// lossy is String::from_utf8_lossy: one U+FFFD for every longest piece of a character that breaks off.
func lossy(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var out []rune
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			n = brokenLen(s)
		}
		out, s = append(out, r), s[n:]
	}
	return string(out)
}

// brokenLen is how many bytes at the start of s begin a character that does not go on as it should.
func brokenLen(s string) int {
	low, high, more := byte(0x80), byte(0xBF), 0
	switch c := s[0]; {
	case c >= 0xC2 && c <= 0xDF:
		more = 1
	case c >= 0xE0 && c <= 0xEF:
		more = 2
		if c == 0xE0 {
			low = 0xA0
		} else if c == 0xED {
			high = 0x9F
		}
	case c >= 0xF0 && c <= 0xF4:
		more = 3
		if c == 0xF0 {
			low = 0x90
		} else if c == 0xF4 {
			high = 0x8F
		}
	}
	n := 1
	for ; n <= more && n < len(s) && s[n] >= low && s[n] <= high; n++ {
		low, high = 0x80, 0xBF
	}
	return n
}
