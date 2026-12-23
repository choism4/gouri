// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"fmt"
	"sync"
	"testing"
)

type fakeRef struct {
	name string
	sys  *fakeSys
	refs int
}

func newFakeRef(sys *fakeSys, name string) *fakeRef {
	r := &fakeRef{name: name, sys: sys, refs: 1}
	sys.trackRef(r)
	return r
}

func (r *fakeRef) addRef() {
	if r.refs <= 0 {
		panic(fmt.Sprintf("AddRef on released object %s", r.name))
	}
	r.refs++
}

func (r *fakeRef) release() {
	r.refs--
	if r.refs < 0 {
		panic(fmt.Sprintf("double Release on object %s", r.name))
	}
}

type fakeSubclass struct {
	proc SubclassProc
	uid  uintptr
	ref  uintptr
}

type fakeSys struct {
	mu          sync.Mutex
	calls       []string
	fail        map[string]error
	on          map[string]func()
	refs        []*fakeRef
	liveHWNDs   map[HWND]bool
	subclasses  map[HWND]*fakeSubclass
	lastClass   *WNDCLASSEXW
	classExists bool
	classProcID uintptr
	unregErr    error

	osVersion         OsVersion
	hasGetDpiForWin   bool
	dpiForWin         uint32
	hasGetDpiForMon   bool
	monitorHandle     HMONITOR
	dpiForMon         uint32
	dpiForMonHR       HRESULT
	dcHandle          HDC
	dpiAware          bool
	deviceCapsDPI     int32
	uiLang            uint16
	localeName        string
	clientRect        RECT
	mapPointsDelta    POINT
	childWindow       HWND
	nextHWND          HWND
	browserVersion    string
	execMsgID         uint32
	lastBrowserArgs   string
	lastExtEnabled    bool
	lastLang          string
	lastScrollBar     int32
	lastDataDir       string
	lastIncognito     bool
	lastProfileName   string
	lastOptsBG        *Color
	lastCtrlBG        *Color
	lastTheme         int32
	lastNavURL        string
	lastNavHTML       string
	lastMemLevel      int32
	lastBounds        RECT
	lastWindowPos     [4]int32
	lastWindowStyles  uint32
	lastWindowPosFlag uint32
	lastShowCmd       int32
	lastVisible       bool
	lastMoveFocus     int32
	setSubclassOK     bool
	hasEnv10          bool
	hasOpts3          bool
	hasSettings2      bool
	hasSettings3      bool
	hasSettings4      bool
	hasSettings5      bool
	hasSettings6      bool
	hasSettings9      bool
	envHR             HRESULT
	nilEnv            bool
	ctrlHR            HRESULT
	nilCtrl           bool
	settingsLog       []string
	ctrlClosed        int
	pumpCount         int
	pumpOp            string
	defWindowProc     func(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	defSubclassProc   func(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr
	parentCtrlHWND    HWND
}

func newFakeSys() *fakeSys {
	return &fakeSys{
		fail:            map[string]error{},
		on:              map[string]func(){},
		liveHWNDs:       map[HWND]bool{},
		subclasses:      map[HWND]*fakeSubclass{},
		osVersion:       OsVersion{Major: 10, Minor: 0},
		hasGetDpiForWin: true,
		dpiForWin:       96,
		uiLang:          0x0409,
		localeName:      "en-US",
		clientRect:      RECT{Left: 0, Top: 0, Right: 800, Bottom: 600},
		nextHWND:        1000,
		browserVersion:  "120.0.0.0",
		execMsgID:       0xC123,
		setSubclassOK:   true,
		hasEnv10:        true,
		hasOpts3:        true,
		hasSettings2:    true,
		hasSettings3:    true,
		hasSettings4:    true,
		hasSettings5:    true,
		hasSettings6:    true,
		hasSettings9:    true,
		envHR:           S_OK,
		ctrlHR:          S_OK,
		parentCtrlHWND:  1001,
	}
}

func (s *fakeSys) trackRef(r *fakeRef) {
	s.mu.Lock()
	s.refs = append(s.refs, r)
	s.mu.Unlock()
}

func (s *fakeSys) record(op string) error {
	s.mu.Lock()
	s.calls = append(s.calls, op)
	fn := s.on[op]
	err := s.fail[op]
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
	return err
}

func (s *fakeSys) assertNoLeaks(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.refs {
		if r.refs != 0 {
			t.Errorf("COM object %s leaked with refcount=%d", r.name, r.refs)
		}
	}
	for hwnd := range s.liveHWNDs {
		t.Errorf("container HWND %d leaked", hwnd)
	}
	for hwnd := range s.subclasses {
		t.Errorf("parent subclass on HWND %d leaked", hwnd)
	}
	parentSubclassesMu.Lock()
	remaining := len(parentSubclasses)
	parentSubclassesMu.Unlock()
	if remaining != 0 {
		t.Errorf("parentSubclasses map leaked %d entries", remaining)
	}
}

// assertNoLeaksAllowParentOwned verifies all COM refs and parent subclasses
// are released, while allowing the parent-owned non-child container HWND
// (destroyed when the parent HWND is destroyed per mod.rs:84-88).
func (s *fakeSys) assertNoLeaksAllowParentOwned(t *testing.T, containerHWND HWND) {
	t.Helper()
	s.mu.Lock()
	delete(s.liveHWNDs, containerHWND)
	s.mu.Unlock()
	s.assertNoLeaks(t)
}

func (s *fakeSys) GetInstanceHandle() HINSTANCE {
	_ = s.record("GetInstanceHandle")
	return 0x400000
}

func (s *fakeSys) RegisterClassExW(class *WNDCLASSEXW) uint16 {
	_ = s.record("RegisterClassExW")
	cp := *class
	s.lastClass = &cp
	if s.classExists {
		return 0
	}
	s.classExists = true
	s.classProcID = class.WndProcID
	return 1
}

func (s *fakeSys) GetClassInfoExW(_ HINSTANCE, className string) (WNDCLASSEXW, bool) {
	_ = s.record("GetClassInfoExW")
	if !s.classExists {
		return WNDCLASSEXW{}, false
	}
	return WNDCLASSEXW{LpszClassName: className, WndProcID: s.classProcID}, true
}

func (s *fakeSys) UnregisterClassW(_ string, _ HINSTANCE) error {
	if err := s.record("UnregisterClassW"); err != nil {
		return err
	}
	if s.unregErr != nil {
		return s.unregErr
	}
	s.classExists = false
	s.classProcID = 0
	return nil
}

func (s *fakeSys) CreateWindowExW(_ uint32, _, _ string, style uint32, x, y, width, height int32, _ HWND, _ uintptr, _ HINSTANCE, _ uintptr) (HWND, error) {
	s.lastWindowStyles = style
	s.lastWindowPos = [4]int32{x, y, width, height}
	if err := s.record("CreateWindowExW"); err != nil {
		return 0, err
	}
	s.nextHWND++
	hwnd := s.nextHWND
	s.liveHWNDs[hwnd] = true
	return hwnd, nil
}

func (s *fakeSys) DestroyWindow(hwnd HWND) error {
	err := s.record("DestroyWindow")
	delete(s.liveHWNDs, hwnd)
	return err
}

func (s *fakeSys) SetWindowPos(_ HWND, _ HWND, x, y, cx, cy int32, flags uint32) error {
	s.lastWindowPos = [4]int32{x, y, cx, cy}
	s.lastWindowPosFlag = flags
	return s.record("SetWindowPos")
}

func (s *fakeSys) GetClientRect(_ HWND) (RECT, error) {
	if err := s.record("GetClientRect"); err != nil {
		return RECT{}, err
	}
	return s.clientRect, nil
}

func (s *fakeSys) MapWindowPoints(_, _ HWND, points []POINT) int32 {
	_ = s.record("MapWindowPoints")
	for i := range points {
		points[i].X += s.mapPointsDelta.X
		points[i].Y += s.mapPointsDelta.Y
	}
	return 0
}

func (s *fakeSys) ShowWindow(_ HWND, cmdShow int32) bool {
	s.lastShowCmd = cmdShow
	_ = s.record("ShowWindow")
	return true
}

func (s *fakeSys) SetFocus(_ HWND) (HWND, error) {
	if err := s.record("SetFocus"); err != nil {
		return 0, err
	}
	return 0, nil
}

func (s *fakeSys) GetWindow(_ HWND, _ uint32) (HWND, error) {
	if err := s.record("GetWindow"); err != nil {
		return 0, err
	}
	return s.childWindow, nil
}

func (s *fakeSys) SetParent(_, _ HWND) (HWND, error) {
	if err := s.record("SetParent"); err != nil {
		return 0, err
	}
	return 0, nil
}

func (s *fakeSys) DefWindowProcW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	_ = s.record("DefWindowProcW")
	if s.defWindowProc != nil {
		return s.defWindowProc(hwnd, msg, wparam, lparam)
	}
	return 0
}

func (s *fakeSys) RegisterWindowMessageA(_ string) uint32 {
	_ = s.record("RegisterWindowMessageA")
	return s.execMsgID
}

func (s *fakeSys) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	_ = s.record(fmt.Sprintf("SendMessageW(%d)", msg))
	if sc, ok := s.subclasses[hwnd]; ok && sc.proc != nil {
		return sc.proc(hwnd, msg, wparam, lparam, sc.uid, sc.ref)
	}
	return 0
}

func (s *fakeSys) SetWindowSubclass(hwnd HWND, proc SubclassProc, uidSubclass, dwRefData uintptr) bool {
	_ = s.record("SetWindowSubclass")
	if !s.setSubclassOK {
		return false
	}
	s.subclasses[hwnd] = &fakeSubclass{proc: proc, uid: uidSubclass, ref: dwRefData}
	return true
}

func (s *fakeSys) RemoveWindowSubclass(hwnd HWND, _ SubclassProc, _ uintptr) bool {
	_ = s.record("RemoveWindowSubclass")
	if _, ok := s.subclasses[hwnd]; !ok {
		return false
	}
	delete(s.subclasses, hwnd)
	return true
}

func (s *fakeSys) DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	_ = s.record("DefSubclassProc")
	if s.defSubclassProc != nil {
		return s.defSubclassProc(hwnd, msg, wparam, lparam)
	}
	return 0
}

func (s *fakeSys) CoInitializeEx(_ uintptr, _ uint32) error {
	return s.record("CoInitializeEx")
}

func (s *fakeSys) GetUserDefaultUILanguage() uint16 {
	_ = s.record("GetUserDefaultUILanguage")
	return s.uiLang
}

func (s *fakeSys) LCIDToLocaleName(_ uint32, _ uint32) string {
	_ = s.record("LCIDToLocaleName")
	return s.localeName
}

func (s *fakeSys) NewEnvironmentOptions() (EnvironmentOptions, error) {
	if err := s.record("NewEnvironmentOptions"); err != nil {
		return nil, err
	}
	return &fakeEnvOpts{r: newFakeRef(s, "EnvOptions"), sys: s}, nil
}

func (s *fakeSys) CreateCoreWebView2EnvironmentWithOptions(_, dataDir string, _ EnvironmentOptions, completed func(hr HRESULT, env Environment)) error {
	s.lastDataDir = dataDir
	if err := s.record("CreateCoreWebView2EnvironmentWithOptions"); err != nil {
		return err
	}
	s.pumpOp = "WaitWithPump(env)"
	if s.nilEnv || s.envHR != S_OK {
		completed(s.envHR, nil)
		return nil
	}
	completed(S_OK, &fakeEnv{r: newFakeRef(s, "Env"), sys: s})
	return nil
}

func (s *fakeSys) GetAvailableCoreWebView2BrowserVersionString(_ string) (string, error) {
	if err := s.record("GetAvailableCoreWebView2BrowserVersionString"); err != nil {
		return "", err
	}
	return s.browserVersion, nil
}

func (s *fakeSys) WaitWithPump(done func() bool) error {
	s.pumpCount++
	op := s.pumpOp
	if op == "" {
		op = "WaitWithPump"
	}
	s.pumpOp = ""
	if err := s.record(op); err != nil {
		return err
	}
	if !done() {
		return fmt.Errorf("WaitWithPump did not complete")
	}
	return nil
}

func (s *fakeSys) HasGetDpiForWindow() bool { return s.hasGetDpiForWin }
func (s *fakeSys) GetDpiForWindow(_ HWND) uint32 {
	_ = s.record("GetDpiForWindow")
	return s.dpiForWin
}
func (s *fakeSys) HasGetDpiForMonitor() bool { return s.hasGetDpiForMon }
func (s *fakeSys) MonitorFromWindow(_ HWND, _ uint32) HMONITOR {
	_ = s.record("MonitorFromWindow")
	return s.monitorHandle
}
func (s *fakeSys) GetDpiForMonitor(_ HMONITOR, _ uint32) (uint32, uint32, HRESULT) {
	_ = s.record("GetDpiForMonitor")
	return s.dpiForMon, s.dpiForMon, s.dpiForMonHR
}
func (s *fakeSys) GetDC(_ HWND) HDC {
	_ = s.record("GetDC")
	return s.dcHandle
}
func (s *fakeSys) IsProcessDPIAware() bool {
	_ = s.record("IsProcessDPIAware")
	return s.dpiAware
}
func (s *fakeSys) GetDeviceCaps(_ HDC, _ int32) int32 {
	_ = s.record("GetDeviceCaps")
	return s.deviceCapsDPI
}
func (s *fakeSys) OsVersion() OsVersion { return s.osVersion }

// --- Fake COM objects ---

type fakeEnvOpts struct {
	r   *fakeRef
	sys *fakeSys
}

func (o *fakeEnvOpts) Release() { o.r.release() }
func (o *fakeEnvOpts) SetAdditionalBrowserArguments(args string) error {
	o.sys.lastBrowserArgs = args
	return o.sys.record("SetAdditionalBrowserArguments")
}
func (o *fakeEnvOpts) SetAreBrowserExtensionsEnabled(enabled bool) error {
	o.sys.lastExtEnabled = enabled
	return o.sys.record("SetAreBrowserExtensionsEnabled")
}
func (o *fakeEnvOpts) SetLanguage(lang string) error {
	o.sys.lastLang = lang
	return o.sys.record("SetLanguage")
}
func (o *fakeEnvOpts) SetScrollBarStyle(style int32) error {
	o.sys.lastScrollBar = style
	return o.sys.record("SetScrollBarStyle")
}

type fakeEnv struct {
	r   *fakeRef
	sys *fakeSys
}

func (e *fakeEnv) Release() { e.r.release() }
func (e *fakeEnv) Clone() Environment {
	e.r.addRef()
	return e
}
func (e *fakeEnv) AsEnvironment10() (Environment10, bool) {
	if !e.sys.hasEnv10 {
		return nil, false
	}
	e.r.addRef()
	return &fakeEnv10{r: e.r, sys: e.sys}, true
}
func (e *fakeEnv) CreateCoreWebView2Controller(_ HWND, completed func(hr HRESULT, controller Controller)) error {
	if err := e.sys.record("CreateCoreWebView2Controller"); err != nil {
		return err
	}
	e.sys.pumpOp = "WaitWithPump(ctrl)"
	if e.sys.nilCtrl || e.sys.ctrlHR != S_OK {
		completed(e.sys.ctrlHR, nil)
		return nil
	}
	completed(S_OK, &fakeCtrl{r: newFakeRef(e.sys, "Ctrl"), sys: e.sys})
	return nil
}

type fakeEnv10 struct {
	r   *fakeRef
	sys *fakeSys
}

func (e *fakeEnv10) Release() { e.r.release() }
func (e *fakeEnv10) CreateCoreWebView2ControllerOptions() (ControllerOptions, error) {
	if err := e.sys.record("CreateCoreWebView2ControllerOptions"); err != nil {
		return nil, err
	}
	return &fakeCtrlOpts{r: newFakeRef(e.sys, "CtrlOpts"), sys: e.sys}, nil
}
func (e *fakeEnv10) CreateCoreWebView2ControllerWithOptions(_ HWND, _ ControllerOptions, completed func(hr HRESULT, controller Controller)) error {
	if err := e.sys.record("CreateCoreWebView2ControllerWithOptions"); err != nil {
		return err
	}
	e.sys.pumpOp = "WaitWithPump(ctrl)"
	if e.sys.nilCtrl || e.sys.ctrlHR != S_OK {
		completed(e.sys.ctrlHR, nil)
		return nil
	}
	completed(S_OK, &fakeCtrl{r: newFakeRef(e.sys, "Ctrl"), sys: e.sys})
	return nil
}

type fakeCtrlOpts struct {
	r   *fakeRef
	sys *fakeSys
}

func (o *fakeCtrlOpts) Release() { o.r.release() }
func (o *fakeCtrlOpts) AsControllerOptions3() (ControllerOptions3, bool) {
	if !o.sys.hasOpts3 {
		return nil, false
	}
	o.r.addRef()
	return o, true
}
func (o *fakeCtrlOpts) SetDefaultBackgroundColor(color Color) error {
	c := color
	o.sys.lastOptsBG = &c
	return o.sys.record("CtrlOpts3.SetDefaultBackgroundColor")
}
func (o *fakeCtrlOpts) SetIsInPrivateModeEnabled(enabled bool) error {
	o.sys.lastIncognito = enabled
	return o.sys.record("SetIsInPrivateModeEnabled")
}
func (o *fakeCtrlOpts) SetProfileName(name string) error {
	o.sys.lastProfileName = name
	return o.sys.record("SetProfileName")
}

type fakeCtrl struct {
	r   *fakeRef
	sys *fakeSys
}

func (c *fakeCtrl) Release() { c.r.release() }
func (c *fakeCtrl) Clone() Controller {
	c.r.addRef()
	return c
}
func (c *fakeCtrl) Close() error {
	c.sys.ctrlClosed++
	return c.sys.record("Controller.Close")
}
func (c *fakeCtrl) CoreWebView2() (WebView2, error) {
	if err := c.sys.record("Controller.CoreWebView2"); err != nil {
		return nil, err
	}
	return &fakeWebView2{r: newFakeRef(c.sys, "WebView2"), sys: c.sys}, nil
}
func (c *fakeCtrl) AsController2() (Controller2, error) {
	if err := c.sys.record("Controller.AsController2"); err != nil {
		return nil, err
	}
	c.r.addRef()
	return c, nil
}
func (c *fakeCtrl) SetDefaultBackgroundColor(color Color) error {
	cp := color
	c.sys.lastCtrlBG = &cp
	return c.sys.record("Controller2.SetDefaultBackgroundColor")
}
func (c *fakeCtrl) Bounds() (RECT, error) {
	if err := c.sys.record("Controller.Bounds"); err != nil {
		return RECT{}, err
	}
	return c.sys.lastBounds, nil
}
func (c *fakeCtrl) SetBounds(rect RECT) error {
	c.sys.lastBounds = rect
	return c.sys.record("Controller.SetBounds")
}
func (c *fakeCtrl) ParentWindow() (HWND, error) {
	if err := c.sys.record("Controller.ParentWindow"); err != nil {
		return 0, err
	}
	return c.sys.parentCtrlHWND, nil
}
func (c *fakeCtrl) SetIsVisible(visible bool) error {
	c.sys.lastVisible = visible
	return c.sys.record("Controller.SetIsVisible")
}
func (c *fakeCtrl) MoveFocus(reason int32) error {
	c.sys.lastMoveFocus = reason
	return c.sys.record("Controller.MoveFocus")
}
func (c *fakeCtrl) NotifyParentWindowPositionChanged() error {
	return c.sys.record("Controller.NotifyParentWindowPositionChanged")
}

type fakeWebView2 struct {
	r   *fakeRef
	sys *fakeSys
}

func (w *fakeWebView2) Release() { w.r.release() }
func (w *fakeWebView2) Clone() WebView2 {
	w.r.addRef()
	return w
}
func (w *fakeWebView2) Settings() (Settings, error) {
	if err := w.sys.record("WebView2.Settings"); err != nil {
		return nil, err
	}
	return &fakeSettings{r: newFakeRef(w.sys, "Settings"), sys: w.sys}, nil
}
func (w *fakeWebView2) Navigate(uri string) error {
	w.sys.lastNavURL = uri
	return w.sys.record("WebView2.Navigate")
}
func (w *fakeWebView2) NavigateToString(html string) error {
	w.sys.lastNavHTML = html
	return w.sys.record("WebView2.NavigateToString")
}
func (w *fakeWebView2) OpenDevToolsWindow() error {
	return w.sys.record("WebView2.OpenDevToolsWindow")
}
func (w *fakeWebView2) AsWebView13() (WebView13, error) {
	if err := w.sys.record("WebView2.AsWebView13"); err != nil {
		return nil, err
	}
	w.r.addRef()
	return w, nil
}
func (w *fakeWebView2) Profile() (Profile, error) {
	if err := w.sys.record("WebView13.Profile"); err != nil {
		return nil, err
	}
	return &fakeProfile{r: newFakeRef(w.sys, "Profile"), sys: w.sys}, nil
}
func (w *fakeWebView2) AsWebView19() (WebView19, error) {
	if err := w.sys.record("WebView2.AsWebView19"); err != nil {
		return nil, err
	}
	w.r.addRef()
	return w, nil
}
func (w *fakeWebView2) SetMemoryUsageTargetLevel(level int32) error {
	w.sys.lastMemLevel = level
	return w.sys.record("WebView19.SetMemoryUsageTargetLevel")
}

type fakeProfile struct {
	r   *fakeRef
	sys *fakeSys
}

func (p *fakeProfile) Release() { p.r.release() }
func (p *fakeProfile) SetPreferredColorScheme(scheme int32) error {
	p.sys.lastTheme = scheme
	return p.sys.record("Profile.SetPreferredColorScheme")
}

type fakeSettings struct {
	r   *fakeRef
	sys *fakeSys
}

func (s *fakeSettings) Release() { s.r.release() }
func (s *fakeSettings) rec(op string) error {
	s.sys.settingsLog = append(s.sys.settingsLog, op)
	return s.sys.record(op)
}
func (s *fakeSettings) SetIsStatusBarEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsStatusBarEnabled(%v)", v))
}
func (s *fakeSettings) SetAreDefaultContextMenusEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetAreDefaultContextMenusEnabled(%v)", v))
}
func (s *fakeSettings) SetIsZoomControlEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsZoomControlEnabled(%v)", v))
}
func (s *fakeSettings) SetAreDevToolsEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetAreDevToolsEnabled(%v)", v))
}
func (s *fakeSettings) SetIsScriptEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsScriptEnabled(%v)", v))
}
func (s *fakeSettings) AsSettings2() (Settings2, bool) {
	if !s.sys.hasSettings2 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetUserAgent(v string) error {
	return s.rec(fmt.Sprintf("SetUserAgent(%s)", v))
}
func (s *fakeSettings) AsSettings3() (Settings3, bool) {
	if !s.sys.hasSettings3 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetAreBrowserAcceleratorKeysEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetAreBrowserAcceleratorKeysEnabled(%v)", v))
}
func (s *fakeSettings) AsSettings4() (Settings4, bool) {
	if !s.sys.hasSettings4 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetIsGeneralAutofillEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsGeneralAutofillEnabled(%v)", v))
}
func (s *fakeSettings) AsSettings5() (Settings5, bool) {
	if !s.sys.hasSettings5 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetIsPinchZoomEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsPinchZoomEnabled(%v)", v))
}
func (s *fakeSettings) AsSettings6() (Settings6, bool) {
	if !s.sys.hasSettings6 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetIsSwipeNavigationEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsSwipeNavigationEnabled(%v)", v))
}
func (s *fakeSettings) AsSettings9() (Settings9, bool) {
	if !s.sys.hasSettings9 {
		return nil, false
	}
	s.r.addRef()
	return s, true
}
func (s *fakeSettings) SetIsNonClientRegionSupportEnabled(v bool) error {
	return s.rec(fmt.Sprintf("SetIsNonClientRegionSupportEnabled(%v)", v))
}

type fakeHandle struct {
	raw any
	err error
}

func (h fakeHandle) WindowHandle() (any, error) { return h.raw, h.err }
