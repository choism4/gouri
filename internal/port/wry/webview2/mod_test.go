// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"errors"
	"reflect"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

func strPtr(s string) *string { return &s }

func TestNewExactCallOrderAndClose(t *testing.T) {
	sys := newFakeSys()
	attrs := wry.NewWebViewAttributes(true)
	attrs.URL = strPtr("https://example.com")
	attrs.UserAgent = strPtr("CustomUA/1.0")
	attrs.ID = strPtr("main")
	bg := wry.RGBA{R: 10, G: 20, B: 30, A: 128}
	attrs.BackgroundColor = &bg
	attrs.Autoplay = true
	attrs.ZoomHotkeysEnabled = true
	attrs.ProxyConfig = wry.ProxyConfigHTTP{Endpoint: wry.ProxyEndpoint{Host: "127.0.0.1", Port: "8080"}}
	pl := wry.DefaultPlatformSpecificWebViewAttributes()
	theme := wry.ThemeDark
	pl.Theme = &theme
	pl.BrowserAcceleratorKeys = false
	pl.ScrollBarStyle = wry.ScrollBarStyleFluentOverlay
	pl.ProfileName = strPtr("work")

	var hookOrder []string
	hooks := &W4Hooks{
		AttachHandlers: func(_ HWND, _ WebView2, _ Environment, _ *wry.WebViewAttributes, _ *wry.PlatformSpecificWebViewAttributes, id string) error {
			hookOrder = append(hookOrder, "AttachHandlers:"+id)
			return nil
		},
		AttachDragDrop: func(_ HWND, _ Controller, _ any) (func(), error) {
			hookOrder = append(hookOrder, "AttachDragDrop")
			return func() {
				hookOrder = append(hookOrder, "ReleaseDragDrop")
			}, nil
		},
	}
	attrs.DragDropHandler = func(wry.DragDropEvent) bool { return true }

	wv, err := New(sys, fakeHandle{raw: HWND(42)}, attrs, pl, hooks)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	containerHWND := wv.HWND()
	defer func() {
		if !wv.IsClosed() {
			wv.Close()
		}
	}()

	wantOrder := []string{
		"CoInitializeEx",
		"GetInstanceHandle",
		"RegisterClassExW",
		"GetDpiForWindow",
		"GetClientRect",
		"CreateWindowExW",
		"SetWindowPos",
		"NewEnvironmentOptions",
		"SetAdditionalBrowserArguments",
		"SetAreBrowserExtensionsEnabled",
		"GetUserDefaultUILanguage",
		"LCIDToLocaleName",
		"SetLanguage",
		"SetScrollBarStyle",
		"CreateCoreWebView2EnvironmentWithOptions",
		"WaitWithPump(env)",
		"CreateCoreWebView2ControllerOptions",
		"CtrlOpts3.SetDefaultBackgroundColor",
		"SetIsInPrivateModeEnabled",
		"SetProfileName",
		"CreateCoreWebView2ControllerWithOptions",
		"WaitWithPump(ctrl)",
		"Controller.CoreWebView2",
		"WebView2.AsWebView13",
		"WebView13.Profile",
		"Profile.SetPreferredColorScheme",
		"Controller.AsController2",
		"Controller2.SetDefaultBackgroundColor",
		"WebView2.Settings",
		"SetIsStatusBarEnabled(false)",
		"SetAreDefaultContextMenusEnabled(true)",
		"SetIsZoomControlEnabled(true)",
		"SetAreDevToolsEnabled(true)",
		"SetIsScriptEnabled(true)",
		"SetUserAgent(CustomUA/1.0)",
		"SetAreBrowserAcceleratorKeysEnabled(false)",
		"SetIsGeneralAutofillEnabled(true)",
		"SetIsPinchZoomEnabled(true)",
		"SetIsSwipeNavigationEnabled(false)",
		"SetIsNonClientRegionSupportEnabled(true)",
		"WebView2.Navigate",
		"SetWindowSubclass",
		"Controller.SetIsVisible",
		"Controller.MoveFocus",
		"GetClientRect",
		"Controller.SetBounds",
		"SetWindowPos",
	}
	if !reflect.DeepEqual(sys.calls, wantOrder) {
		t.Fatalf("call order mismatch:\n got: %v\nwant: %v", sys.calls, wantOrder)
	}

	if sys.lastBrowserArgs != "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection --autoplay-policy=no-user-gesture-required --proxy-server=http://127.0.0.1:8080" {
		t.Fatalf("unexpected browser args: %q", sys.lastBrowserArgs)
	}
	if sys.lastScrollBar != COREWEBVIEW2_SCROLLBAR_STYLE_FLUENT_OVERLAY {
		t.Fatalf("unexpected scrollbar style: %d", sys.lastScrollBar)
	}
	if sys.lastOptsBG == nil || *sys.lastOptsBG != (Color{R: 10, G: 20, B: 30, A: 255}) {
		t.Fatalf("unexpected opts background color: %+v", sys.lastOptsBG)
	}
	if sys.lastCtrlBG == nil || *sys.lastCtrlBG != (Color{R: 10, G: 20, B: 30, A: 255}) {
		t.Fatalf("unexpected ctrl background color: %+v", sys.lastCtrlBG)
	}
	if sys.lastTheme != COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK {
		t.Fatalf("unexpected theme: %d", sys.lastTheme)
	}
	if sys.lastProfileName != "work" {
		t.Fatalf("unexpected profile name: %q", sys.lastProfileName)
	}
	if wv.ID() != "main" {
		t.Fatalf("unexpected id: %q", wv.ID())
	}

	// Close runs drag-drop release before Controller.Close, then detaches parent subclass.
	sys.calls = nil
	wv.Close()
	wv.Close() // double close is a no-op
	if sys.ctrlClosed != 1 {
		t.Fatalf("expected controller.Close once, got %d", sys.ctrlClosed)
	}
	if !reflect.DeepEqual(hookOrder, []string{"AttachHandlers:main", "AttachDragDrop", "ReleaseDragDrop"}) {
		t.Fatalf("unexpected hookOrder: %v", hookOrder)
	}
	wantClose := []string{
		"Controller.Close",
		"SendMessageW(1125)",
		"RemoveWindowSubclass",
		"DefSubclassProc",
		"RemoveWindowSubclass",
	}
	if !reflect.DeepEqual(sys.calls, wantClose) {
		t.Fatalf("close order mismatch:\n got: %v\nwant: %v", sys.calls, wantClose)
	}
	sys.assertNoLeaksAllowParentOwned(t, containerHWND)
}

func TestNewAsChildOrderAndClose(t *testing.T) {
	sys := newFakeSys()
	sys.dpiForWin = 192 // 2.0 scale
	attrs := wry.DefaultWebViewAttributes()
	attrs.Bounds = &wry.Rect{
		Position: tao.LogicalPosition{X: 10.4, Y: 20.6},
		Size:     wry.LogicalSize{Width: 100, Height: 50},
	}
	attrs.ProxyConfig = wry.ProxyConfigSocks5{Endpoint: wry.ProxyEndpoint{Host: "127.0.0.1", Port: "1080"}}
	attrs.Autoplay = false
	attrs.HTML = strPtr("<h1>hi</h1>")
	attrs.Visible = false
	attrs.Focused = false
	pl := wry.DefaultPlatformSpecificWebViewAttributes()

	wv, err := NewAsChild(sys, fakeHandle{raw: HWND(99)}, attrs, pl, nil)
	if err != nil {
		t.Fatalf("NewAsChild failed: %v", err)
	}
	// Initial container HWND uses physical position & size at 2.0 scale (21, 41, 200, 100).
	if sys.lastWindowStyles != (WS_CHILD | WS_CLIPCHILDREN) {
		t.Fatalf("unexpected child styles: %#x", sys.lastWindowStyles)
	}
	if sys.lastBounds != (RECT{Left: 0, Top: 0, Right: 200, Bottom: 100}) {
		t.Fatalf("unexpected controller bounds: %+v", sys.lastBounds)
	}
	if sys.lastWindowPos != [4]int32{21, 41, 200, 100} {
		t.Fatalf("unexpected window pos: %+v", sys.lastWindowPos)
	}
	if sys.lastBrowserArgs != "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection --proxy-server=socks5://127.0.0.1:1080" {
		t.Fatalf("unexpected browser args: %q", sys.lastBrowserArgs)
	}
	if sys.lastNavHTML != "<h1>hi</h1>" {
		t.Fatalf("unexpected HTML: %q", sys.lastNavHTML)
	}
	if len(sys.subclasses) != 0 {
		t.Fatalf("child webview must not subclass parent")
	}

	sys.calls = nil
	wv.Close()
	wantClose := []string{"Controller.Close", "DestroyWindow"}
	if !reflect.DeepEqual(sys.calls, wantClose) {
		t.Fatalf("child close order mismatch: got %v want %v", sys.calls, wantClose)
	}
	sys.assertNoLeaks(t)
}

func TestFailureOfEveryNativeCallCleansUp(t *testing.T) {
	ops := []string{
		"CreateWindowExW",
		"SetWindowPos",
		"NewEnvironmentOptions",
		"SetAdditionalBrowserArguments",
		"SetAreBrowserExtensionsEnabled",
		"SetLanguage",
		"SetScrollBarStyle",
		"CreateCoreWebView2EnvironmentWithOptions",
		"WaitWithPump(env)",
		"CreateCoreWebView2ControllerOptions",
		"CtrlOpts3.SetDefaultBackgroundColor",
		"SetIsInPrivateModeEnabled",
		"SetProfileName",
		"CreateCoreWebView2ControllerWithOptions",
		"WaitWithPump(ctrl)",
		"Controller.CoreWebView2",
		"WebView2.AsWebView13",
		"WebView13.Profile",
		"Profile.SetPreferredColorScheme",
		"Controller.AsController2",
		"Controller2.SetDefaultBackgroundColor",
		"WebView2.Settings",
		"SetIsStatusBarEnabled(false)",
		"SetAreDefaultContextMenusEnabled(true)",
		"SetIsZoomControlEnabled(true)",
		"SetAreDevToolsEnabled(true)",
		"SetIsScriptEnabled(true)",
		"SetUserAgent(UA)",
		"SetAreBrowserAcceleratorKeysEnabled(false)",
		"SetIsGeneralAutofillEnabled(true)",
		"SetIsPinchZoomEnabled(true)",
		"SetIsSwipeNavigationEnabled(false)",
		"SetIsNonClientRegionSupportEnabled(true)",
		"WebView2.Navigate",
		"Controller.SetIsVisible",
		"Controller.SetBounds",
	}

	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			sys := newFakeSys()
			sys.fail[op] = errors.New("boom:" + op)
			attrs := wry.NewWebViewAttributes(true)
			attrs.URL = strPtr("https://example.com")
			attrs.UserAgent = strPtr("UA")
			attrs.ZoomHotkeysEnabled = true
			bg := wry.RGBA{R: 1, G: 2, B: 3, A: 255}
			attrs.BackgroundColor = &bg
			pl := wry.DefaultPlatformSpecificWebViewAttributes()
			th := wry.ThemeLight
			pl.Theme = &th
			pl.BrowserAcceleratorKeys = false
			pl.ProfileName = strPtr("p")

			wv, err := New(sys, fakeHandle{raw: HWND(10)}, attrs, pl, nil)
			if err == nil {
				wv.Close()
				t.Fatalf("expected failure when %s fails", op)
			}
			sys.assertNoLeaks(t)
		})
	}
}

func TestEnvAndControllerErrorsAndNilPointers(t *testing.T) {
	t.Run("env_hr_error", func(t *testing.T) {
		sys := newFakeSys()
		sys.envHR = E_UNEXPECTED
		_, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err == nil {
			t.Fatal("expected error")
		}
		sys.assertNoLeaks(t)
	})
	t.Run("env_nil_pointer", func(t *testing.T) {
		sys := newFakeSys()
		sys.nilEnv = true
		_, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if !errors.Is(err, ErrNilEnvironment) {
			t.Fatalf("want ErrNilEnvironment, got %v", err)
		}
		sys.assertNoLeaks(t)
	})
	t.Run("ctrl_hr_error", func(t *testing.T) {
		sys := newFakeSys()
		sys.ctrlHR = E_UNEXPECTED
		_, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err == nil {
			t.Fatal("expected error")
		}
		sys.assertNoLeaks(t)
	})
	t.Run("ctrl_nil_pointer", func(t *testing.T) {
		sys := newFakeSys()
		sys.nilCtrl = true
		_, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if !errors.Is(err, ErrNilController) {
			t.Fatalf("want ErrNilController, got %v", err)
		}
		sys.assertNoLeaks(t)
	})
	t.Run("unsupported_handle", func(t *testing.T) {
		sys := newFakeSys()
		_, err := New(sys, fakeHandle{raw: "not-an-hwnd"}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if !errors.Is(err, ErrUnsupportedWindowHandle) {
			t.Fatalf("want ErrUnsupportedWindowHandle, got %v", err)
		}
		_, err = NewAsChild(sys, nil, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if !errors.Is(err, ErrUnsupportedWindowHandle) {
			t.Fatalf("want ErrUnsupportedWindowHandle, got %v", err)
		}
	})
}

func TestCloseInsideEveryReentrantOperationDuringBuild(t *testing.T) {
	reentrantOps := []string{
		"CoInitializeEx",
		"CreateWindowExW",
		"SetWindowPos",
		"WaitWithPump(env)",
		"WaitWithPump(ctrl)",
		"WebView2.Navigate",
		"Controller.SetIsVisible",
		"Controller.MoveFocus",
	}

	for _, op := range reentrantOps {
		t.Run(op, func(t *testing.T) {
			sys := newFakeSys()
			closed := false
			sys.on[op] = func() { closed = true }
			attrs := wry.DefaultWebViewAttributes()
			attrs.URL = strPtr("https://example.com")
			hooks := &W4Hooks{
				IsClosed: func() bool { return closed },
			}
			wv, err := New(sys, fakeHandle{raw: HWND(10)}, attrs, wry.DefaultPlatformSpecificWebViewAttributes(), hooks)
			if !errors.Is(err, ErrWebViewClosed) {
				if wv != nil {
					wv.Close()
				}
				t.Fatalf("op=%s: want ErrWebViewClosed, got %v", op, err)
			}
			sys.assertNoLeaks(t)
		})
	}
}

func TestCloseInsideRuntimeOperations(t *testing.T) {
	t.Run("SetBoundsInner_closes_in_SetBounds", func(t *testing.T) {
		sys := newFakeSys()
		wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err != nil {
			t.Fatal(err)
		}
		sys.calls = nil
		hwnd := wv.HWND()
		sys.on["Controller.SetBounds"] = func() { wv.Close() }
		err = wv.SetBoundsInner(dpi.PhysicalSizeI32{Width: 100, Height: 100}, dpi.PhysicalPosition{X: 0, Y: 0})
		if !errors.Is(err, ErrWebViewClosed) {
			t.Fatalf("want ErrWebViewClosed, got %v", err)
		}
		for _, c := range sys.calls {
			if c == "SetWindowPos" {
				t.Fatalf("must not call SetWindowPos after reentrant Close: %v", sys.calls)
			}
		}
		sys.assertNoLeaksAllowParentOwned(t, hwnd)
	})

	t.Run("SetVisible_closes_in_ShowWindow", func(t *testing.T) {
		sys := newFakeSys()
		wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err != nil {
			t.Fatal(err)
		}
		sys.calls = nil
		hwnd := wv.HWND()
		sys.on["ShowWindow"] = func() { wv.Close() }
		err = wv.SetVisible(false)
		if !errors.Is(err, ErrWebViewClosed) {
			t.Fatalf("want ErrWebViewClosed, got %v", err)
		}
		for _, c := range sys.calls {
			if c == "Controller.SetIsVisible" {
				t.Fatalf("must not call SetIsVisible after reentrant Close: %v", sys.calls)
			}
		}
		sys.assertNoLeaksAllowParentOwned(t, hwnd)
	})

	t.Run("Reparent_closes_in_SetParent", func(t *testing.T) {
		sys := newFakeSys()
		wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err != nil {
			t.Fatal(err)
		}
		hwnd := wv.HWND()
		sys.on["SetParent"] = func() { wv.Close() }
		err = wv.Reparent(HWND(20))
		if !errors.Is(err, ErrWebViewClosed) {
			t.Fatalf("want ErrWebViewClosed, got %v", err)
		}
		sys.assertNoLeaksAllowParentOwned(t, hwnd)
	})

	t.Run("Close_reentrant_from_Controller_Close", func(t *testing.T) {
		sys := newFakeSys()
		wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
		if err != nil {
			t.Fatal(err)
		}
		hwnd := wv.HWND()
		sys.on["Controller.Close"] = func() { wv.Close() }
		wv.Close()
		if sys.ctrlClosed != 1 {
			t.Fatalf("controller.Close must run once, got %d", sys.ctrlClosed)
		}
		sys.assertNoLeaksAllowParentOwned(t, hwnd)
	})
}

func TestStaleClassRegistrationAndDefaultWndProc(t *testing.T) {
	sys := newFakeSys()
	sys.classExists = true
	sys.classProcID = 999 // stale DLL procedure
	sys.childWindow = 777

	wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sys.classProcID != containerWndProcID {
		t.Fatalf("expected stale class to be re-registered, got procID=%d", sys.classProcID)
	}

	// Verify defaultWindowProc forwards WM_SETFOCUS to GW_CHILD then DefWindowProcW.
	sys.calls = nil
	hwnd := wv.HWND()
	sys.lastClass.LpfnWndProc(hwnd, WM_SETFOCUS, 0, 0)
	want := []string{"GetWindow", "SetFocus", "DefWindowProcW"}
	if !reflect.DeepEqual(sys.calls, want) {
		t.Fatalf("WM_SETFOCUS mismatch: got %v want %v", sys.calls, want)
	}
	wv.Close()
	sys.assertNoLeaksAllowParentOwned(t, hwnd)
}

func TestThemeNoInterfaceIgnoredAndTransparentWin7(t *testing.T) {
	// Theme E_NOINTERFACE is ignored during initWebView.
	sys := newFakeSys()
	sys.fail["WebView2.AsWebView13"] = &COMError{Op: "AsWebView13", Code: E_NOINTERFACE}
	attrs := wry.DefaultWebViewAttributes()
	attrs.Transparent = true
	pl := wry.DefaultPlatformSpecificWebViewAttributes()
	th := wry.ThemeAuto
	pl.Theme = &th

	wv, err := New(sys, fakeHandle{raw: HWND(10)}, attrs, pl, nil)
	if err != nil {
		t.Fatalf("expected E_NOINTERFACE theme error to be ignored, got %v", err)
	}
	if sys.lastCtrlBG == nil || *sys.lastCtrlBG != (Color{R: 0, G: 0, B: 0, A: 0}) {
		t.Fatalf("expected transparent background on Win10, got %+v", sys.lastCtrlBG)
	}
	hwnd := wv.HWND()
	wv.Close()
	sys.assertNoLeaksAllowParentOwned(t, hwnd)

	// On Windows 7, transparent is skipped during init and SetBackgroundColor forces alpha 255.
	sys7 := newFakeSys()
	sys7.osVersion = OsVersion{Major: 6, Minor: 1}
	wv7, err := New(sys7, fakeHandle{raw: HWND(10)}, attrs, wry.DefaultPlatformSpecificWebViewAttributes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sys7.lastCtrlBG != nil {
		t.Fatalf("Win7 must skip transparent SetBackgroundColor in init, got %+v", sys7.lastCtrlBG)
	}
	if err := wv7.SetBackgroundColor(wry.RGBA{R: 5, G: 6, B: 7, A: 0}); err != nil {
		t.Fatal(err)
	}
	if sys7.lastCtrlBG == nil || *sys7.lastCtrlBG != (Color{R: 5, G: 6, B: 7, A: 255}) {
		t.Fatalf("Win7 must force alpha to 255, got %+v", sys7.lastCtrlBG)
	}
	hwnd7 := wv7.HWND()
	wv7.Close()
	sys7.assertNoLeaksAllowParentOwned(t, hwnd7)
}

func TestParentSubclassAndReparent(t *testing.T) {
	sys := newFakeSys()
	wv, err := New(sys, fakeHandle{raw: HWND(10)}, wry.DefaultWebViewAttributes(), wry.DefaultPlatformSpecificWebViewAttributes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sc := sys.subclasses[HWND(10)]
	if sc == nil {
		t.Fatal("expected parent subclass attached")
	}

	// SIZE_MINIMIZED is skipped.
	sys.calls = nil
	sc.proc(HWND(10), WM_SIZE, SIZE_MINIMIZED, 0, sc.uid, sc.ref)
	if !reflect.DeepEqual(sys.calls, []string{"DefSubclassProc"}) {
		t.Fatalf("expected SIZE_MINIMIZED to skip resize, got %v", sys.calls)
	}

	// Normal WM_SIZE resizes controller and child HWND.
	sys.calls = nil
	sys.clientRect = RECT{Left: 0, Top: 0, Right: 640, Bottom: 480}
	sc.proc(HWND(10), WM_SIZE, 0, 0, sc.uid, sc.ref)
	wantSize := []string{"GetClientRect", "Controller.SetBounds", "Controller.ParentWindow", "SetWindowPos", "DefSubclassProc"}
	if !reflect.DeepEqual(sys.calls, wantSize) {
		t.Fatalf("WM_SIZE mismatch: got %v want %v", sys.calls, wantSize)
	}

	// WM_SETFOCUS, WM_MOVE, WM_MOVING.
	sys.calls = nil
	sc.proc(HWND(10), WM_SETFOCUS, 0, 0, sc.uid, sc.ref)
	sc.proc(HWND(10), WM_MOVE, 0, 0, sc.uid, sc.ref)
	sc.proc(HWND(10), WM_MOVING, 0, 0, sc.uid, sc.ref)
	wantMsgs := []string{
		"Controller.MoveFocus", "DefSubclassProc",
		"Controller.NotifyParentWindowPositionChanged", "DefSubclassProc",
		"Controller.NotifyParentWindowPositionChanged", "DefSubclassProc",
	}
	if !reflect.DeepEqual(sys.calls, wantMsgs) {
		t.Fatalf("focus/move mismatch: got %v want %v", sys.calls, wantMsgs)
	}

	// Reparent moves subclass from HWND(10) to HWND(20).
	if err := wv.Reparent(HWND(20)); err != nil {
		t.Fatal(err)
	}
	if sys.subclasses[HWND(10)] != nil || sys.subclasses[HWND(20)] == nil {
		t.Fatalf("expected subclass moved to HWND(20)")
	}

	// External WM_DESTROY cleans up subclass ref cleanly before Close.
	hwnd := wv.HWND()
	sc2 := sys.subclasses[HWND(20)]
	sc2.proc(HWND(20), WM_DESTROY, 0, 0, sc2.uid, sc2.ref)
	wv.Close()
	sys.assertNoLeaksAllowParentOwned(t, hwnd)
}

func TestEnv10FallbackAndExistingEnvAndCustomProtocolURL(t *testing.T) {
	sys := newFakeSys()
	sys.hasEnv10 = false
	existing := &fakeEnv{r: newFakeRef(sys, "ExistingEnv"), sys: sys}
	defer existing.Release()

	attrs := wry.DefaultWebViewAttributes()
	attrs.URL = strPtr("app://localhost/index.html")
	attrs.CustomProtocols = map[string]wry.CustomProtocolHandler{
		"app": func(string, wry.Request[[]byte], *wry.RequestAsyncResponder) {},
	}
	pl := wry.DefaultPlatformSpecificWebViewAttributes()
	pl.Environment = existing
	pl.UseHTTPS = true

	wv, err := New(sys, fakeHandle{raw: HWND(10)}, attrs, pl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sys.lastNavURL != "https://app.localhost/index.html" {
		t.Fatalf("expected workaround URL, got %q", sys.lastNavURL)
	}
	if err := wv.SetMemoryUsageLevel(wry.MemoryUsageLevelLow); err != nil {
		t.Fatal(err)
	}
	if sys.lastMemLevel != COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW {
		t.Fatalf("expected low memory level, got %d", sys.lastMemLevel)
	}
	wv.OpenDevtools()
	wv.CloseDevtools()
	if wv.IsDevtoolsOpen() {
		t.Fatal("IsDevtoolsOpen must be false on WebView2")
	}
	ver, err := PlatformWebViewVersion(sys)
	if err != nil || ver != "120.0.0.0" {
		t.Fatalf("unexpected version: %q, %v", ver, err)
	}
	if RegisterExecMsg(sys) != 0xC123 {
		t.Fatal("unexpected EXEC_MSG_ID")
	}
	wv.Close()
	// Release caller's ref on existing happens via defer; check only internal refs aren't leaked.
	if existing.r.refs != 1 {
		t.Fatalf("expected existing env refcount=1, got %d", existing.r.refs)
	}
}

func TestHWNDDPIFallbackChain(t *testing.T) {
	sys := newFakeSys()
	sys.hasGetDpiForWin = true
	sys.dpiForWin = 144
	if got := HWNDDPI(sys, 1); got != 144 {
		t.Fatalf("want 144, got %d", got)
	}
	sys.dpiForWin = 0
	if got := HWNDDPI(sys, 1); got != BaseDPI {
		t.Fatalf("want BaseDPI for 0, got %d", got)
	}

	sys.hasGetDpiForWin = false
	sys.hasGetDpiForMon = true
	sys.monitorHandle = 0
	if got := HWNDDPI(sys, 1); got != BaseDPI {
		t.Fatalf("want BaseDPI for invalid monitor, got %d", got)
	}
	sys.monitorHandle = 123
	sys.dpiForMon = 120
	sys.dpiForMonHR = S_OK
	if got := HWNDDPI(sys, 1); got != 120 {
		t.Fatalf("want 120, got %d", got)
	}
	sys.dpiForMonHR = E_UNEXPECTED
	if got := HWNDDPI(sys, 1); got != BaseDPI {
		t.Fatalf("want BaseDPI for monitor error, got %d", got)
	}

	sys.hasGetDpiForMon = false
	sys.dcHandle = 0
	if got := HWNDDPI(sys, 1); got != BaseDPI {
		t.Fatalf("want BaseDPI for invalid DC, got %d", got)
	}
	sys.dcHandle = 456
	sys.dpiAware = false
	if got := HWNDDPI(sys, 1); got != BaseDPI {
		t.Fatalf("want BaseDPI for unaware process, got %d", got)
	}
	sys.dpiAware = true
	sys.deviceCapsDPI = 168
	if got := HWNDDPI(sys, 1); got != 168 {
		t.Fatalf("want 168, got %d", got)
	}
}
