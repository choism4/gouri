// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/wry"
)

// fakeSys is a small Windows with a WebView2. It holds the code to the rules of the real
// one, and panics when one is broken:
//
//   - every call comes from the thread that made it;
//   - no COM method runs on an object without references, not even at its end, after a
//     handler that ran inside it has released some;
//   - a completion handler borrows its argument;
//   - no call uses the number of a window that is gone. With reuseNumbers the number
//     belongs to another window at once, which the call then changes, as on Windows;
//   - the pump never waits for a message that cannot come.
//
// Windows are a tree. Their messages go through the subclasses, the last one first, to the
// procedure of the class, and DestroyWindow takes the children along.
type fakeSys struct {
	thread uint64

	calls []string         // everything that ran, in order
	count map[string]int   // how often each call ran
	fail  map[string]error // error of a call, by name or by name#n for the n-th
	on    map[string]func()

	windows  map[HWND]*fakeWindow
	lastHWND HWND
	classes  map[string]WNDCLASSEXW
	chain    []fakeFrame
	focus    HWND
	unknown  []string // calls on windows that do not exist

	// strangers are the windows that got the numbers of destroyed ones, touched the calls
	// that hit them.
	strangers map[HWND]*fakeWindow
	touched   []string
	creating  HWND // in CreateWindowExW, which keeps the number until it returns

	queue   []func() // posted messages, nil is WM_QUIT
	getFail bool     // GetMessageA returns -1
	pumping int

	objects     []*fakeObject
	controllers []*fakeController

	// How WebView2 answers: "inline", "posted", "twice", "never". A held answer stays in
	// late until the test delivers it.
	answer                string
	late                  []func() HRESULT
	answers               []HRESULT // what the handlers returned
	envHR, controllerHR   HRESULT
	envNil, controllerNil bool

	missing map[string]bool // interfaces that do not exist

	noSubclass bool // SetWindowSubclass fails for the slot of the parent
	noWatch    bool // SetWindowSubclass fails for windowLife
	stuck      bool // RemoveWindowSubclass fails

	dpiForWindow, dpiForMonitor uint32
	hasDpiForWindow             bool
	hasDpiForMonitor            bool
	monitorHR                   HRESULT
	monitor                     HMONITOR
	dc                          HDC
	dpiAware                    bool
	deviceCaps                  int32
	os                          OsVersion

	options       EnvironmentOptions
	browserFolder *string
	dataFolder    string

	posts fakePosts
	// inner is the number of windows that WebView2 has in a container.
	inner int
	drop  *fakeData // the last HDROP
}

type fakeWindow struct {
	hwnd, parent  HWND
	gone          bool
	class         string
	style         uint32
	x, y, w, h    int32
	created       [4]int32
	visible       bool
	subclasses    []fakeSubclass
	parentProc    func(msg uint32, wparam, lparam uintptr)
	positionFlags []uint32
	abort         func() // answers a controller request that is still open
	drop          COMObject
}

type fakeSubclass struct {
	proc     *SubclassProc
	uid, ref uintptr
}

type fakeFrame struct {
	hwnd HWND
	sub  fakeSubclass
	rest []fakeSubclass
}

func threadID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	var id uint64
	fmt.Sscanf(string(bytes.TrimPrefix(buf[:n], []byte("goroutine "))), "%d", &id)
	return id
}

const errInvalidWindow HRESULT = -2147023496 // 0x80070578
const errNoClass HRESULT = -2147023489       // 0x8007057F
const errClosed HRESULT = -2147019873        // 0x8007139F, what WebView2 answers after Close

// reuseNumbers makes the next systems give the number of a destroyed window to a stranger.
var reuseNumbers bool

func newFakeSys() *fakeSys {
	return &fakeSys{
		thread:          threadID(),
		count:           map[string]int{},
		fail:            map[string]error{},
		on:              map[string]func(){},
		windows:         map[HWND]*fakeWindow{},
		strangers:       map[HWND]*fakeWindow{},
		lastHWND:        100,
		classes:         map[string]WNDCLASSEXW{},
		answer:          "posted",
		missing:         map[string]bool{},
		hasDpiForWindow: true,
		dpiForWindow:    96,
		os:              OsVersion{Major: 10},
	}
}

func (s *fakeSys) checkThread() {
	if id := threadID(); id != s.thread {
		panic(fmt.Sprintf("call on goroutine %d, the windows belong to %d", id, s.thread))
	}
}

// call records a call and lets a handler of the test run inside it.
func (s *fakeSys) call(name string) error {
	s.calls = append(s.calls, name)
	return s.hidden(name)
}

// hidden is call for what upstream does not do: it can fail, but does not show in calls.
func (s *fakeSys) hidden(name string) error {
	s.checkThread()
	op, _, _ := strings.Cut(name, "(")
	s.count[op]++
	nth := fmt.Sprintf("%s#%d", op, s.count[op])
	for _, key := range []string{op, nth} {
		if f := s.on[key]; f != nil {
			delete(s.on, key)
			f()
		}
	}
	for _, key := range []string{op, nth} {
		if err := s.fail[key]; err != nil {
			return err
		}
	}
	return nil
}

// at is called where a call gets a window, and window where the call uses it: the window
// can end in between.
func (s *fakeSys) at(op string, hwnd HWND) (window func() (*fakeWindow, error)) {
	w := s.windows[hwnd]
	if w == nil {
		if w = s.strangers[hwnd]; w != nil {
			s.touched = append(s.touched, fmt.Sprintf("%s(%d)", op, hwnd))
		} else {
			s.unknown = append(s.unknown, fmt.Sprintf("%s(%d)", op, hwnd))
		}
	}
	return func() (*fakeWindow, error) {
		if w == nil || w.gone {
			return nil, WindowsError{Code: errInvalidWindow}
		}
		return w, nil
	}
}

func (s *fakeSys) window(op string, hwnd HWND) (*fakeWindow, error) { return s.at(op, hwnd)() }

// adopt makes a stranger a window of the application.
func (s *fakeSys) adopt(hwnd HWND) *fakeWindow {
	w := s.strangers[hwnd]
	delete(s.strangers, hwnd)
	s.windows[hwnd] = w
	return w
}

// slots is the number of parent subclasses of a window that have a box. Without one the
// subclass only reports the end of the window.
func (s *fakeSys) slots(hwnd HWND) (n int) {
	for _, sub := range s.windows[hwnd].subclasses {
		if sub.proc == parentSubclassProc && lookupSubclassEntry(sub.ref) != nil {
			n++
		}
	}
	return n
}

// addParent makes a window of the application.
func (s *fakeSys) addParent(width, height int32) HWND {
	s.lastHWND++
	s.posts.open(s.lastHWND)
	s.windows[s.lastHWND] = &fakeWindow{hwnd: s.lastHWND, w: width, h: height, visible: true}
	return s.lastHWND
}

func (s *fakeSys) children(parent HWND) []*fakeWindow {
	var out []*fakeWindow
	for hwnd := HWND(0); hwnd <= s.lastHWND; hwnd++ {
		if w := s.windows[hwnd]; w != nil && w.parent == parent && parent != 0 {
			out = append(out, w)
		}
	}
	return out
}

func (s *fakeSys) send(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	w := s.windows[hwnd]
	if w == nil {
		return 0
	}
	chain := slices.Clone(w.subclasses)
	slices.Reverse(chain)
	return s.dispatch(hwnd, chain, msg, wparam, lparam)
}

func (s *fakeSys) dispatch(hwnd HWND, chain []fakeSubclass, msg uint32, wparam, lparam uintptr) uintptr {
	if len(chain) > 0 {
		s.chain = append(s.chain, fakeFrame{hwnd, chain[0], chain[1:]})
		defer func() { s.chain = s.chain[:len(s.chain)-1] }()
		return chain[0].proc.Fn(s, hwnd, msg, wparam, lparam, chain[0].uid, chain[0].ref)
	}
	w := s.windows[hwnd]
	if w == nil {
		return 0
	}
	if w.parentProc != nil {
		w.parentProc(msg, wparam, lparam)
	}
	if class, ok := s.classes[w.class]; ok && class.LpfnWndProc != nil {
		return class.LpfnWndProc.Fn(s, hwnd, msg, wparam, lparam)
	}
	return 0
}

// destroy is DestroyWindow: WM_DESTROY from the top down, then WM_NCDESTROY from the
// bottom up.
func (s *fakeSys) destroy(hwnd HWND) {
	if s.windows[hwnd] == nil {
		return
	}
	s.send(hwnd, WM_DESTROY, 0, 0)
	if w := s.windows[hwnd]; w != nil && w.abort != nil {
		w.abort()
	}
	for _, child := range s.children(hwnd) {
		s.destroy(child.hwnd)
	}
	s.send(hwnd, WM_NCDESTROY, 0, 0)
	if w := s.windows[hwnd]; w != nil {
		w.gone = true
	}
	delete(s.windows, hwnd)
	s.posts.end(hwnd)
	if reuseNumbers && hwnd != s.creating {
		s.strangers[hwnd] = &fakeWindow{hwnd: hwnd, w: 888, h: 888, visible: true}
	}
}

func (s *fakeSys) resize(hwnd HWND, width, height int32) {
	w := s.windows[hwnd]
	w.w, w.h = width, height
	s.send(hwnd, WM_SIZE, 0, 0)
}

// --- Sys ---

func (s *fakeSys) GetInstanceHandle() HINSTANCE { s.checkThread(); return 0x400000 }

func (s *fakeSys) RegisterClassExW(class *WNDCLASSEXW) uint16 {
	if s.call("RegisterClassExW") != nil {
		return 0
	}
	if _, ok := s.classes[class.LpszClassName]; ok {
		return 0
	}
	s.classes[class.LpszClassName] = *class
	return 1
}

func (s *fakeSys) GetClassInfoExW(_ HINSTANCE, name string) (WNDCLASSEXW, bool) {
	_ = s.call("GetClassInfoExW")
	class, ok := s.classes[name]
	return class, ok
}

func (s *fakeSys) UnregisterClassW(name string, _ HINSTANCE) error {
	if err := s.call("UnregisterClassW"); err != nil {
		return err
	}
	for _, w := range s.windows {
		if w.class == name {
			return WindowsError{Code: -2147023484} // ERROR_CLASS_HAS_WINDOWS
		}
	}
	delete(s.classes, name)
	return nil
}

func (s *fakeSys) CreateWindowExW(exStyle uint32, class string, style uint32, x, y, width, height int32, parent HWND, hinstance HINSTANCE) (HWND, error) {
	if exStyle != 0 || hinstance != 0x400000 {
		panic("CreateWindowExW: wrong style or module")
	}
	if _, ok := s.classes[class]; !ok {
		return 0, WindowsError{Code: errNoClass}
	}
	if _, err := s.window("CreateWindowExW", parent); err != nil {
		return 0, err
	}
	s.lastHWND++
	hwnd := s.lastHWND
	s.posts.open(hwnd)
	s.windows[hwnd] = &fakeWindow{
		hwnd: hwnd, parent: parent, class: class, style: style,
		x: x, y: y, w: width, h: height, created: [4]int32{x, y, width, height}, visible: style&WS_VISIBLE != 0,
	}
	// A window that ends in here is not returned, and its number is not given out before:
	// TestNativeWindowEndsInsideItsCreation.
	outer := s.creating
	s.creating = hwnd
	window := s.at("CreateWindowExW", hwnd)
	s.send(hwnd, WM_NCCREATE, 0, 0)
	err := s.call("CreateWindowExW")
	s.creating = outer
	if err != nil {
		s.destroy(hwnd)
		return 0, err
	}
	if _, err := window(); err != nil {
		if reuseNumbers {
			s.strangers[hwnd] = &fakeWindow{hwnd: hwnd, w: 888, h: 888, visible: true}
		}
		return 0, err
	}
	return hwnd, nil
}

func (s *fakeSys) DestroyWindow(hwnd HWND) error {
	window := s.at("DestroyWindow", hwnd)
	if err := s.call("DestroyWindow"); err != nil {
		return err
	}
	if _, err := window(); err != nil {
		return err
	}
	s.destroy(hwnd)
	return nil
}

func (s *fakeSys) SetWindowPos(hwnd, after HWND, x, y, cx, cy int32, flags uint32) error {
	window := s.at("SetWindowPos", hwnd)
	w, err := window()
	if err != nil {
		return err
	}
	if err := s.call("SetWindowPos"); err != nil {
		return err
	}
	if w.gone {
		return WindowsError{Code: errInvalidWindow}
	}
	if after != HWND_TOP {
		panic("SetWindowPos: not on top")
	}
	w.positionFlags = append(w.positionFlags, flags)
	if flags&SWP_NOMOVE == 0 {
		w.x, w.y = x, y
	}
	if flags&SWP_NOSIZE == 0 {
		w.w, w.h = cx, cy
	}
	return nil
}

// GetClientRect reads the size first: that the window ends inside it does not show.
func (s *fakeSys) GetClientRect(hwnd HWND) (RECT, error) {
	w, err := s.window("GetClientRect", hwnd)
	if err != nil {
		return RECT{}, err
	}
	rect := RECT{Right: w.w, Bottom: w.h}
	return rect, s.call("GetClientRect")
}

func (s *fakeSys) MapWindowPoints(from, to HWND, points []POINT) int32 {
	window := s.at("MapWindowPoints", from)
	_ = s.at("MapWindowPoints", to)
	_ = s.call("MapWindowPoints")
	w, err := window()
	if err != nil || w.parent != to {
		return 0
	}
	for i := range points {
		points[i].X += w.x
		points[i].Y += w.y
	}
	return 1
}

func (s *fakeSys) ShowWindow(hwnd HWND, command int32) bool {
	window := s.at("ShowWindow", hwnd)
	_ = s.call(fmt.Sprintf("ShowWindow(%d)", command))
	w, err := window()
	if err != nil {
		return false
	}
	was := w.visible
	w.visible = command != SW_HIDE
	return was
}

func (s *fakeSys) SetFocus(hwnd HWND) (HWND, error) {
	window := s.at("SetFocus", hwnd)
	if err := s.call("SetFocus"); err != nil {
		return 0, err
	}
	if _, err := window(); err != nil {
		return 0, err
	}
	was := s.focus
	s.focus = hwnd
	return was, nil
}

func (s *fakeSys) GetWindow(hwnd HWND, command uint32) (HWND, error) {
	_ = s.at("GetWindow", hwnd)
	if err := s.call("GetWindow"); err != nil {
		return 0, err
	}
	if children := s.children(hwnd); command == GW_CHILD && len(children) > 0 {
		return children[len(children)-1].hwnd, nil
	}
	return 0, WindowsError{}
}

func (s *fakeSys) IsChild(parent, hwnd HWND) bool {
	s.checkThread()
	for w := s.windows[hwnd]; w != nil; w = s.windows[w.parent] {
		if w.parent == parent {
			return true
		}
	}
	return false
}

func (s *fakeSys) GetParent(child HWND) HWND {
	s.checkThread()
	return s.windows[child].parent
}

func (s *fakeSys) SetParent(child, parent HWND) (HWND, error) {
	childWindow := s.at("SetParent", child)
	parentWindow := s.at("SetParent", parent)
	if before := s.on["SetParentBefore"]; before != nil {
		delete(s.on, "SetParentBefore")
		before()
	}
	w, err := childWindow()
	if err != nil {
		return 0, err
	}
	if _, err := parentWindow(); err != nil {
		return 0, err
	}
	// Decide whether the move takes effect before the callback. A
	// nested failure may remove its own error while this call runs.
	err = s.fail["SetParent"]
	if err == nil {
		err = s.fail[fmt.Sprintf("SetParent#%d", s.count["SetParent"]+1)]
	}
	if err != nil {
		_ = s.call("SetParent")
		return 0, err
	}
	w.parent, parent = parent, w.parent
	return parent, s.call("SetParent")
}

func (s *fakeSys) DefWindowProcW(HWND, uint32, uintptr, uintptr) uintptr {
	s.checkThread()
	return 7
}

func (s *fakeSys) SendMessageW(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	window := s.at("SendMessageW", hwnd)
	_ = s.call(fmt.Sprintf("SendMessageW(%#x)", msg))
	if _, err := window(); err != nil {
		return 0
	}
	result := s.send(hwnd, msg, wparam, lparam)
	if after := s.on["SendAfter"]; after != nil {
		delete(s.on, "SendAfter")
		after()
	}
	return result
}

func (s *fakeSys) GetMessageA(msg *MSG) (int32, error) {
	_ = s.call("GetMessageA")
	if s.getFail {
		return -1, WindowsError{Code: errInvalidWindow, Message: "last"}
	}
	s.queue = append(s.queue, s.posts.take(s)...)
	if len(s.queue) == 0 {
		panic("GetMessageA would wait for ever")
	}
	if s.queue[0] == nil {
		s.queue = s.queue[1:]
		return 0, nil
	}
	msg.Message = 0xC000
	return 1, nil
}

func (s *fakeSys) TranslateMessage(*MSG) bool { s.checkThread(); return false }

func (s *fakeSys) DispatchMessageA(msg *MSG) uintptr {
	if msg.Message != 0xC000 {
		panic("DispatchMessageA without a message")
	}
	message := s.queue[0]
	s.queue = s.queue[1:]
	message()
	_ = s.call("DispatchMessageA")
	return 0
}

func (s *fakeSys) SetWindowSubclass(hwnd HWND, proc *SubclassProc, uid, ref uintptr) bool {
	window := s.at("SetWindowSubclass", hwnd)
	same := func(sub fakeSubclass) bool { return sub.proc == proc && sub.uid == uid }
	refused := s.noSubclass
	switch {
	case proc == mainThreadDispatcherProc:
		_ = s.call("SetDispatcher")
	case ref != 0:
		_ = s.call("SetWindowSubclass")
	default:
		// The calls of windowLife send no message and are not upstream, so they do not show.
		refused = s.noWatch
	}
	w, err := window()
	if err != nil || refused {
		return false
	}
	if i := slices.IndexFunc(w.subclasses, same); i >= 0 {
		w.subclasses[i].ref = ref
		return true
	}
	w.subclasses = append(w.subclasses, fakeSubclass{proc, uid, ref})
	return true
}

func (s *fakeSys) RemoveWindowSubclass(hwnd HWND, proc *SubclassProc, uid uintptr) bool {
	window := s.at("RemoveWindowSubclass", hwnd)
	var refused error
	if proc == parentSubclassProc { // that is windowLife, see SetWindowSubclass
		refused = s.hidden("Unwatch")
	} else {
		_ = s.call("RemoveWindowSubclass")
	}
	w, err := window()
	if err != nil || refused != nil || s.stuck {
		return false
	}
	before := len(w.subclasses)
	w.subclasses = slices.DeleteFunc(w.subclasses, func(sub fakeSubclass) bool {
		return sub.proc == proc && sub.uid == uid
	})
	return len(w.subclasses) != before
}

func (s *fakeSys) DefSubclassProc(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if len(s.chain) == 0 || s.chain[len(s.chain)-1].hwnd != hwnd {
		panic("DefSubclassProc outside a subclass procedure")
	}
	_ = s.at("DefSubclassProc", hwnd)
	if sub := s.chain[len(s.chain)-1].sub; sub.proc != parentSubclassProc || sub.ref != 0 {
		s.calls = append(s.calls, "DefSubclassProc")
	}
	return s.dispatch(hwnd, s.chain[len(s.chain)-1].rest, msg, wparam, lparam)
}

func (s *fakeSys) CoInitializeEx(coInit uint32) error {
	if coInit != COINIT_APARTMENTTHREADED {
		panic("CoInitializeEx: not a single-threaded apartment")
	}
	return s.call("CoInitializeEx")
}

func (s *fakeSys) GetUserDefaultUILanguage() uint16 { return 0x409 }

func (s *fakeSys) LCIDToLocaleName(locale uint32, flags uint32) string {
	if locale != 0x409 || flags != LOCALE_ALLOW_NEUTRAL_NAMES {
		panic("LCIDToLocaleName: wrong arguments")
	}
	return "en-US"
}

func (s *fakeSys) ErrorMessage(code HRESULT) string {
	return fmt.Sprintf("message %08x", uint32(code))
}

func (s *fakeSys) CreateCoreWebView2EnvironmentWithOptions(folder *string, data string, options EnvironmentOptions, completed EnvironmentCompleted) error {
	s.browserFolder, s.dataFolder, s.options = folder, data, options
	deliver := func() HRESULT {
		var env Environment
		if !s.envNil {
			object := newObject(s, "Environment")
			env = &fakeEnvironment{object}
			defer object.Release()
		}
		return completed(s.envHR, env)
	}
	return s.request("CreateCoreWebView2EnvironmentWithOptions", deliver)
}

// request makes an asynchronous call: it answers as the test wants, then fails if it does.
func (s *fakeSys) request(op string, deliver func() HRESULT) error {
	invoke := func() { s.answers = append(s.answers, deliver()) }
	switch s.answer {
	case "inline":
		invoke()
	case "posted":
		if s.fail[op] == nil {
			s.queue = append(s.queue, func() {}, invoke)
		}
	case "twice":
		s.queue = append(s.queue, func() { invoke(); invoke() })
	case "never":
		s.late = append(s.late, deliver)
	}
	return s.call(op)
}

func (s *fakeSys) GetAvailableCoreWebView2BrowserVersionString(folder *string) (string, error) {
	if folder != nil {
		panic("version of a fixed folder")
	}
	return "120.0.0.0", s.call("GetAvailableCoreWebView2BrowserVersionString")
}

func (s *fakeSys) HasGetDpiForWindow() bool { return s.hasDpiForWindow }
func (s *fakeSys) GetDpiForWindow(hwnd HWND) uint32 {
	_, _ = s.window("GetDpiForWindow", hwnd)
	_ = s.call("GetDpiForWindow")
	return s.dpiForWindow
}
func (s *fakeSys) HasGetDpiForMonitor() bool { return s.hasDpiForMonitor }
func (s *fakeSys) GetDC(hwnd HWND) HDC       { _ = s.at("GetDC", hwnd); return s.dc }
func (s *fakeSys) IsProcessDPIAware() bool   { return s.dpiAware }
func (s *fakeSys) GetDeviceCaps(_ HDC, i int32) int32 {
	if i != LOGPIXELSX {
		panic("GetDeviceCaps: wrong index")
	}
	return s.deviceCaps
}
func (s *fakeSys) MonitorFromWindow(hwnd HWND, flags uint32) HMONITOR {
	_ = s.at("MonitorFromWindow", hwnd)
	if flags != MONITOR_DEFAULTTONEAREST {
		panic("MonitorFromWindow: wrong flags")
	}
	return s.monitor
}
func (s *fakeSys) GetDpiForMonitor(_ HMONITOR, kind uint32) (uint32, uint32, HRESULT) {
	if kind != MDT_EFFECTIVE_DPI {
		panic("GetDpiForMonitor: wrong type")
	}
	return s.dpiForMonitor, s.dpiForMonitor + 1, s.monitorHR
}
func (s *fakeSys) OsVersion() OsVersion { return s.os }

// --- COM ---

// fakeObject is the identity of an object. Its interfaces share the count, as in COM.
type fakeObject struct {
	sys     *fakeSys
	name    string
	refs    int
	onFinal func()
}

func newObject(s *fakeSys, name string) *fakeObject {
	o := &fakeObject{sys: s, name: name, refs: 1}
	s.objects = append(s.objects, o)
	return o
}

func (o *fakeObject) alive(op string) {
	o.sys.checkThread()
	if o.refs <= 0 {
		panic(fmt.Sprintf("%s.%s on an object without references", o.name, op))
	}
}

func (o *fakeObject) AddRef() { o.alive("AddRef"); o.refs++ }

func (o *fakeObject) Release() {
	o.alive("Release")
	o.refs--
	if o.refs == 0 && o.onFinal != nil {
		o.onFinal()
	}
}

// method runs a COM method. The object must be there before it and after it.
func (o *fakeObject) method(name string) error {
	o.alive(name)
	err := o.sys.call(name)
	o.alive(name + " (while it runs)")
	return err
}

// cast is QueryInterface.
func (o *fakeObject) cast(name string) bool {
	o.alive("QueryInterface")
	if o.sys.missing[name] {
		return false
	}
	o.refs++
	return true
}

func (o *fakeObject) castResult(name string) error {
	if err := o.method("As" + name); err != nil {
		return err
	}
	if !o.cast(name) {
		return WindowsError{Code: E_NOINTERFACE, Message: "No such interface supported"}
	}
	return nil
}

type fakeEnvironment struct{ *fakeObject }

func (e *fakeEnvironment) AsEnvironment10() (Environment10, bool) {
	return e, e.cast("Environment10")
}

func (e *fakeEnvironment) CreateCoreWebView2ControllerOptions() (ControllerOptions, error) {
	if err := e.method("CreateCoreWebView2ControllerOptions"); err != nil {
		return nil, err
	}
	return &fakeOptions{newObject(e.sys, "ControllerOptions")}, nil
}

func (e *fakeEnvironment) CreateCoreWebView2ControllerWithOptions(hwnd HWND, options ControllerOptions, completed ControllerCompleted) error {
	options.(*fakeOptions).alive("use")
	return e.create("CreateCoreWebView2ControllerWithOptions", hwnd, completed)
}

func (e *fakeEnvironment) CreateCoreWebView2Controller(hwnd HWND, completed ControllerCompleted) error {
	return e.create("CreateCoreWebView2Controller", hwnd, completed)
}

func (e *fakeEnvironment) create(op string, hwnd HWND, completed ControllerCompleted) error {
	e.alive(op)
	s := e.sys
	window, err := s.window(op, hwnd)
	if err != nil {
		return err
	}
	// Real WebView2 answers E_ABORT at once when the window is destroyed first.
	open := true
	if s.answer == "posted" {
		window.abort = func() {
			if open {
				open = false
				s.answers = append(s.answers, completed(-2147467260, nil))
			}
		}
	}
	err = s.request(op, func() HRESULT {
		if !open {
			return S_OK
		}
		open = s.answer == "twice"
		if s.controllerNil {
			return completed(s.controllerHR, nil)
		}
		c := &fakeController{fakeObject: newObject(s, "Controller"), hwnd: hwnd, bounds: RECT{Right: -1}, focusReason: -1}
		c.webview = &fakeWebView{fakeObject: newObject(s, "WebView2"), controller: c, settings: map[string]any{}, theme: -1, memory: -1}
		// WebView2 keeps the web view of a controller until that is closed.
		c.onFinal = c.close
		s.controllers = append(s.controllers, c)
		for range s.inner {
			s.windows[s.addParent(10, 10)].parent = hwnd
		}
		defer c.Release()
		return completed(s.controllerHR, c)
	})
	e.alive(op + " (while it runs)")
	return err
}

type fakeOptions struct{ *fakeObject }

func (o *fakeOptions) AsControllerOptions3() (ControllerOptions3, bool) {
	return o, o.cast("ControllerOptions3")
}
func (o *fakeOptions) SetDefaultBackgroundColor(c Color) error {
	return o.method(fmt.Sprintf("Options.SetDefaultBackgroundColor(%v)", c))
}
func (o *fakeOptions) SetIsInPrivateModeEnabled(v bool) error {
	return o.method(fmt.Sprintf("SetIsInPrivateModeEnabled(%v)", v))
}
func (o *fakeOptions) SetProfileName(v string) error {
	return o.method(fmt.Sprintf("SetProfileName(%s)", v))
}

type fakeController struct {
	*fakeObject
	hwnd        HWND
	webview     *fakeWebView
	closed      int // 1 once the page is closed, by Close or by the last Release
	closeCalls  int
	bounds      RECT
	visible     bool
	focusReason int32
	moved       int
	background  *Color
}

func (c *fakeController) close() {
	if c.closed == 0 {
		c.closed++
		c.webview.dropHandlers()
		c.webview.Release()
	}
}

// method fails after Close, as in WebView2.
func (c *fakeController) method(name string) error {
	if err := c.fakeObject.method(name); err != nil {
		return err
	}
	if c.closed > 0 {
		return WindowsError{Code: errClosed}
	}
	return nil
}

func (c *fakeController) Close() error {
	c.closeCalls++
	err := c.fakeObject.method("Controller.Close")
	c.close()
	return err
}
func (c *fakeController) CoreWebView2() (WebView2, error) {
	if err := c.method("CoreWebView2"); err != nil {
		return nil, err
	}
	c.webview.AddRef()
	return c.webview, nil
}
func (c *fakeController) AsController2() (Controller2, error) {
	if err := c.castResult("Controller2"); err != nil {
		return nil, err
	}
	return c, nil
}
func (c *fakeController) SetDefaultBackgroundColor(color Color) error {
	c.background = &color
	return c.method("Controller2.SetDefaultBackgroundColor")
}
func (c *fakeController) Bounds() (RECT, error) {
	return c.bounds, c.method("Controller.Bounds")
}
func (c *fakeController) SetBounds(r RECT) error {
	c.bounds = r
	return c.method("Controller.SetBounds")
}
func (c *fakeController) ParentWindow() (HWND, error) {
	return c.hwnd, c.method("ParentWindow")
}
func (c *fakeController) SetIsVisible(v bool) error {
	c.visible = v
	return c.method(fmt.Sprintf("SetIsVisible(%v)", v))
}
func (c *fakeController) MoveFocus(reason int32) error {
	c.focusReason = reason
	return c.method("MoveFocus")
}
func (c *fakeController) NotifyParentWindowPositionChanged() error {
	c.moved++
	return c.method("NotifyParentWindowPositionChanged")
}

type fakeWebView struct {
	profileName string
	*fakeObject
	controller *fakeController
	settings   map[string]any
	order      []string
	theme      int32
	memory     int32
	url, html  string
	devtools   int
	fakeEvents
}

func (w *fakeWebView) Settings() (Settings, error) {
	if err := w.method("Settings"); err != nil {
		return nil, err
	}
	return &fakeSettings{newObject(w.sys, "Settings"), w}, nil
}
func (w *fakeWebView) Navigate(url string) error {
	w.url = url
	return w.method("Navigate")
}
func (w *fakeWebView) NavigateToString(html string) error {
	w.html = html
	return w.method("NavigateToString")
}
func (w *fakeWebView) OpenDevToolsWindow() error {
	w.devtools++
	return w.method("OpenDevToolsWindow")
}
func (w *fakeWebView) AsWebView13() (WebView13, error) {
	if err := w.castResult("WebView13"); err != nil {
		return nil, err
	}
	return w, nil
}
func (w *fakeWebView) AsWebView19() (WebView19, error) {
	if err := w.castResult("WebView19"); err != nil {
		return nil, err
	}
	return w, nil
}
func (w *fakeWebView) Profile() (Profile, error) {
	if err := w.method("Profile"); err != nil {
		return nil, err
	}
	return &fakeProfile{newObject(w.sys, "Profile"), w}, nil
}
func (w *fakeWebView) SetMemoryUsageTargetLevel(level int32) error {
	w.memory = level
	return w.method("SetMemoryUsageTargetLevel")
}

type fakeProfile struct {
	*fakeObject
	webview *fakeWebView
}

func (p *fakeProfile) ProfileName() (string, error) {
	return p.webview.profileName, p.method("ProfileName")
}

func (p *fakeProfile) SetPreferredColorScheme(scheme int32) error {
	p.webview.theme = scheme
	return p.method("SetPreferredColorScheme")
}

type fakeSettings struct {
	*fakeObject
	webview *fakeWebView
}

func (s *fakeSettings) set(name string, v any) error {
	s.webview.settings[name] = v
	s.webview.order = append(s.webview.order, name)
	return s.method(name)
}
func (s *fakeSettings) SetIsStatusBarEnabled(v bool) error { return s.set("SetIsStatusBarEnabled", v) }
func (s *fakeSettings) SetAreDefaultContextMenusEnabled(v bool) error {
	return s.set("SetAreDefaultContextMenusEnabled", v)
}
func (s *fakeSettings) SetIsZoomControlEnabled(v bool) error {
	return s.set("SetIsZoomControlEnabled", v)
}
func (s *fakeSettings) SetAreDevToolsEnabled(v bool) error { return s.set("SetAreDevToolsEnabled", v) }
func (s *fakeSettings) SetIsScriptEnabled(v bool) error    { return s.set("SetIsScriptEnabled", v) }
func (s *fakeSettings) SetUserAgent(v string) error        { return s.set("SetUserAgent", v) }
func (s *fakeSettings) SetAreBrowserAcceleratorKeysEnabled(v bool) error {
	return s.set("SetAreBrowserAcceleratorKeysEnabled", v)
}
func (s *fakeSettings) SetIsGeneralAutofillEnabled(v bool) error {
	return s.set("SetIsGeneralAutofillEnabled", v)
}
func (s *fakeSettings) SetIsPinchZoomEnabled(v bool) error { return s.set("SetIsPinchZoomEnabled", v) }
func (s *fakeSettings) SetIsSwipeNavigationEnabled(v bool) error {
	return s.set("SetIsSwipeNavigationEnabled", v)
}
func (s *fakeSettings) SetIsNonClientRegionSupportEnabled(v bool) error {
	return s.set("SetIsNonClientRegionSupportEnabled", v)
}
func (s *fakeSettings) AsSettings2() (Settings2, bool) { return s, s.cast("Settings2") }
func (s *fakeSettings) AsSettings3() (Settings3, bool) { return s, s.cast("Settings3") }
func (s *fakeSettings) AsSettings4() (Settings4, bool) { return s, s.cast("Settings4") }
func (s *fakeSettings) AsSettings5() (Settings5, bool) { return s, s.cast("Settings5") }
func (s *fakeSettings) AsSettings6() (Settings6, bool) { return s, s.cast("Settings6") }
func (s *fakeSettings) AsSettings9() (Settings9, bool) { return s, s.cast("Settings9") }

// --- Handlers ---

// fakeHandlers records the calls of slice W4 between the native ones, and like the real
// one it takes the custom protocols out of the attributes.
type fakeHandlers struct {
	sys      *fakeSys
	url      string
	headers  *wry.HeaderMap
	protocol string
	revoked  int
	cell     *DragDropCell
}

func (h *fakeHandlers) call(webview WebView2, name string) error {
	webview.(*fakeWebView).alive(name)
	return h.sys.call(name)
}
func (h *fakeHandlers) AttachHandlers(hwnd HWND, webview WebView2, _ *wry.WebViewAttributes, env Environment) error {
	env.(*fakeEnvironment).alive("AttachHandlers")
	if h.sys.windows[hwnd] == nil {
		panic("AttachHandlers: no window")
	}
	return h.call(webview, "AttachHandlers")
}
func (h *fakeHandlers) AttachIPCHandler(webview WebView2, handler func(wry.Request[string]), _ func() bool) error {
	if handler == nil {
		panic("no handler")
	}
	return h.call(webview, "AttachIPCHandler")
}
func (h *fakeHandlers) AttachCustomProtocolHandler(webview WebView2, _ Environment, _ HWND, id, httpOrHTTPS string, attributes *wry.WebViewAttributes) error {
	h.protocol = httpOrHTTPS + " " + id
	clear(attributes.CustomProtocols)
	attributes.CustomProtocols = nil
	return h.call(webview, "AttachCustomProtocolHandler")
}
func (h *fakeHandlers) AddScriptToExecuteOnDocumentCreated(webview WebView2, js string, _ func() bool) error {
	return h.call(webview, "AddScript("+js+")")
}
func (h *fakeHandlers) AttachClipboardPermission(webview WebView2) error {
	return h.call(webview, "AttachClipboardPermission")
}
func (h *fakeHandlers) AttachPermissionHandler(webview WebView2, handler func(wry.PermissionKind) wry.PermissionResponse) error {
	if handler == nil {
		panic("no handler")
	}
	return h.call(webview, "AttachPermissionHandler")
}
func (h *fakeHandlers) LoadURLWithHeaders(webview WebView2, _ Environment, url string, headers *wry.HeaderMap) error {
	h.url, h.headers = url, headers
	return h.call(webview, "LoadURLWithHeaders")
}
func (h *fakeHandlers) LoadExtensions(webview WebView2, path string) error {
	return h.call(webview, "LoadExtensions("+path+")")
}
func (h *fakeHandlers) AttachDragDrop(hwnd HWND, controller Controller, _ func(wry.DragDropEvent) bool) *DragDropCell {
	controller.(*fakeController).alive("AttachDragDrop")
	h.cell = NewDragDropCell(func() {
		h.revoked++
		if h.sys.windows[hwnd] == nil {
			panic("drop targets revoked after their window was destroyed")
		}
		_ = h.sys.call("RevokeDragDrop")
	})
	// The dispatcher subclass of the container has the other half of the cell.
	h.sys.windows[hwnd].subclasses = append(h.sys.windows[hwnd].subclasses, fakeSubclass{proc: &SubclassProc{
		Fn: func(_ Sys, hwnd HWND, msg uint32, w, l, _, _ uintptr) uintptr {
			if msg == WM_DESTROY {
				window := h.sys.windows[hwnd]
				h.cell.Take()
				if window.gone {
					return 0
				}
			}
			return h.sys.DefSubclassProc(hwnd, msg, w, l)
		},
	}})
	_ = h.sys.call("AttachDragDrop")
	return h.cell
}

type fakeHandle struct {
	raw any
	err error
}

func (h fakeHandle) WindowHandle() (any, error) { return h.raw, h.err }

// --- Checks ---

// checkReleased fails if anything of the package or of WebView2 is left.
func (s *fakeSys) checkReleased(t *testing.T) {
	t.Helper()
	for _, o := range s.objects {
		if o.refs != 0 {
			t.Errorf("%s still has %d references", o.name, o.refs)
		}
	}
	for _, c := range s.controllers {
		if c.closed != 1 {
			t.Errorf("a controller was closed %d times", c.closed)
		}
	}
	for hwnd, w := range s.windows {
		if len(w.subclasses) != 0 && w.class == "" {
			t.Errorf("window %d is still subclassed", hwnd)
		}
	}
	s.checkTables(t)
}

// checkTables fails if a table of the package still has something of this system that
// belongs to no living window.
func (s *fakeSys) checkTables(t *testing.T) {
	t.Helper()
	for _, e := range subclassEntries {
		if e.parent.sys == Sys(s) {
			t.Errorf("a box for window %d is left", e.parent.hwnd)
		}
	}
	for key, life := range windowLives {
		if key.sys != Sys(s) {
			continue
		}
		if s.windows[key.hwnd] == nil {
			t.Errorf("window %d is still known", key.hwnd)
		}
		if life.slot != 0 {
			t.Errorf("window %d still has a slot", key.hwnd)
		}
	}
	for _, bad := range s.posts.bad() {
		t.Error(bad)
	}
	if len(s.touched)+len(s.unknown) != 0 {
		t.Errorf("calls on windows that are gone: %v %v", s.touched, s.unknown)
	}
}
