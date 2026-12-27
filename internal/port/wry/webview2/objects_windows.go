// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// The interface pointers of WebView2. Each type is one pointer. The slots count from the
// start of the vtable, with the three of IUnknown.

//go:build windows

package webview2

import (
	"runtime"
	"unsafe"

	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
)

const (
	slotEnvironmentCreateController = 3

	slotEnvironment10CreateControllerOptions     = 20
	slotEnvironment10CreateControllerWithOptions = 21

	slotControllerOptionsSetProfileName            = 4
	slotControllerOptionsSetIsInPrivateModeEnabled = 6
	slotControllerOptions3SetDefaultBackground     = 10

	slotControllerSetIsVisible          = 4
	slotControllerBounds                = 5
	slotControllerSetBounds             = 6
	slotControllerMoveFocus             = 12
	slotControllerParentWindow          = 21
	slotControllerNotifyPositionChanged = 23
	slotControllerClose                 = 24
	slotControllerCoreWebView2          = 25
	slotController2SetDefaultBackground = 27

	slotWebViewSettings           = 3
	slotWebViewNavigate           = 5
	slotWebViewNavigateToString   = 6
	slotWebViewOpenDevToolsWindow = 51
	slotWebView13Profile          = 105
	slotWebView19SetMemoryUsage   = 120

	slotProfileName                    = 3
	slotProfileSetPreferredColorScheme = 9

	slotSettingsSetIsScriptEnabled        = 4
	slotSettingsSetIsStatusBarEnabled     = 10
	slotSettingsSetAreDevToolsEnabled     = 12
	slotSettingsSetAreContextMenusEnabled = 14
	slotSettingsSetIsZoomControlEnabled   = 18
	slotSettings2SetUserAgent             = 22
	slotSettings3SetAcceleratorKeys       = 24
	slotSettings4SetGeneralAutofill       = 28
	slotSettings5SetPinchZoom             = 30
	slotSettings6SetSwipeNavigation       = 32
	slotSettings9SetNonClientRegion       = 38
)

var (
	iidEnvironment10      = win32.MustParseGUID("{EE0EB9DF-6F12-46CE-B53F-3F47B9C928E0}")
	iidControllerOptions3 = win32.MustParseGUID("{B32B191A-8998-57CA-B7CB-E04617E4CE4A}")
	iidWebView13          = win32.MustParseGUID("{F75F09A8-667E-4983-88D6-C8773F315E84}")
	iidWebView19          = win32.MustParseGUID("{6921F954-79B0-437F-A997-C85811897C68}")
	iidSettings3          = win32.MustParseGUID("{FDB5AB74-AF33-4854-84F0-0A631DEB5EBA}")
	iidSettings4          = win32.MustParseGUID("{CB56846C-4168-4D53-B04F-03B6D6796FF2}")
	iidSettings5          = win32.MustParseGUID("{183E7052-1D03-43A0-AB99-98E043B66B39}")
	iidSettings6          = win32.MustParseGUID("{11CB3ACD-9BC8-43B8-83BF-F40753714F87}")
	iidSettings9          = win32.MustParseGUID("{0528A73B-E92D-49F4-927A-E547DDDAA37D}")
)

// comObject is an interface pointer. It is never nil.
type comObject struct{ pointer unsafe.Pointer }

func (o comObject) AddRef()  { win32.ComAddRef(o.pointer) }
func (o comObject) Release() { win32.ComRelease(o.pointer) }

// Pointer is the interface pointer, borrowed. Upstream gives the users of the crate the object with all
// methods of WebView2; here they call what is missing themselves.
func (o comObject) Pointer() unsafe.Pointer { return o.pointer }

// call calls the method in the slot. The memory the arguments point to is moved to the
// heap: the stack can move while a message or a handler runs inside the call.
//
//go:uintptrescapes
//go:noinline
func (o comObject) call(slot uintptr, args ...uintptr) error {
	r, _, _ := win32.ComSyscall(o.method(slot), append([]uintptr{uintptr(o.pointer)}, args...)...)
	return NativeSys{}.check(HRESULT(r))
}

func (o comObject) method(slot uintptr) uintptr {
	vtable := *(*unsafe.Pointer)(o.pointer)
	return *(*uintptr)(unsafe.Add(vtable, slot*unsafe.Sizeof(slot)))
}

// object calls a method that returns an interface pointer. Like the windows crate, it
// makes an error with the code zero of a null pointer.
func (o comObject) object(slot uintptr) (comObject, error) {
	var out unsafe.Pointer
	if err := o.call(slot, uintptr(unsafe.Pointer(&out))); err != nil {
		return comObject{}, err
	}
	return notNil(out)
}

func notNil(pointer unsafe.Pointer) (comObject, error) {
	if pointer == nil {
		return comObject{}, WindowsError{}
	}
	return comObject{pointer}, nil
}

// as is Interface::cast.
func (o comObject) as(iid win32.GUID) (comObject, error) {
	var out unsafe.Pointer
	if err := o.call(0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&out))); err != nil {
		return comObject{}, err
	}
	return notNil(out)
}

func (o comObject) setBool(slot uintptr, value bool) error {
	var native uintptr
	if value {
		native = 1
	}
	return o.call(slot, native)
}

func (o comObject) setString(slot uintptr, value string) error {
	return o.call(slot, uintptr(unsafe.Pointer(wide(value))))
}

// setColor passes the four bytes in one register, on amd64 and on arm64.
func (o comObject) setColor(slot uintptr, color Color) error {
	return o.call(slot, webview2sys.COREWEBVIEW2_COLOR(color).Pack())
}

// --- Environment ---

type environment struct{ comObject }

func (e environment) AsEnvironment10() (Environment10, bool) {
	object, err := e.as(iidEnvironment10)
	return environment10{object}, err == nil
}

func (e environment) CreateCoreWebView2Controller(hwnd HWND, completed ControllerCompleted) error {
	handler := controllerHandler(completed)
	defer win32.ComRelease(handler)
	return e.call(slotEnvironmentCreateController, hwnd, uintptr(handler))
}

type environment10 struct{ comObject }

func (e environment10) CreateCoreWebView2ControllerOptions() (ControllerOptions, error) {
	object, err := e.object(slotEnvironment10CreateControllerOptions)
	return controllerOptions{object}, err
}

func (e environment10) CreateCoreWebView2ControllerWithOptions(hwnd HWND, options ControllerOptions, completed ControllerCompleted) error {
	handler := controllerHandler(completed)
	defer win32.ComRelease(handler)
	return e.call(slotEnvironment10CreateControllerWithOptions, hwnd, uintptr(options.(controllerOptions).pointer), uintptr(handler))
}

func controllerHandler(completed ControllerCompleted) unsafe.Pointer {
	return completedHandler(webview2sys.IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler,
		func(code HRESULT, object unsafe.Pointer) HRESULT {
			if object == nil {
				return completed(code, nil)
			}
			return completed(code, controller{comObject{object}})
		})
}

type controllerOptions struct{ comObject }

func (o controllerOptions) AsControllerOptions3() (ControllerOptions3, bool) {
	object, err := o.as(iidControllerOptions3)
	return controllerOptions3{object}, err == nil
}

func (o controllerOptions) SetIsInPrivateModeEnabled(enabled bool) error {
	return o.setBool(slotControllerOptionsSetIsInPrivateModeEnabled, enabled)
}

func (o controllerOptions) SetProfileName(name string) error {
	return o.setString(slotControllerOptionsSetProfileName, name)
}

type controllerOptions3 struct{ comObject }

func (o controllerOptions3) SetDefaultBackgroundColor(color Color) error {
	return o.setColor(slotControllerOptions3SetDefaultBackground, color)
}

// --- Controller ---

type controller struct{ comObject }

func (c controller) Close() error { return c.call(slotControllerClose) }

func (c controller) CoreWebView2() (WebView2, error) {
	object, err := c.object(slotControllerCoreWebView2)
	return webView2{object}, err
}

func (c controller) AsController2() (Controller2, error) {
	object, err := c.as(webview2sys.IIDCoreWebView2Controller2)
	return controller2{object}, err
}

func (c controller) Bounds() (RECT, error) {
	var rect RECT
	err := c.call(slotControllerBounds, uintptr(unsafe.Pointer(&rect)))
	return rect, err
}

// SetBounds passes the RECT by value: two registers on arm64, a pointer on amd64.
func (c controller) SetBounds(rect RECT) error {
	if runtime.GOARCH == "arm64" {
		words := *(*[2]uint64)(unsafe.Pointer(&rect))
		return c.call(slotControllerSetBounds, uintptr(words[0]), uintptr(words[1]))
	}
	return c.call(slotControllerSetBounds, uintptr(unsafe.Pointer(&rect)))
}

func (c controller) ParentWindow() (HWND, error) {
	var hwnd HWND
	err := c.call(slotControllerParentWindow, uintptr(unsafe.Pointer(&hwnd)))
	return hwnd, err
}

func (c controller) SetIsVisible(visible bool) error {
	return c.setBool(slotControllerSetIsVisible, visible)
}

func (c controller) MoveFocus(reason int32) error {
	return c.call(slotControllerMoveFocus, uintptr(reason))
}

func (c controller) NotifyParentWindowPositionChanged() error {
	return c.call(slotControllerNotifyPositionChanged)
}

type controller2 struct{ comObject }

func (c controller2) SetDefaultBackgroundColor(color Color) error {
	return c.setColor(slotController2SetDefaultBackground, color)
}

// --- Web view ---

type webView2 struct{ comObject }

func (w webView2) Settings() (Settings, error) {
	object, err := w.object(slotWebViewSettings)
	return settings{object}, err
}

func (w webView2) Navigate(uri string) error { return w.setString(slotWebViewNavigate, uri) }

func (w webView2) NavigateToString(html string) error {
	return w.setString(slotWebViewNavigateToString, html)
}

func (w webView2) OpenDevToolsWindow() error { return w.call(slotWebViewOpenDevToolsWindow) }

func (w webView2) AsWebView13() (WebView13, error) {
	object, err := w.as(iidWebView13)
	return webView13{object}, err
}

func (w webView2) AsWebView19() (WebView19, error) {
	object, err := w.as(iidWebView19)
	return webView19{object}, err
}

type webView13 struct{ comObject }

func (w webView13) Profile() (Profile, error) {
	object, err := w.object(slotWebView13Profile)
	return profile{object}, err
}

type webView19 struct{ comObject }

func (w webView19) SetMemoryUsageTargetLevel(level int32) error {
	return w.call(slotWebView19SetMemoryUsage, uintptr(level))
}

type profile struct{ comObject }

func (p profile) ProfileName() (string, error) { return p.string(slotProfileName) }

func (p profile) SetPreferredColorScheme(scheme int32) error {
	return p.call(slotProfileSetPreferredColorScheme, uintptr(scheme))
}

// --- Settings ---

type settings struct{ comObject }

func (s settings) SetIsStatusBarEnabled(enabled bool) error {
	return s.setBool(slotSettingsSetIsStatusBarEnabled, enabled)
}

func (s settings) SetAreDefaultContextMenusEnabled(enabled bool) error {
	return s.setBool(slotSettingsSetAreContextMenusEnabled, enabled)
}

func (s settings) SetIsZoomControlEnabled(enabled bool) error {
	return s.setBool(slotSettingsSetIsZoomControlEnabled, enabled)
}

func (s settings) SetAreDevToolsEnabled(enabled bool) error {
	return s.setBool(slotSettingsSetAreDevToolsEnabled, enabled)
}

func (s settings) SetIsScriptEnabled(enabled bool) error {
	return s.setBool(slotSettingsSetIsScriptEnabled, enabled)
}

func (s settings) AsSettings2() (Settings2, bool) {
	object, err := s.as(webview2sys.IIDCoreWebView2Settings2)
	return settings2{object}, err == nil
}

func (s settings) AsSettings3() (Settings3, bool) {
	object, err := s.as(iidSettings3)
	return settings3{object}, err == nil
}

func (s settings) AsSettings4() (Settings4, bool) {
	object, err := s.as(iidSettings4)
	return settings4{object}, err == nil
}

func (s settings) AsSettings5() (Settings5, bool) {
	object, err := s.as(iidSettings5)
	return settings5{object}, err == nil
}

func (s settings) AsSettings6() (Settings6, bool) {
	object, err := s.as(iidSettings6)
	return settings6{object}, err == nil
}

func (s settings) AsSettings9() (Settings9, bool) {
	object, err := s.as(iidSettings9)
	return settings9{object}, err == nil
}

type (
	settings2 struct{ comObject }
	settings3 struct{ comObject }
	settings4 struct{ comObject }
	settings5 struct{ comObject }
	settings6 struct{ comObject }
	settings9 struct{ comObject }
)

func (s settings2) SetUserAgent(userAgent string) error {
	return s.setString(slotSettings2SetUserAgent, userAgent)
}

func (s settings3) SetAreBrowserAcceleratorKeysEnabled(enabled bool) error {
	return s.setBool(slotSettings3SetAcceleratorKeys, enabled)
}

func (s settings4) SetIsGeneralAutofillEnabled(enabled bool) error {
	return s.setBool(slotSettings4SetGeneralAutofill, enabled)
}

func (s settings5) SetIsPinchZoomEnabled(enabled bool) error {
	return s.setBool(slotSettings5SetPinchZoom, enabled)
}

func (s settings6) SetIsSwipeNavigationEnabled(enabled bool) error {
	return s.setBool(slotSettings6SetSwipeNavigation, enabled)
}

func (s settings9) SetIsNonClientRegionSupportEnabled(enabled bool) error {
	return s.setBool(slotSettings9SetNonClientRegion, enabled)
}
