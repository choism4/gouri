// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package webview2

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	webview2sys "github.com/choism4/gouri/internal/port/sys/webview2"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// --- Without a window ---

// The slots of the interfaces that the binding has a layout for.
func TestSlotsMatchTheBinding(t *testing.T) {
	var (
		env         webview2sys.ICoreWebView2EnvironmentVtbl
		controller  webview2sys.ICoreWebView2ControllerVtbl
		controller2 webview2sys.ICoreWebView2Controller2Vtbl
		webview     webview2sys.ICoreWebView2Vtbl
		settings    webview2sys.ICoreWebView2SettingsVtbl
		settings2   webview2sys.ICoreWebView2Settings2Vtbl
	)
	for i, c := range [][2]uintptr{
		{slotEnvironmentCreateController, unsafe.Offsetof(env.CreateCoreWebView2Controller)},
		{slotControllerSetIsVisible, unsafe.Offsetof(controller.PutIsVisible)},
		{slotControllerSetBounds, unsafe.Offsetof(controller.PutBounds)},
		{slotControllerMoveFocus, unsafe.Offsetof(controller.MoveFocus)},
		{slotControllerParentWindow, unsafe.Offsetof(controller.GetParentWindow)},
		{slotControllerNotifyPositionChanged, unsafe.Offsetof(controller.NotifyParentWindowPositionChanged)},
		{slotControllerClose, unsafe.Offsetof(controller.Close)},
		{slotControllerCoreWebView2, unsafe.Offsetof(controller.GetCoreWebView2)},
		{slotController2SetDefaultBackground, unsafe.Offsetof(controller2.PutDefaultBackgroundColor)},
		{slotWebViewSettings, unsafe.Offsetof(webview.GetSettings)},
		{slotWebViewNavigate, unsafe.Offsetof(webview.Navigate)},
		{slotWebViewNavigateToString, unsafe.Offsetof(webview.NavigateToString)},
		{slotSettingsSetIsScriptEnabled, unsafe.Offsetof(settings.PutIsScriptEnabled)},
		{slotSettingsSetIsStatusBarEnabled, unsafe.Offsetof(settings.PutIsStatusBarEnabled)},
		{slotSettingsSetAreDevToolsEnabled, unsafe.Offsetof(settings.PutAreDevToolsEnabled)},
		{slotSettings2SetUserAgent, unsafe.Offsetof(settings2.PutUserAgent)},
	} {
		if c[0]*unsafe.Sizeof(uintptr(0)) != c[1] {
			t.Errorf("row %d: slot %d, the binding has %d", i, c[0], c[1]/unsafe.Sizeof(uintptr(0)))
		}
	}
	if got, want := unsafe.Sizeof(MSG{}), unsafe.Sizeof(win32.MSG{}); got != want {
		t.Errorf("MSG has %d bytes, not %d", got, want)
	}
}

// WebView2 asks the options object like this.
func TestEnvironmentOptionsObject(t *testing.T) {
	native := newEnvironmentOptions(EnvironmentOptions{
		AdditionalBrowserArguments: "--one --two", AreBrowserExtensionsEnabled: true, Language: "ko-KR", ScrollBarStyle: 1,
		Schemes: []string{"app", "other"},
	})
	object := comObject{native}
	for i, want := range [][]any{
		{"--one --two", "ko-KR", "145.0.3800.47", int32(0)}, {int32(0)}, {int32(0)}, nil, {int32(1)}, {int32(1)}, {int32(0), int32(15)}, {int32(1)},
	} {
		face, err := object.as(optionInterfaces[i].iid)
		if err != nil {
			t.Fatalf("interface %d: %v", i, err)
		}
		for n, value := range want {
			slot := uintptr(3 + 2*n)
			switch value := value.(type) {
			case string:
				var text *uint16
				equal(t, "result", face.call(slot, uintptr(unsafe.Pointer(&text))), nil)
				equal(t, "string", win32.TakeCOMString(text), value)
				equal(t, "result", face.setString(slot+1, "new"), nil)
				equal(t, "result", face.call(slot, uintptr(unsafe.Pointer(&text))), nil)
				equal(t, "string", win32.TakeCOMString(text), "new")
				equal(t, "result", face.setString(slot+1, ""), nil)
				equal(t, "result", face.call(slot, uintptr(unsafe.Pointer(&text))), nil)
				equal(t, "null", text == nil, true)
			case int32:
				number := int32(-1)
				equal(t, "result", face.call(slot, uintptr(unsafe.Pointer(&number))), nil)
				equal(t, "number", number, value)
				equal(t, "result", face.call(slot+1, 7), nil)
				equal(t, "result", face.call(slot, uintptr(unsafe.Pointer(&number))), nil)
				equal(t, "number", number, 7)
			}
			equal(t, "null result", face.call(slot, 0) != nil, true)
		}
		if want == nil {
			count, schemes := uint32(9), uintptr(9)
			equal(t, "result", face.call(3, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&schemes))), nil)
			var names []string
			for _, address := range unsafe.Slice((*uintptr)(win32.PtrFromUintptr(schemes)), count) {
				scheme := comObject{win32.PtrFromUintptr(address)}
				var name *uint16
				equal(t, "result", scheme.call(3, uintptr(unsafe.Pointer(&name))), nil)
				names = append(names, win32.TakeCOMString(name))
				equal(t, "references", win32.ComRelease(scheme.pointer), 0)
			}
			win32.CoTaskMemFree(win32.PtrFromUintptr(schemes))
			equal(t, "schemes", names, []string{"app", "other"})
		}
		face.Release()
	}
	if _, err := object.as(iidEnvironment10); !isNoInterface(err) {
		t.Errorf("another interface: %v", err)
	}
	object.AddRef()
	equal(t, "references", win32.ComRelease(native), 1)
	equal(t, "references", win32.ComRelease(native), 0)
	equal(t, "objects", len(optionsObjects), 0)
}

func TestCompletedHandlerObject(t *testing.T) {
	var got []HRESULT
	iid := webview2sys.IIDCoreWebView2CreateCoreWebView2ControllerCompletedHandler
	handler := comObject{completedHandler(iid, func(code HRESULT, object unsafe.Pointer) HRESULT {
		if object != nil {
			panic("the handler must survive this")
		}
		got = append(got, code)
		return E_UNEXPECTED
	})}
	equal(t, "result", handler.call(3, uintptr(0x80004003), 0), error(windowsError(NativeSys{}, E_UNEXPECTED)))
	equal(t, "code", got, []HRESULT{E_POINTER})
	equal(t, "panic", handler.call(3, 0, 1) != nil, true)
	equal(t, "references", win32.ComRelease(handler.pointer), 0)
}

func TestNativeSystemCalls(t *testing.T) {
	sys := NativeSys{}
	module, _, _ := win32.ProcGetModuleHandleW.Call(0)
	equal(t, "module", sys.GetInstanceHandle(), module)
	equal(t, "Windows", sys.OsVersion().Major >= 10, true)
	if name := sys.LCIDToLocaleName(0x0412, LOCALE_ALLOW_NEUTRAL_NAMES); name != "ko-KR" {
		t.Errorf("locale %q", name)
	}
	if name := sys.LCIDToLocaleName(uint32(sys.GetUserDefaultUILanguage()), LOCALE_ALLOW_NEUTRAL_NAMES); name == "" {
		t.Error("no language")
	}
	if message := sys.ErrorMessage(E_POINTER); message == "" || strings.TrimSpace(message) != message {
		t.Errorf("message %q", message)
	}
	_, err := sys.GetClientRect(1)
	var native WindowsError
	if !errors.As(err, &native) || native.Code != errInvalidWindow {
		t.Errorf("an invalid window gives %v", err)
	}
	loader, err := webview2sys.LoadWebView2Loader()
	if err != nil {
		t.Fatal(err)
	}
	if want := os.Getenv("GOURI_WEBVIEW2_LOADER"); want != "" {
		equal(t, "loader", loader.DLLPath, want)
	}
	version, err := PlatformWebViewVersion(sys)
	if err != nil || !webview2sys.IsFourPartVersion(strings.Fields(version + " ")[0]) {
		t.Errorf("version %q, %v", version, err)
	}
	again, err := PlatformWebViewVersion(sys)
	equal(t, "again", again, version)
	equal(t, "error", err, nil)
	t.Logf("WebView2 %s, from %s, internal %v", version, loader.DLLPath, loader.IsInternal)
}

// --- With windows ---

// nativeScene is a window of the application and the attributes of a web view.
type nativeScene struct {
	t          *testing.T
	sys        NativeSys
	parent     HWND
	host       Host
	attributes wry.WebViewAttributes
	platform   wry.PlatformSpecificWebViewAttributes
}

const messageClose = WM_USER + 1

var nativeParentProc = &WndProc{Fn: func(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == messageClose {
		_ = sys.DestroyWindow(hwnd)
		return 0
	}
	return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
}}

func newNativeScene(t *testing.T) *nativeScene {
	guitest.Require(t)
	switchPriorityBoostOn(t)
	runtime.LockOSThread()    // for good: the thread ends with the test
	if !nativeApartments[t] { // a test can have several scenes
		nativeApartments[t] = true
		t.Cleanup(func() { // the last one of the test
			delete(nativeApartments, t)
			closeApartment(t)
		})
	}
	watchdog := time.AfterFunc(90*time.Second, func() { panic(t.Name() + ": WebView2 does not answer") })
	t.Cleanup(func() { watchdog.Stop() })
	s := &nativeScene{t: t, attributes: wry.DefaultWebViewAttributes(), platform: wry.DefaultPlatformSpecificWebViewAttributes()}
	s.host = Host{Sys: s.sys, Handlers: nativeHandlers{}}
	s.attributes.HTML = ptr("<p>hello")
	s.attributes.Context = wry.NewWebContext(ptr(nativeDataDirectory))
	s.parent = s.addWindow(640, 480)
	return s
}

var (
	nativeApartments = map[*testing.T]bool{}

	procOleInitialize      = win32.Ole32DLL.NewProc("OleInitialize")
	procOleUninitialize    = win32.Ole32DLL.NewProc("OleUninitialize")
	procCoGetApartmentType = win32.Ole32DLL.NewProc("CoGetApartmentType")

	procGetCurrentProcess       = win32.Kernel32DLL.NewProc("GetCurrentProcess")
	procSetProcessPriorityBoost = win32.Kernel32DLL.NewProc("SetProcessPriorityBoost")

	procGetClassNameW            = win32.User32DLL.NewProc("GetClassNameW")
	procGetWindowThreadProcessId = win32.User32DLL.NewProc("GetWindowThreadProcessId")
	procGetAncestor              = win32.User32DLL.NewProc("GetAncestor")
)

// switchPriorityBoostOn gives the process the priority boost that it has in an application. The Go
// runtime switches it off and the event loop of tao, which these tests do not have, switches
// it on. Without it WebView2 now and then loses the filters of a popup, for wry too, and the
// request goes to the network.
func switchPriorityBoostOn(t *testing.T) {
	t.Helper()
	process, _, _ := procGetCurrentProcess.Call()
	if ok, _, err := procSetProcessPriorityBoost.Call(process, 0); ok == 0 {
		t.Fatalf("SetProcessPriorityBoost: %v", err)
	}
}

// closeApartment does what doc.go asks of the owner of a thread that ends.
func closeApartment(t *testing.T) {
	t.Helper()
	for range 10 { // more than any test has OleInitialize; it does nothing without one
		_, _, _ = procOleUninitialize.Call()
	}
	for range 100 {
		var kind, qualifier int32
		r, _, _ := procCoGetApartmentType.Call(uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&qualifier)))
		if int32(r) < 0 || kind == 1 { // none, or only the multithreaded one of other threads
			return
		}
		win32.CoUninitialize()
	}
	t.Error("the apartment of the thread stays open")
}

// nativeDataDirectory is shared by the tests: the browser still has files in it open for
// a while after the last web view.
var nativeDataDirectory = func() string {
	dir, _ := os.MkdirTemp("", "gouri-webview2-*")
	return dir
}()

// addWindow makes a window with a client area of this size.
func (s *nativeScene) addWindow(width, height int32) HWND {
	class := WNDCLASSEXW{LpfnWndProc: nativeParentProc, HInstance: s.sys.GetInstanceHandle(), LpszClassName: "GOURI_W3_TEST"}
	s.sys.RegisterClassExW(&class)
	const popup = 0x80000000
	hwnd, err := s.sys.CreateWindowExW(0, class.LpszClassName, popup|WS_VISIBLE, 50, 50, width, height, 0, class.HInstance)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = s.sys.DestroyWindow(hwnd) })
	return hwnd
}

func (s *nativeScene) open(child bool) (InnerWebView, error) {
	s.t.Helper()
	create := New
	if child {
		create = NewAsChild
	}
	return create(s.host, nativeWindow(s.parent), s.attributes, s.platform)
}

func (s *nativeScene) mustOpen(child bool) InnerWebView {
	s.t.Helper()
	w, err := s.open(child)
	if err != nil {
		s.t.Fatal(err)
	}
	return w
}

func (s *nativeScene) post(hwnd HWND, msg uint32) {
	_, _, _ = win32.ProcPostMessageW.Call(hwnd, uintptr(msg), 0, 0)
}

var procPeekMessageW = win32.User32DLL.NewProc("PeekMessageW")

// pump runs the message loop for a while.
func (s *nativeScene) pump(d time.Duration) {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		for {
			var msg MSG
			const remove = 1
			if r, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, remove); r == 0 {
				break
			}
			s.sys.TranslateMessage(&msg)
			s.sys.DispatchMessageA(&msg)
		}
	}
}

func (s *nativeScene) resize(hwnd HWND, width, height int32) {
	if err := s.sys.SetWindowPos(hwnd, 0, 0, 0, width, height, SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE); err != nil {
		s.t.Error(err)
	}
}

func (s *nativeScene) size(w InnerWebView) wry.Size {
	s.t.Helper()
	bounds, err := w.Bounds()
	if err != nil {
		s.t.Error(err)
	}
	return bounds.Size
}

// checkTables destroys the parent and looks for what is left. The other tests leave things
// of their fake systems behind.
func (s *nativeScene) checkTables() {
	s.t.Helper()
	err := s.sys.DestroyWindow(s.parent) // an error if the test has destroyed it
	if win32.IsValidWindow(uintptr(s.parent)) {
		s.t.Errorf("the parent %s is left: %v", describeWindow(s.parent), err)
	}
	equal(s.t, "options left", len(optionsObjects), 0)
	for key, life := range windowLives {
		if key.sys == Sys(s.sys) {
			s.t.Errorf("window left: %s, gone %v, parent %s, DestroyWindow of it: %v", describeWindow(key.hwnd), life.gone, describeWindow(s.parent), err)
		}
	}
	for _, entry := range subclassEntries {
		equal(s.t, "box left", entry.parent.sys == Sys(s.sys), false)
	}
}

// describeWindow says what a number stands for now: the class, the thread and the parent.
func describeWindow(hwnd HWND) string {
	if !win32.IsValidWindow(uintptr(hwnd)) {
		return fmt.Sprintf("%#x (no window)", hwnd)
	}
	var class [64]uint16
	_, _, _ = procGetClassNameW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	thread, _, _ := procGetWindowThreadProcessId.Call(uintptr(hwnd), 0)
	parent, _, _ := procGetAncestor.Call(uintptr(hwnd), 1)
	return fmt.Sprintf("%#x (%s, thread %d, this is %d, below %#x)", hwnd, syscall.UTF16ToString(class[:]), thread, NativeSys{}.GetCurrentThreadId(), parent)
}

type nativeWindow HWND

func (w nativeWindow) WindowHandle() (any, error) { return HWND(w), nil }

// nativeHandlers does nothing in place of slice W4, except to fail if asked.
type nativeHandlers struct {
	attach func(WebView2) error
}

func (h nativeHandlers) AttachHandlers(_ HWND, webview WebView2, _ *wry.WebViewAttributes, _ Environment) error {
	if h.attach != nil {
		return h.attach(webview)
	}
	return nil
}
func (nativeHandlers) AttachIPCHandler(WebView2, func(wry.Request[string]), func() bool) error {
	return nil
}
func (nativeHandlers) AttachCustomProtocolHandler(WebView2, Environment, HWND, string, string, *wry.WebViewAttributes) error {
	return nil
}
func (nativeHandlers) AddScriptToExecuteOnDocumentCreated(WebView2, string, func() bool) error {
	return nil
}
func (nativeHandlers) AttachClipboardPermission(WebView2) error { return nil }
func (nativeHandlers) AttachPermissionHandler(WebView2, func(wry.PermissionKind) wry.PermissionResponse) error {
	return nil
}
func (nativeHandlers) LoadURLWithHeaders(WebView2, Environment, string, *wry.HeaderMap) error {
	return nil
}
func (nativeHandlers) LoadExtensions(WebView2, string) error { return nil }
func (nativeHandlers) AttachDragDrop(HWND, Controller, func(wry.DragDropEvent) bool) *DragDropCell {
	return nil
}

// getter calls the getter before a setter: each property has the two side by side.
func getter(t *testing.T, object comObject, setter uintptr) int32 {
	t.Helper()
	var value int32
	if err := object.call(setter-1, uintptr(unsafe.Pointer(&value))); err != nil {
		t.Errorf("getter of slot %d: %v", setter, err)
	}
	return value
}

func TestNativeSettings(t *testing.T) {
	guitest.Require(t)
	for _, on := range []bool{false, true} {
		s := newNativeScene(t)
		a, p := &s.attributes, &s.platform
		a.ZoomHotkeysEnabled, a.Devtools, a.JavaScriptDisabled = on, on, !on
		a.GeneralAutofillEnabled, a.BackForwardNavigationGesture = on, on
		p.DefaultContextMenus, p.BrowserAcceleratorKeys = on, on
		a.UserAgent = ptr("agent/1")
		a.BackgroundColor = &wry.RGBA{R: 1, G: 2, B: 3, A: 4}
		a.Incognito = on
		p.ProfileName = ptr("work")
		p.Theme = ptr(wry.ThemeDark)
		w := s.mustOpen(true)

		want := int32(0)
		if on {
			want = 1
		}
		web := w.WebView()
		defer web.Release()
		base, err := web.Get().Settings()
		if err != nil {
			t.Fatal(err)
		}
		object := base.(settings).comObject
		equal(t, "status bar", getter(t, object, slotSettingsSetIsStatusBarEnabled), 0)
		equal(t, "context menus", getter(t, object, slotSettingsSetAreContextMenusEnabled), want)
		equal(t, "zoom", getter(t, object, slotSettingsSetIsZoomControlEnabled), want)
		equal(t, "devtools", getter(t, object, slotSettingsSetAreDevToolsEnabled), want)
		equal(t, "script", getter(t, object, slotSettingsSetIsScriptEnabled), want)
		for _, c := range []struct {
			iid  win32.GUID
			slot uintptr
			want int32
		}{
			{iidSettings3, slotSettings3SetAcceleratorKeys, want},
			{iidSettings4, slotSettings4SetGeneralAutofill, want},
			{iidSettings5, slotSettings5SetPinchZoom, want},
			{iidSettings6, slotSettings6SetSwipeNavigation, want},
			{iidSettings9, slotSettings9SetNonClientRegion, 1},
		} {
			newer, err := object.as(c.iid)
			if err != nil {
				t.Errorf("slot %d: %v", c.slot, err)
				continue
			}
			equal(t, "newer setting", getter(t, newer, c.slot), c.want)
			newer.Release()
		}
		if newer, err := object.as(webview2sys.IIDCoreWebView2Settings2); err != nil {
			t.Error(err)
		} else {
			var text *uint16
			equal(t, "result", newer.call(slotSettings2SetUserAgent-1, uintptr(unsafe.Pointer(&text))), nil)
			equal(t, "user agent", win32.TakeCOMString(text), "agent/1")
			newer.Release()
		}
		base.Release()

		// Profile: name 3, private mode 4, path 5, color scheme 8.
		if newer, err := web.Get().AsWebView13(); err != nil {
			t.Error(err)
		} else {
			native, err := newer.Profile()
			if err != nil {
				t.Fatal(err)
			}
			object := native.(profile).comObject
			var text *uint16
			equal(t, "result", object.call(3, uintptr(unsafe.Pointer(&text))), nil)
			equal(t, "profile", win32.TakeCOMString(text), "work")
			equal(t, "private", getter(t, object, 5), want)
			equal(t, "theme", getter(t, object, slotProfileSetPreferredColorScheme), COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK)
			native.Release()
			newer.Release()
		}

		equal(t, "error", w.SetMemoryUsageLevel(wry.MemoryUsageLevelLow), nil)
		if newer, err := web.Get().AsWebView19(); err != nil {
			t.Error(err)
		} else {
			equal(t, "memory", getter(t, newer.(webView19).comObject, slotWebView19SetMemoryUsage), COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW)
			newer.Release()
		}

		control := w.Controller()
		newer, err := control.Get().AsController2()
		if err != nil {
			t.Fatal(err)
		}
		var color Color
		background := func() Color {
			equal(t, "result", newer.(controller2).call(slotController2SetDefaultBackground-1, uintptr(unsafe.Pointer(&color))), nil)
			return color
		}
		equal(t, "background", background(), Color{A: 255, R: 1, G: 2, B: 3})
		equal(t, "error", w.SetBackgroundColor(wry.RGBA{R: 9}), nil)
		equal(t, "transparent", background().A, 0)
		newer.Release()

		equal(t, "error", w.SetVisible(false), nil)
		equal(t, "visible", getter(t, control.Get().(controller).comObject, slotControllerSetIsVisible), 0)
		equal(t, "error", w.SetVisible(true), nil)
		equal(t, "visible", getter(t, control.Get().(controller).comObject, slotControllerSetIsVisible), 1)
		control.Release()
		_ = w.Close()
		s.checkTables()
	}
}

func TestNativeFillsItsParent(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	w := s.mustOpen(false)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 640, Height: 480}))
	s.resize(s.parent, 500, 300)
	s.pump(50 * time.Millisecond)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 500, Height: 300}))
	rect, err := s.sys.GetClientRect(w.HWND())
	equal(t, "container", rect, RECT{Right: 500, Bottom: 300})
	equal(t, "error", err, nil)

	other := s.addWindow(200, 100)
	equal(t, "error", w.Reparent(other), nil)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 200, Height: 100}))
	s.resize(s.parent, 444, 333)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 200, Height: 100}))
	s.resize(other, 210, 110)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 210, Height: 110}))
	equal(t, "error", w.Focus(), nil)

	control, web := w.Controller(), w.WebView()
	copied := w
	equal(t, "error", w.Close(), nil)
	equal(t, "error", copied.Close(), nil)
	t.Logf("after Close: controller %d, web view %d references besides this one",
		released(control.Get().(controller).pointer), released(web.Get().(webView2).pointer))
	control.Release()
	web.Release()
	s.pump(200 * time.Millisecond)
	equal(t, "container kept", win32.IsValidWindow(w.HWND()), true) // as upstream
	_ = s.sys.DestroyWindow(other)
	equal(t, "container gone", win32.IsValidWindow(w.HWND()), false)
	s.checkTables()
}

// released is the number of references without the one of the caller.
func released(object unsafe.Pointer) uint32 {
	n := win32.ComAddRef(object)
	win32.ComRelease(object)
	return n - 2
}

func TestNativeChild(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	bounds := wry.Rect{Position: tao.PhysicalPosition{X: 30, Y: 40}, Size: wry.PhysicalSize{Width: 200, Height: 100}}
	s.attributes.Bounds = &bounds
	first, second := s.mustOpen(true), s.mustOpen(true)
	got, err := first.Bounds()
	equal(t, "bounds", got, bounds)
	equal(t, "error", err, nil)
	bounds.Position, bounds.Size = tao.PhysicalPosition{X: 5, Y: 6}, wry.PhysicalSize{Width: 70, Height: 80}
	equal(t, "error", first.SetBounds(bounds), nil)
	s.pump(50 * time.Millisecond)
	got, _ = first.Bounds()
	equal(t, "bounds", got, bounds)
	control := first.Controller()
	rect, _ := control.Get().Bounds()
	equal(t, "controller", rect, RECT{Right: 70, Bottom: 80})
	parent, err := control.Get().ParentWindow()
	equal(t, "container", parent, first.HWND())
	equal(t, "error", err, nil)
	control.Release()

	_ = first.Close()
	equal(t, "container gone", win32.IsValidWindow(first.HWND()), false)
	equal(t, "the other one", win32.IsValidWindow(second.HWND()), true)
	equal(t, "error", second.SetTheme(wry.ThemeLight), nil)
	_ = s.sys.DestroyWindow(s.parent)
	equal(t, "container gone", win32.IsValidWindow(second.HWND()), false)
	_ = second.Close()
	s.checkTables()
}

// The slot of the parent in the real comctl32: see TestQuirkTwoWebViewsFillOneParent.
func TestNativeQuirkTwoWebViewsFillOneParent(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	first, second := s.mustOpen(false), s.mustOpen(false)
	s.resize(s.parent, 300, 200)
	equal(t, "first", s.size(first), wry.Size(wry.PhysicalSize{Width: 640, Height: 480}))
	equal(t, "second", s.size(second), wry.Size(wry.PhysicalSize{Width: 300, Height: 200}))
	_ = first.Close()
	s.resize(s.parent, 250, 150)
	equal(t, "second", s.size(second), wry.Size(wry.PhysicalSize{Width: 300, Height: 200}))
	_ = second.Close()
	s.checkTables()
}

// The window closes while creation waits for WebView2. The answers come later, or never.
func TestNativeCloseWhileCreating(t *testing.T) {
	guitest.Require(t)
	for _, how := range []string{"destroyed", "closing"} {
		for _, stage := range []string{"environment", "controller"} {
			for _, child := range []bool{false, true} {
				t.Run(how+"/"+stage, func(t *testing.T) {
					s := newNativeScene(t)
					var environmentOf InnerWebView
					if stage == "controller" {
						first := newNativeScene(t).mustOpen(true)
						environmentOf = first
						s.platform.Environment = first.Environment()
					}
					if how == "destroyed" {
						s.post(s.parent, messageClose)
					} else {
						asked := 0
						s.host.IsClosed = func() bool { asked++; return asked > 8 }
						for range 9 { // each one lets the wait ask again
							s.post(s.parent, WM_USER+2)
						}
					}
					w, err := s.open(child)
					if err == nil && how == "destroyed" {
						// The answer came inside the create call, before anybody read the message.
						t.Log("WebView2 was faster")
						s.pump(100 * time.Millisecond)
						equal(t, "SetVisible", w.SetVisible(true), ErrWebViewClosed)
						_ = w.Close()
						_ = environmentOf.Close()
						s.checkTables()
						return
					}
					equal(t, "error", errors.Is(err, ErrWebViewClosed), true)
					if !w.IsClosed() {
						t.Error("an open web view besides the error")
					}
					t.Logf("%v", err)
					s.pump(2 * time.Second) // the late answer
					if left, err := s.sys.GetWindow(s.parent, GW_CHILD); err == nil {
						t.Errorf("container %#x left", left)
					}
					_ = environmentOf.Close()
					s.checkTables()
				})
			}
		}
	}
}

// A creation that fails after the controller exists closes it with the last reference.
func TestNativeFailureInAHandler(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	failure := errors.New("no")
	var kept Owned[WebView2]
	s.host.Handlers = nativeHandlers{attach: func(webview WebView2) error {
		kept = Retain(webview)
		return failure
	}}
	_, err := s.open(false)
	equal(t, "error", err, failure)
	s.pump(300 * time.Millisecond)
	err = kept.Get().NavigateToString("<p>late")
	t.Logf("a web view without its controller: %v", err)
	equal(t, "closed", err != nil, true)
	kept.Release()
	container, err := s.sys.GetWindow(s.parent, GW_CHILD)
	equal(t, "container kept", container != 0 && err == nil, true) // as upstream
	_ = s.sys.DestroyWindow(s.parent)
	s.checkTables()
}

func TestNativeQuit(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	_, _, _ = win32.ProcPostQuitMessage.Call(0)
	_, err := s.open(true)
	equal(t, "error", err, error(wry.WebView2Error{Err: TaskCanceledError{}}))
	s.pump(2 * time.Second) // the answer comes late
	s.host.IsClosed = nil
	w := s.mustOpen(true) // the quit message is gone
	_ = w.Close()
}

// The class of the container belongs to a module that is gone.
func TestNativeStaleClass(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	_ = s.sys.UnregisterClassW(containerClassName, s.sys.GetInstanceHandle())
	stale := &WndProc{Fn: func(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}}
	if s.sys.RegisterClassExW(&WNDCLASSEXW{LpfnWndProc: stale, HInstance: s.sys.GetInstanceHandle(), LpszClassName: containerClassName}) == 0 {
		t.Skip("a container of another test is still open")
	}
	w := s.mustOpen(true)
	class, ok := s.sys.GetClassInfoExW(s.sys.GetInstanceHandle(), containerClassName)
	equal(t, "replaced", ok && class.LpfnWndProc == defaultWindowProc, true)
	equal(t, "style", class.Style, CS_HREDRAW|CS_VREDRAW)
	_ = w.Close()
	s.checkTables()
}

var (
	procCreateMenu  = win32.User32DLL.NewProc("CreateMenu")
	procDestroyMenu = win32.User32DLL.NewProc("DestroyMenu")
)

// numberAgain makes a window with the number of a window that is gone. The low half of a
// number is a place in a table that windows share with menus, the high half counts how
// often the place was used. Menus are made faster. It fails if another process took the place.
func (s *nativeScene) numberAgain(hwnd HWND) (HWND, bool) {
	s.t.Helper()
	equal(s.t, "still there", win32.IsValidWindow(hwnd), false)
	var others []uintptr // menus in other places
	defer func() {
		for _, menu := range others {
			_, _, _ = procDestroyMenu.Call(menu)
		}
	}()
	const popup = 0x80000000
	start := time.Now()
	for time.Since(start) < 30*time.Second && len(others) < 5000 {
		menu, _, _ := procCreateMenu.Call()
		if menu == 0 {
			break
		}
		if uint16(menu) != uint16(hwnd) {
			others = append(others, menu)
			continue
		}
		_, _, _ = procDestroyMenu.Call(menu)
		if uint16(menu>>16)+1 != uint16(hwnd>>16) {
			continue
		}
		again, err := s.sys.CreateWindowExW(0, "STATIC", popup, 0, 0, 200, 100, 0, s.sys.GetInstanceHandle())
		if err != nil {
			s.t.Fatal(err)
		}
		if again == hwnd {
			s.t.Logf("%#x again after %v", hwnd, time.Since(start))
			s.t.Cleanup(func() { _ = s.sys.DestroyWindow(again) })
			return again, true
		}
		_ = s.sys.DestroyWindow(again)
	}
	s.t.Logf("Windows has not used the number again in %v, %d other places", time.Since(start), len(others))
	return 0, false
}

const numberAttempts = 10

// A window of somebody else gets the number of the container. No operation touches it.
func TestNativeContainerNumberUsedAgain(t *testing.T) {
	guitest.Require(t)
	for _, foreign := range []bool{false, true} {
		t.Run(map[bool]string{false: "own class", true: "foreign class"}[foreign], func(t *testing.T) {
			s := newNativeScene(t)
			if foreign {
				s.foreignClass()
			}
			var w InnerWebView
			var stranger HWND
			for attempt, ok := 0, false; !ok; attempt++ {
				if attempt == numberAttempts {
					t.Skip("no number was used again")
				}
				w = s.mustOpen(true)
				_ = s.sys.DestroyWindow(w.HWND())
				if stranger, ok = s.numberAgain(w.HWND()); !ok {
					_ = w.Close()
				}
			}
			equal(t, "SetBounds", w.SetBounds(wry.DefaultRect()), ErrWebViewClosed)
			equal(t, "SetVisible", w.SetVisible(true), ErrWebViewClosed)
			equal(t, "Reparent", w.Reparent(s.parent), ErrWebViewClosed)
			equal(t, "Close", w.Close(), nil)
			equal(t, "the stranger is there", win32.IsValidWindow(stranger), true)
			rect, err := s.sys.GetClientRect(stranger)
			equal(t, "its size", rect, RECT{Right: 200, Bottom: 100})
			equal(t, "error", err, nil)
			equal(t, "it is hidden", win32.IsWindowVisible(stranger), false)
			s.checkTables()
		})
	}
}

// The next window of the application gets the number of the old parent.
func TestNativeParentNumberUsedAgain(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	var old InnerWebView
	for attempt, ok := 0, false; !ok; attempt++ {
		if attempt == numberAttempts {
			t.Skip("no number was used again")
		}
		old = s.mustOpen(false)
		gone := s.parent
		_ = s.sys.DestroyWindow(gone)
		if s.parent, ok = s.numberAgain(gone); !ok {
			_ = old.Close()
			s.parent = s.addWindow(640, 480)
		}
	}
	current := s.mustOpen(false)
	_ = old.Close()
	s.resize(s.parent, 300, 200)
	equal(t, "size", s.size(current), wry.Size(wry.PhysicalSize{Width: 300, Height: 200}))
	_ = current.Close()
	s.checkTables()
}

// The subclass of the parent has lost its box, and still reports the end for the child.
func TestNativeEndOfParentWithEmptySlot(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	fills, child := s.mustOpen(false), s.mustOpen(true)
	_ = fills.Close()
	equal(t, "watched", child.parent.watched, true)
	equal(t, "gone", child.parent.gone, false)
	equal(t, "DestroyWindow", s.sys.DestroyWindow(s.parent), nil)
	equal(t, "gone", child.parent.gone, true)
	equal(t, "FocusParent", child.FocusParent(), ErrWebViewClosed)
	_ = child.Close()
	s.checkTables()
}

// CreateWindowExW returns 0 if the window ends inside it, whatever the message, so the
// number cannot be that of another child. It also keeps the number from being used again
// until it returns. containerLife relies on the first.
func TestNativeWindowEndsInsideItsCreation(t *testing.T) {
	guitest.Require(t)
	const create, parentNotify = 0x0001, 0x0210 // WM_CREATE, WM_PARENTNOTIFY
	for _, foreign := range []bool{false, true} {
		for _, c := range []struct {
			name string
			msg  uint32
		}{{"WM_NCCREATE", WM_NCCREATE}, {"WM_CREATE", create}, {"WM_SIZE", WM_SIZE}, {"WM_PARENTNOTIFY", parentNotify}} {
			t.Run(map[bool]string{false: "own class", true: "foreign class"}[foreign]+"/"+c.name, func(t *testing.T) {
				s := newNativeScene(t)
				module := s.sys.GetInstanceHandle()
				if foreign {
					s.foreignClass()
				} else {
					_ = s.sys.UnregisterClassW(containerClassName, module)
					class := WNDCLASSEXW{LpfnWndProc: defaultWindowProc, HInstance: module, LpszClassName: containerClassName}
					equal(t, "registered", s.sys.RegisterClassExW(&class) != 0, true)
				}
				class, _ := s.sys.GetClassInfoExW(module, containerClassName)

				armed := false
				var ended, other HWND
				var again, places int
				destroy := func(hwnd HWND) {
					armed, ended = false, hwnd
					equal(t, "DestroyWindow", s.sys.DestroyWindow(hwnd), nil)
					equal(t, "still a window", win32.IsValidWindow(hwnd), false)
					var err error
					other, err = s.sys.CreateWindowExW(0, containerClassName, WS_CHILD, 5, 6, 70, 80, s.parent, module)
					equal(t, "another child", err, nil)
					t.Cleanup(func() { _ = s.sys.DestroyWindow(other) })
					var menus []uintptr
					for places = 0; places < 3000; places++ {
						menu, _, _ := procCreateMenu.Call()
						if menu == 0 {
							break
						}
						menus = append(menus, menu)
						if uint16(menu) == uint16(hwnd) {
							again++
						}
					}
					for _, menu := range menus {
						_, _, _ = procDestroyMenu.Call(menu)
					}
				}
				hook := func(proc *WndProc) {
					fn := proc.Fn
					t.Cleanup(func() { proc.Fn = fn })
					proc.Fn = func(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
						result := fn(sys, hwnd, msg, wparam, lparam)
						if armed && msg == c.msg {
							if msg == parentNotify {
								if uint16(wparam) == create {
									destroy(lparam)
								}
							} else {
								destroy(hwnd)
							}
						}
						return result
					}
				}
				hook(class.LpfnWndProc)
				if c.msg == parentNotify {
					hook(nativeParentProc)
				}

				armed = true
				hwnd, err := s.sys.CreateWindowExW(0, containerClassName, WS_CHILD|WS_VISIBLE, 0, 0, 100, 90, s.parent, module)
				t.Logf("CreateWindowExW returned %#x, %v; destroyed %#x, the other child is %#x, its place came %d times in %d menus",
					hwnd, err, ended, other, again, places)
				equal(t, "destroyed", ended != 0, true)
				equal(t, "result", hwnd, 0)
				equal(t, "error", err != nil, true)
				equal(t, "the other child has the number", other == ended, false)
				equal(t, "place used again", again, 0)
				_ = s.sys.DestroyWindow(other)

				armed, ended = true, 0
				_, err = s.open(true)
				t.Logf("web view: %v", err)
				equal(t, "destroyed", ended != 0, true)
				equal(t, "error", err != nil, true)
				equal(t, "the other child is there", win32.IsValidWindow(other), true)
				rect, _ := s.sys.GetClientRect(other)
				equal(t, "its size", rect, RECT{Right: 70, Bottom: 80})
				equal(t, "it is visible", s.style(other)&WS_VISIBLE != 0, false)
				s.checkTables()
			})
		}
	}
}

func (s *nativeScene) style(hwnd HWND) uint32 {
	index := int32(-16) // GWL_STYLE
	style, _, _ := win32.User32DLL.NewProc("GetWindowLongW").Call(hwnd, uintptr(index))
	return uint32(style)
}

// foreignClass makes another module the owner of the class, with a window that uses it.
func (s *nativeScene) foreignClass() {
	s.t.Helper()
	module := s.sys.GetInstanceHandle()
	_ = s.sys.UnregisterClassW(containerClassName, module)
	foreign := &WndProc{Fn: func(sys Sys, hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
		return sys.DefWindowProcW(hwnd, msg, wparam, lparam)
	}}
	if s.sys.RegisterClassExW(&WNDCLASSEXW{LpfnWndProc: foreign, HInstance: module, LpszClassName: containerClassName}) == 0 {
		s.t.Skip("a container of another test is still open")
	}
	user, err := s.sys.CreateWindowExW(0, containerClassName, WS_CHILD, 0, 0, 1, 1, s.parent, module)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() {
		_ = s.sys.DestroyWindow(user)
		_ = s.sys.UnregisterClassW(containerClassName, module)
	})
}

// Windows refuses subclasses on a parent of another thread. The web view works, and does
// not follow the parent, as upstream.
func TestNativeParentOfAnotherThread(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	made, end, ended := make(chan HWND), make(chan struct{}), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer close(ended)
		other := &nativeScene{t: t}
		const popup = 0x80000000
		hwnd, err := s.sys.CreateWindowExW(0, "STATIC", popup|WS_VISIBLE, 0, 0, 300, 200, 0, s.sys.GetInstanceHandle())
		if err != nil {
			t.Error(err)
		}
		made <- hwnd
		for {
			select {
			case <-end:
				_ = s.sys.DestroyWindow(hwnd)
				return
			default:
				other.pump(5 * time.Millisecond)
			}
		}
	}()
	s.parent = <-made
	w := s.mustOpen(false)
	equal(t, "watched", w.parent.watched, false)
	equal(t, "size", s.size(w), wry.Size(wry.PhysicalSize{Width: 300, Height: 200}))
	equal(t, "FocusParent", w.FocusParent(), nil)
	close(end)
	for alive := true; alive; {
		select {
		case <-ended:
			alive = false
		default:
			s.pump(time.Millisecond)
		}
	}
	// Windows lets this thread destroy the container, when it gets to its messages.
	t.Logf("container gone at once: %v", w.container.gone)
	equal(t, "FocusParent", w.FocusParent(), ErrWebViewClosed)
	// A container that is still there at the end would fail every later test.
	for range 500 {
		if s.pump(10 * time.Millisecond); w.container.gone {
			break
		}
	}
	equal(t, "container gone", w.container.gone, true)
	equal(t, "FocusParent", w.FocusParent(), ErrWebViewClosed)
	_ = w.Close()
	if !w.container.gone {
		_ = s.sys.DestroyWindow(w.container.hwnd)
	}
	s.checkTables()
}

// Run alone in a fresh process without Evergreen or WebView2Loader.dll.
func TestFixedOnlyRuntime(t *testing.T) {
	dir, want := os.Getenv("GOURI_TEST_FIXED_DIR"), os.Getenv("GOURI_TEST_FIXED_VERSION")
	if dir == "" || want == "" {
		t.Skip("requires a fixed WebView2 distribution")
	}
	t.Setenv("WEBVIEW2_BROWSER_EXECUTABLE_FOLDER", dir)
	got, err := PlatformWebViewVersion(NativeSys{})
	if err != nil || got != want {
		t.Fatalf("got %q, %v, want %q", got, err, want)
	}
}
