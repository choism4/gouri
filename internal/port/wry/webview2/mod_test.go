// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/choism4/gouri/internal/port/dpi"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

func ptr[T any](v T) *T { return &v }

// scene is a parent window and what goes into a web view on it.
type scene struct {
	sys        *fakeSys
	handlers   *fakeHandlers
	host       Host
	parent     HWND
	child      bool
	attributes wry.WebViewAttributes
	platform   wry.PlatformSpecificWebViewAttributes
}

// realHandlers makes the next scenes use the translated handlers. It is the path of a
// folder with two extensions, "a" and "b".
var realHandlers string

func withRealHandlers(t *testing.T) {
	realHandlers = t.TempDir()
	t.Cleanup(func() { realHandlers = "" })
	for _, name := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(realHandlers, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func newScene(child bool) *scene {
	sys := newFakeSys()
	s := &scene{sys: sys, handlers: &fakeHandlers{sys: sys}, child: child, parent: sys.addParent(800, 600)}
	s.host = Host{Sys: sys, Handlers: s.handlers}
	if realHandlers != "" {
		s.host.Handlers = nil
	}
	s.attributes = wry.DefaultWebViewAttributes()
	s.platform = wry.DefaultPlatformSpecificWebViewAttributes()
	return s
}

// everything sets each attribute that leads to a native call.
func (s *scene) everything() *scene {
	a, p := &s.attributes, &s.platform
	a.ID = ptr("main")
	a.URL = ptr("app://localhost/index.html")
	a.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": nil}
	a.UserAgent = ptr("agent")
	a.BackgroundColor = &wry.RGBA{R: 1, G: 2, B: 3, A: 4}
	a.IPCHandler = func(wry.Request[string]) {}
	a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { return 0 }
	a.DragDropHandler = func(wry.DragDropEvent) bool { return false }
	a.Clipboard = true
	a.InitializationScripts = []wry.InitializationScript{{Script: "one"}, {Script: "two"}}
	a.Bounds = &wry.Rect{Position: tao.PhysicalPosition{X: 30, Y: 40}, Size: wry.PhysicalSize{Width: 500, Height: 300}}
	p.Theme = ptr(wry.ThemeDark)
	p.BrowserAcceleratorKeys = false
	p.ProfileName = ptr("work")
	p.BrowserExtensionsEnabled = true
	p.ExtensionPath = ptr("dir")
	if realHandlers != "" {
		sys := s.sys
		sys.inner = 2
		p.ExtensionPath = &realHandlers
		a.DocumentTitleChangedHandler = func(string) {}
		a.OnPageLoadHandler = func(wry.PageLoadEvent, string) {}
		a.NavigationHandler = func(string) bool { return true }
		a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { return nil }
		a.DownloadStartedHandler = func(string, *string) bool { return true }
	}
	return s
}

func (s *scene) open() (InnerWebView, error) {
	if s.child {
		return NewAsChild(s.host, fakeHandle{raw: s.parent}, s.attributes, s.platform)
	}
	return New(s.host, fakeHandle{raw: s.parent}, s.attributes, s.platform)
}

func (s *scene) mustOpen(t *testing.T) InnerWebView {
	t.Helper()
	w, err := s.open()
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (s *scene) controller() *fakeController { return s.sys.controllers[len(s.sys.controllers)-1] }

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

func eachKind(t *testing.T, f func(t *testing.T, child bool)) {
	t.Run("fills parent", func(t *testing.T) { f(t, false) })
	t.Run("child", func(t *testing.T) { f(t, true) })
}

// ops returns every call by its place, as name#n, without the ones that only forward.
func ops(calls []string) []string {
	var out []string
	count := map[string]int{}
	for _, c := range calls {
		if c == "DefSubclassProc" {
			continue
		}
		op, _, _ := strings.Cut(c, "(")
		count[op]++
		out = append(out, fmt.Sprintf("%s#%d", op, count[op]))
	}
	return out
}

func TestCreationOrder(t *testing.T) {
	s := newScene(false).everything()
	w := s.mustOpen(t)
	equal(t, "calls", s.sys.calls, []string{
		"CoInitializeEx", "RegisterClassExW", "GetDpiForWindow", "GetClientRect", "CreateWindowExW", "SetWindowPos",
		"CreateCoreWebView2EnvironmentWithOptions", "GetMessageA", "DispatchMessageA", "GetMessageA", "DispatchMessageA",
		"CreateCoreWebView2ControllerOptions", "Options.SetDefaultBackgroundColor({255 1 2 3})",
		"SetIsInPrivateModeEnabled(false)", "SetProfileName(work)",
		"CreateCoreWebView2ControllerWithOptions", "GetMessageA", "DispatchMessageA", "GetMessageA", "DispatchMessageA",
		"CoreWebView2", "AsWebView13", "Profile", "SetPreferredColorScheme",
		"AsController2", "Controller2.SetDefaultBackgroundColor",
		"Settings", "SetIsStatusBarEnabled", "SetAreDefaultContextMenusEnabled", "SetIsZoomControlEnabled",
		"SetAreDevToolsEnabled", "SetIsScriptEnabled", "SetUserAgent", "SetAreBrowserAcceleratorKeysEnabled",
		"SetIsGeneralAutofillEnabled", "SetIsPinchZoomEnabled", "SetIsSwipeNavigationEnabled", "SetIsNonClientRegionSupportEnabled",
		"AttachHandlers", "AttachIPCHandler", "AttachCustomProtocolHandler", "AddScript(one)", "AddScript(two)",
		"AttachClipboardPermission", "AttachPermissionHandler", "Navigate",
		"SetWindowSubclass", "SetIsVisible(true)", "MoveFocus", "LoadExtensions(dir)",
		"AttachDragDrop", "GetClientRect", "Controller.SetBounds", "SetWindowPos",
	})
	c := s.controller()
	equal(t, "address", c.webview.url, "http://app.localhost/index.html")
	equal(t, "protocol", s.handlers.protocol, "http main")
	equal(t, "theme", c.webview.theme, COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK)
	equal(t, "background", *c.background, Color{A: 255, R: 1, G: 2, B: 3})
	equal(t, "focus reason", c.focusReason, COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	equal(t, "controller bounds", c.bounds, RECT{Right: 800, Bottom: 600})
	equal(t, "id", w.ID(), "main")
	equal(t, "class", s.sys.windows[w.HWND()].class, "WRY_WEBVIEW")
	equal(t, "class style", s.sys.classes["WRY_WEBVIEW"].Style, CS_HREDRAW|CS_VREDRAW)
	equal(t, "style", s.sys.windows[w.HWND()].style, WS_CHILD|WS_CLIPCHILDREN|WS_VISIBLE)

	// The web view owns one reference to each, the subclass a second controller.
	equal(t, "references", []int{c.refs, c.webview.refs}, []int{2, 2})

	s.sys.calls = nil
	_ = w.Close()
	equal(t, "calls of Close", s.sys.calls, []string{
		"RevokeDragDrop", "Controller.Close", "SendMessageW(0x465)", "DefSubclassProc",
	})
	if s.sys.windows[w.HWND()] == nil {
		t.Error("Close destroyed the container, which belongs to the parent")
	}
	s.sys.checkReleased(t)
	s.sys.destroy(s.parent)
	s.sys.checkReleased(t)
}

func TestCreationAsChild(t *testing.T) {
	s := newScene(true).everything()
	s.sys.dpiForWindow = 192
	s.attributes.Visible, s.attributes.Focused = false, false
	s.attributes.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 10.4, Y: 20.6}, Size: wry.LogicalSize{Width: 100, Height: 50}}

	// The container must not move while the pumps run.
	var seen [][4]int32
	look := func() {
		c := s.sys.children(s.parent)[0]
		seen = append(seen, [4]int32{c.x, c.y, c.w, c.h})
	}
	s.sys.on["GetMessageA#1"], s.sys.on["GetMessageA#3"] = look, look
	w := s.mustOpen(t)
	at := [4]int32{21, 41, 200, 100}
	equal(t, "place in the pumps", seen, [][4]int32{at, at})
	container := s.sys.windows[w.HWND()]
	equal(t, "created at", container.created, at)
	equal(t, "style", container.style, WS_CHILD|WS_CLIPCHILDREN)
	equal(t, "flags", container.positionFlags, []uint32{
		SWP_ASYNCWINDOWPOS | SWP_NOACTIVATE | SWP_NOMOVE | SWP_NOOWNERZORDER | SWP_NOSIZE,
		SWP_ASYNCWINDOWPOS | SWP_NOACTIVATE | SWP_NOZORDER,
	})
	equal(t, "focus reason", s.controller().focusReason, -1)
	equal(t, "subclasses", s.sys.slots(s.parent), 0)
	bounds, err := w.Bounds()
	equal(t, "Bounds", bounds, wry.Rect{Position: tao.PhysicalPosition{X: 21, Y: 41}, Size: wry.PhysicalSize{Width: 200, Height: 100}})
	equal(t, "error", err, nil)

	s.sys.calls = nil
	_ = w.Close()
	equal(t, "calls of Close", s.sys.calls, []string{"RevokeDragDrop", "Controller.Close", "DestroyWindow", "DefSubclassProc", "DefSubclassProc"})
	s.sys.checkReleased(t)
	equal(t, "container", s.sys.windows[w.HWND()], nil)
}

// A child without bounds is created with the defaults of the system, then gets those of wry.
func TestChildWithoutBounds(t *testing.T) {
	s := newScene(true)
	s.attributes.Bounds = nil
	w := s.mustOpen(t)
	equal(t, "created at", s.sys.windows[w.HWND()].created, [4]int32{CW_USEDEFAULT, CW_USEDEFAULT, CW_USEDEFAULT, CW_USEDEFAULT})
	equal(t, "id", w.ID(), fmt.Sprint(w.HWND()))
	_ = w.Close()
	s.sys.checkReleased(t)
}

// Upstream drops the options and Environment10 before it waits, and the environment that
// was given to it before it returns.
func TestReferencesDuringPump(t *testing.T) {
	s := newScene(false).everything()
	given := &fakeEnvironment{newObject(s.sys, "Given")}
	s.platform.Environment = Own[Environment](given)
	s.sys.on["GetMessageA#1"] = func() {
		for _, o := range s.sys.objects {
			want := 0
			if o == given.fakeObject {
				want = 2 // platformAttributes and the function
			}
			equal(t, "references of "+o.name, o.refs, want)
		}
	}
	w := s.mustOpen(t)
	equal(t, "references of the environment", given.refs, 1)
	equal(t, "environments made", s.sys.count["CreateCoreWebView2EnvironmentWithOptions"], 0)
	env := w.Environment()
	equal(t, "references after a getter", given.refs, 2)
	_ = w.Close()
	equal(t, "references after Close", given.refs, 1)
	if !w.Environment().IsEmpty() || !w.Controller().IsEmpty() || !w.WebView().IsEmpty() {
		t.Error("a closed web view gives out references")
	}
	env.Release()
	env.Release()
	s.sys.checkReleased(t)
}

func TestGivenEnvironmentIsUsedUp(t *testing.T) {
	for name, broken := range map[string]func(s *scene){
		"no handle":  func(s *scene) { s.parent = 0 },
		"no host":    func(s *scene) { s.host.Sys = nil },
		"no window":  func(s *scene) { s.sys.fail["CreateWindowExW"] = WindowsError{Code: -1} },
		"controller": func(s *scene) { s.sys.controllerHR = E_UNEXPECTED },
	} {
		t.Run(name, func(t *testing.T) {
			s := newScene(false)
			env := &fakeEnvironment{newObject(s.sys, "Given")}
			s.platform.Environment = Own[Environment](env)
			broken(s)
			if _, err := s.open(); err == nil {
				t.Fatal("no error")
			}
			equal(t, "references", env.refs, 0)
		})
	}
	s := newScene(false)
	s.platform.Environment = &fakeEnvironment{newObject(s.sys, "Raw")}
	_, err := s.open()
	equal(t, "raw environment", err, ErrInvalidEnvironment)
	s.platform.Environment = Owned[Environment]{}
	_, err = s.open()
	equal(t, "empty environment", err, ErrInvalidEnvironment)
}

// ignoredFailures are the calls whose failure upstream ignores.
var ignoredFailures = map[string]bool{
	"CoInitializeEx": true, "GetDpiForWindow": true, "MoveFocus": true,
	"SetWindowSubclass": true, "GetMessageA": true, "DispatchMessageA": true, "AttachDragDrop": true,
	"GetClassInfoExW": true,
}

// Every call of the creation fails once. What is left must be what upstream leaves: the
// container on its parent and, if the parent was subclassed, the web view on it.
func TestFailureOfEachCall(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		probe := newScene(child).everything()
		w := probe.mustOpen(t)
		list := ops(probe.sys.calls)
		_ = w.Close()
		attached := slices.Index(list, "SetWindowSubclass#1")
		built := slices.Index(list, "AttachDragDrop#1")
		for i, op := range list {
			name, _, _ := strings.Cut(op, "#")
			t.Run(op, func(t *testing.T) {
				s := newScene(child).everything()
				want := WindowsError{Code: -2147467259, Message: op}
				s.sys.fail[op] = want
				if name == "RegisterClassExW" { // ignored, but there is no class then
					want = WindowsError{Code: errNoClass}
				}
				w, err := s.open()
				if ignoredFailures[name] {
					if err != nil {
						t.Fatalf("upstream ignores this error: %v", err)
					}
					_ = w.Close()
					s.sys.checkReleased(t)
					return
				}
				equal(t, "error", err, error(wry.WebView2Error{Err: want}))

				containers := s.sys.children(s.parent)
				live := attached >= 0 && i > attached && i < built
				switch {
				case op == "RegisterClassExW#1" || op == "CreateWindowExW#1" || op == "GetClientRect#1" || child && i > built:
					equal(t, "containers", len(containers), 0)
				default:
					equal(t, "containers", len(containers), 1)
					equal(t, "visible", containers[0].visible, true)
				}
				if live {
					// The web view lives on and follows its parent.
					c := s.controller()
					equal(t, "references", c.refs, 1)
					s.sys.resize(s.parent, 320, 240)
					equal(t, "bounds", c.bounds, RECT{Right: 320, Bottom: 240})
					equal(t, "closed", c.closed, 0)
				} else {
					s.sys.checkReleased(t)
				}
				if len(s.sys.controllers) > 0 {
					closes := 0
					if i > built {
						closes = 1
					}
					equal(t, "calls of Controller.Close", s.controller().closeCalls, closes)
				}
				s.sys.destroy(s.parent)
				s.sys.checkReleased(t)
			})
		}
	})
}

// harmless are the calls that may still come after the window was closed: they take back
// what was made, or are part of the same step on objects that are held.
func creates(op string) bool {
	name, _, _ := strings.Cut(op, "(")
	switch name {
	case "CreateWindowExW", "SetWindowPos", "ShowWindow", "CreateCoreWebView2EnvironmentWithOptions",
		"CreateCoreWebView2ControllerWithOptions", "CreateCoreWebView2Controller", "CoreWebView2",
		"AttachHandlers", "AttachIPCHandler", "AttachCustomProtocolHandler", "AddScript", "AttachClipboardPermission",
		"AttachPermissionHandler", "Navigate", "NavigateToString", "LoadURLWithHeaders", "SetWindowSubclass",
		"SetIsVisible", "MoveFocus", "LoadExtensions", "AttachDragDrop", "SetParent", "Controller.SetBounds":
		return true
	}
	return false
}

// The window closes inside every call of the creation.
func TestCloseInsideCreation(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, answer := range []string{"posted", "inline"} {
			probe := newScene(child).everything()
			probe.sys.answer = answer
			w := probe.mustOpen(t)
			list := ops(probe.sys.calls)
			_ = w.Close()
			for _, op := range list {
				for _, how := range []string{"closing", "destroyed", "both"} {
					t.Run(fmt.Sprintf("%s/%s/%s", answer, op, how), func(t *testing.T) {
						s := newScene(child).everything()
						s.sys.answer = answer
						closed, at := false, 0
						s.host.IsClosed = func() bool { return closed }
						s.sys.on[op] = func() {
							at = len(s.sys.calls)
							closed = how != "destroyed"
							if how != "closing" {
								s.sys.destroy(s.parent)
							}
						}
						w, err := s.open()
						if err == nil {
							t.Fatal("a web view for a closed window")
						}
						if !w.IsClosed() {
							t.Error("an open web view besides the error")
						}
						if !errors.Is(err, ErrWebViewClosed) {
							t.Errorf("error %v", err)
						}
						for _, call := range s.sys.calls[at:] {
							// Closing before the container exists is noticed once it does.
							if creates(call) && !(call == "CreateWindowExW" && !strings.HasPrefix(op, "CoInit")) {
								t.Errorf("%s after the window was closed", call)
							}
						}
						equal(t, "containers", len(s.sys.children(s.parent)), 0)
						equal(t, "drop targets", s.handlers.revoked, s.sys.count["AttachDragDrop"])
						if s.sys.count["CoreWebView2"] > 0 {
							equal(t, "closed", slices.Contains(s.sys.calls, "Controller.Close"), true)
						}
						s.sys.checkReleased(t)
					})
				}
			}
		}
	})
}

func TestParentGoneBeforeCreation(t *testing.T) {
	for _, op := range []string{"CoInitializeEx", "RegisterClassExW", "GetDpiForWindow"} {
		s := newScene(true)
		s.sys.on[op] = func() { s.sys.destroy(s.parent) }
		_, err := s.open()
		equal(t, op, err, ErrWebViewClosed)
		s.sys.checkReleased(t)
	}
}

// --- Completion handlers ---

func TestAnswers(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, answer := range []string{"inline", "posted", "twice"} {
			t.Run(answer, func(t *testing.T) {
				s := newScene(child)
				s.sys.answer = answer
				w := s.mustOpen(t)
				for _, hr := range s.sys.answers {
					equal(t, "result of Invoke", hr, S_OK)
				}
				_ = w.Close()
				s.sys.checkReleased(t)
			})
		}
	})
}

// The wait ends without the answer. The answer then arrives while the error is handled,
// after everything is gone, and once more.
func TestLateAnswer(t *testing.T) {
	quit := func(s *scene) { s.sys.queue = append(s.sys.queue, nil) }
	broken := func(s *scene) { s.sys.getFail = true }
	closed := func(s *scene) { s.sys.queue = append(s.sys.queue, func() { s.sys.destroy(s.parent) }) }
	for _, c := range []struct {
		name string
		end  func(*scene)
		want error
	}{
		{"WM_QUIT", quit, wry.WebView2Error{Err: TaskCanceledError{}}},
		{"GetMessageA", broken, wry.WebView2Error{Err: WindowsError{Code: errInvalidWindow, Message: "last"}}},
		{"window closed", closed, ErrWebViewClosed},
	} {
		for _, stage := range []string{"environment", "controller"} {
			t.Run(c.name+"/"+stage, func(t *testing.T) {
				s := newScene(false)
				s.sys.answer = "never"
				if stage == "controller" {
					s.sys.answer = "inline"
					s.sys.on["CreateCoreWebView2ControllerOptions"] = func() { s.sys.answer = "never" }
				}
				request := map[string]string{"environment": "CreateCoreWebView2EnvironmentWithOptions", "controller": "CreateCoreWebView2ControllerWithOptions"}[stage]
				s.sys.on[request] = func() { c.end(s) }
				_, err := s.open()
				equal(t, "error", err, c.want)
				s.sys.checkReleased(t)
				equal(t, "answers left", len(s.sys.late), 1)
				equal(t, "first answer", s.sys.late[0](), E_UNEXPECTED)
				equal(t, "second answer", s.sys.late[0](), S_OK)
				s.sys.destroy(s.parent)
				s.sys.checkReleased(t)
			})
		}
	}
}

// The answer arrives inside the create call, which then fails.
func TestAnswerAndFailure(t *testing.T) {
	for _, op := range []string{"CreateCoreWebView2EnvironmentWithOptions", "CreateCoreWebView2ControllerWithOptions", "CreateCoreWebView2Controller"} {
		s := newScene(false)
		s.sys.answer = "inline"
		s.sys.missing["Environment10"] = op == "CreateCoreWebView2Controller"
		s.sys.fail[op] = WindowsError{Code: -1}
		_, err := s.open()
		equal(t, op, err, error(wry.WebView2Error{Err: WindowsError{Code: -1}}))
		s.sys.checkReleased(t)
	}
}

func TestResultOfCompletion(t *testing.T) {
	const falseHR HRESULT = 1 // S_FALSE is a success
	pointer := wry.WebView2Error{Err: WindowsError{Code: E_POINTER, Message: "message 80004003"}}
	failed := wry.WebView2Error{Err: WindowsError{Code: E_UNEXPECTED, Message: "message 8000ffff"}}
	for _, c := range []struct {
		name string
		set  func(*fakeSys)
		want error
	}{
		{"environment S_FALSE", func(s *fakeSys) { s.envHR = falseHR }, nil},
		{"controller S_FALSE", func(s *fakeSys) { s.controllerHR = falseHR }, nil},
		{"environment nil", func(s *fakeSys) { s.envNil = true }, pointer},
		{"controller nil", func(s *fakeSys) { s.controllerNil = true }, pointer},
		{"environment error with an object", func(s *fakeSys) { s.envHR = E_UNEXPECTED }, failed},
		{"controller error with an object", func(s *fakeSys) { s.controllerHR = E_UNEXPECTED }, failed},
		{"error without an object", func(s *fakeSys) { s.envHR, s.envNil = E_UNEXPECTED, true }, failed},
		{"no Environment10", func(s *fakeSys) { s.missing["Environment10"] = true }, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newScene(true)
			c.set(s.sys)
			w, err := s.open()
			equal(t, "error", err, c.want)
			_ = w.Close()
			s.sys.checkReleased(t)
		})
	}
}

// --- Closing ---

func TestCopiesCloseOnce(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		s := newScene(child).everything()
		w := s.mustOpen(t)
		dup := w
		s.sys.on["Controller.Close"] = func() { _ = dup.Close() }
		_ = w.Close()
		_ = dup.Close()
		_ = w.Close()
		if !dup.IsClosed() {
			t.Error("the copy is open")
		}
		equal(t, "calls of Controller.Close", s.controller().closeCalls, 1)
		equal(t, "revoked", s.handlers.revoked, 1)
		s.sys.checkReleased(t)
	})
	_ = InnerWebView{}.Close()
}

// The fields live until the window is gone, as upstream drops them last.
func TestCloseKeepsReferencesUntilTheWindowIsGone(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		s := newScene(child)
		w := s.mustOpen(t)
		c := s.controller()
		op := "SendMessageW"
		if child {
			op = "DestroyWindow"
		}
		s.sys.on[op] = func() {
			if c.refs == 0 || c.webview.refs == 0 {
				t.Error("released before the window was gone")
			}
		}
		_ = w.Close()
		equal(t, "calls of "+op, s.sys.count[op], 1)
		s.sys.checkReleased(t)
	})
}

// window.close() in the page, or the end of the parent, takes the container first. Its
// handle may be somebody else's by then.
func TestCloseAfterContainerIsGone(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, parentToo := range []bool{false, true} {
			s := newScene(child).everything()
			w := s.mustOpen(t)
			if parentToo {
				s.sys.destroy(s.parent)
			} else {
				s.sys.destroy(w.HWND())
			}
			equal(t, "revoked", s.handlers.revoked, 1)
			_ = w.Close()
			equal(t, "calls of DestroyWindow", s.sys.count["DestroyWindow"], 0)
			equal(t, "revoked", s.handlers.revoked, 1)
			s.sys.checkReleased(t)
		}
	})
}

type operation struct {
	name string
	run  func(s *scene, w InnerWebView, other HWND) error
}

func operations() []operation {
	message := func(msg uint32) func(*scene, InnerWebView, HWND) error {
		return func(s *scene, _ InnerWebView, _ HWND) error {
			s.sys.send(s.parent, msg, 0, 0)
			return nil
		}
	}
	return []operation{
		{"Bounds", func(_ *scene, w InnerWebView, _ HWND) error { _, err := w.Bounds(); return err }},
		{"SetBounds", func(_ *scene, w InnerWebView, _ HWND) error {
			return w.SetBounds(wry.Rect{Position: tao.PhysicalPosition{X: 5, Y: 6}, Size: wry.PhysicalSize{Width: 70, Height: 80}})
		}},
		{"SetVisible", func(_ *scene, w InnerWebView, _ HWND) error { return w.SetVisible(false) }},
		{"Focus", func(_ *scene, w InnerWebView, _ HWND) error { return w.Focus() }},
		{"FocusParent", func(_ *scene, w InnerWebView, _ HWND) error { return w.FocusParent() }},
		{"Reparent", func(_ *scene, w InnerWebView, other HWND) error { return w.Reparent(other) }},
		{"SetTheme", func(_ *scene, w InnerWebView, _ HWND) error { return w.SetTheme(wry.ThemeLight) }},
		{"SetBackgroundColor", func(_ *scene, w InnerWebView, _ HWND) error { return w.SetBackgroundColor(wry.RGBA{A: 1}) }},
		{"SetMemoryUsageLevel", func(_ *scene, w InnerWebView, _ HWND) error { return w.SetMemoryUsageLevel(wry.MemoryUsageLevelLow) }},
		{"OpenDevtools", func(_ *scene, w InnerWebView, _ HWND) error { w.OpenDevtools(); return nil }},
		{"Close", func(_ *scene, w InnerWebView, _ HWND) error { return w.Close() }},
		{"WM_SIZE", message(WM_SIZE)},
		{"WM_SETFOCUS", message(WM_SETFOCUS)},
		{"WM_MOVE", message(WM_MOVE)},
		{"WM_MOVING", message(WM_MOVING)},
		{"WM_DESTROY", func(s *scene, _ InnerWebView, _ HWND) error { s.sys.destroy(s.parent); return nil }},
	}
}

// The web view, a copy of it or its window closes inside every call of every operation.
func TestCloseInsideOperations(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, o := range operations() {
			probe := newScene(child).everything()
			w := probe.mustOpen(t)
			probe.sys.calls = nil
			if err := o.run(probe, w, probe.sys.addParent(300, 200)); err != nil {
				t.Fatalf("%s: %v", o.name, err)
			}
			list := ops(probe.sys.calls)
			for _, op := range list {
				for how, closes := range map[string]func(s *scene, w, dup InnerWebView){
					"web view": func(_ *scene, w, _ InnerWebView) { _ = w.Close() },
					"copy":     func(_ *scene, _, dup InnerWebView) { _ = dup.Close() },
					"window":   func(s *scene, _, _ InnerWebView) { s.sys.destroy(s.parent) },
					"window, then web view": func(s *scene, w, _ InnerWebView) {
						s.sys.destroy(s.parent)
						_ = w.Close()
					},
					"container":  func(s *scene, w, _ InnerWebView) { s.sys.destroy(w.HWND()) },
					"new parent": func(s *scene, _, _ InnerWebView) { s.sys.destroy(s.sys.lastHWND) },
				} {
					t.Run(o.name+"/"+op+"/"+how, func(t *testing.T) {
						s := newScene(child).everything()
						w := s.mustOpen(t)
						other := s.sys.addParent(300, 200)
						s.sys.calls, s.sys.count, s.sys.unknown = nil, map[string]int{}, nil
						at := -1
						s.sys.on[op] = func() {
							closes(s, w, w)
							at = len(s.sys.calls)
						}
						err := o.run(s, w, other)
						if at < 0 {
							t.Fatal("the call did not happen")
						}
						if w.IsClosed() {
							for _, call := range s.sys.calls[at:] {
								if creates(call) {
									t.Errorf("%s after the web view was closed", call)
								}
							}
							if o.name == "Reparent" && err != ErrWebViewClosed && op != "Controller.SetBounds#1" && !strings.HasPrefix(op, "SetWindowPos") {
								t.Errorf("error %v", err)
							}
						}
						_ = w.Close()
						s.sys.destroy(s.parent)
						s.sys.destroy(other)
						s.sys.checkReleased(t)
					})
				}
			}
		}
	})
}

func TestOperationsAfterClose(t *testing.T) {
	s := newScene(false)
	w := s.mustOpen(t)
	_ = w.Close()
	s.sys.calls = nil
	for _, o := range operations()[:9] {
		equal(t, o.name, o.run(s, w, s.parent), ErrWebViewClosed)
	}
	w.OpenDevtools()
	equal(t, "calls", s.sys.calls, nil)
}

// Each call of each operation fails: the error comes back in the type of wry, and nothing
// is lost.
func TestFailureOfOperations(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, o := range operations()[:9] {
			probe := newScene(child).everything()
			w := probe.mustOpen(t)
			probe.sys.calls = nil
			_ = o.run(probe, w, probe.sys.addParent(300, 200))
			for _, op := range ops(probe.sys.calls) {
				name, _, _ := strings.Cut(op, "#")
				s := newScene(child).everything()
				w := s.mustOpen(t)
				other := s.sys.addParent(300, 200)
				s.sys.count = map[string]int{}
				want := WindowsError{Code: -5, Message: op}
				s.sys.fail[op] = want
				err := o.run(s, w, other)
				switch name {
				case "ShowWindow", "SendMessageW", "SetWindowSubclass", "GetDpiForWindow", "MapWindowPoints":
					equal(t, o.name+"/"+op, err, nil)
				default:
					equal(t, o.name+"/"+op, err, error(wry.WebView2Error{Err: want}))
				}
				_ = w.Close()
				s.sys.destroy(s.parent)
				s.sys.destroy(other)
				s.sys.checkReleased(t)
			}
		}
	})
}

// The subclass that cannot be taken from the parent does no harm: the operation succeeds, a later
// web view on that parent uses it, and the end of the parent is still noticed.
func TestParentSubclassStays(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		used := map[string]bool{}
		for _, o := range operations()[:11] {
			for _, closed := range []bool{false, true} { // the later web view, before the parent ends
				s := newScene(child).everything()
				w := s.mustOpen(t)
				other := s.sys.addParent(300, 200)
				s.sys.count = map[string]int{}
				s.sys.fail["Unwatch"] = WindowsError{Code: -5}
				equal(t, o.name, o.run(s, w, other), nil)
				if s.sys.count["Unwatch"] == 0 {
					continue
				}
				used[o.name] = true
				subclasses := func() int { return len(s.sys.windows[s.parent].subclasses) }
				equal(t, o.name+"/left on the parent", subclasses(), 1)
				equal(t, o.name+"/slots", s.sys.slots(s.parent), 0)

				later := s.mustOpen(t)
				equal(t, o.name+"/with a later web view", subclasses(), 1)
				s.sys.resize(s.parent, 30, 20)
				if !child {
					c := s.sys.controllers[len(s.sys.controllers)-1]
					equal(t, o.name+"/bounds", c.bounds, RECT{Right: 30, Bottom: 20})
				}
				if closed {
					_ = later.Close()
				}
				s.sys.destroy(s.parent)
				if !closed {
					equal(t, o.name+"/gone", later.parent.gone, true)
					equal(t, o.name+"/FocusParent", later.FocusParent(), ErrWebViewClosed)
					_ = later.Close()
				}
				_ = w.Close()
				s.sys.destroy(other)
				s.sys.checkReleased(t)
			}
		}
		equal(t, "operations", used, map[string]bool{"Reparent": true, "Close": true})
	})
}

// --- Parent subclass ---

func TestParentMessages(t *testing.T) {
	s := newScene(false)
	w := s.mustOpen(t)
	c := s.controller()
	var got []uint32
	s.sys.windows[s.parent].parentProc = func(msg uint32, _, _ uintptr) { got = append(got, msg) }
	c.focusReason = -1

	s.sys.resize(s.parent, 640, 480)
	equal(t, "bounds", c.bounds, RECT{Right: 640, Bottom: 480})
	container := s.sys.windows[w.HWND()]
	equal(t, "container", [4]int32{container.x, container.y, container.w, container.h}, [4]int32{0, 0, 640, 480})
	equal(t, "flags", container.positionFlags[len(container.positionFlags)-1], SWP_ASYNCWINDOWPOS|SWP_NOACTIVATE|SWP_NOZORDER)

	s.sys.calls = nil
	s.sys.windows[s.parent].w = 1
	s.sys.send(s.parent, WM_SIZE, SIZE_MINIMIZED, 0)
	equal(t, "minimized", s.sys.calls, []string{"DefSubclassProc"})

	s.sys.send(s.parent, WM_SETFOCUS, 0, 0)
	equal(t, "focus reason", c.focusReason, COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	s.sys.send(s.parent, WM_MOVE, 0, 0)
	s.sys.send(s.parent, WM_MOVING, 0, 0)
	equal(t, "moved", c.moved, 2)
	s.sys.send(s.parent, WM_USER, 0, 0)
	equal(t, "forwarded", got, []uint32{WM_SIZE, WM_SIZE, WM_SETFOCUS, WM_MOVE, WM_MOVING, WM_USER})

	s.sys.fail["GetClientRect"] = WindowsError{}
	s.sys.calls = nil
	s.sys.send(s.parent, WM_SIZE, 0, 0)
	equal(t, "no size", s.sys.calls, []string{"GetClientRect", "DefSubclassProc"})
	_ = w.Close()
	s.sys.checkReleased(t)
}

// Upstream quirk: there is one slot per parent. The second web view takes it, and either
// of them empties it.
func TestQuirkTwoWebViewsFillOneParent(t *testing.T) {
	open := func(t *testing.T) (*scene, [2]InnerWebView, [2]*fakeController) {
		s := newScene(false)
		first := s.mustOpen(t)
		second := s.mustOpen(t)
		return s, [2]InnerWebView{first, second}, [2]*fakeController(s.sys.controllers)
	}
	s, w, c := open(t)
	equal(t, "slots", s.sys.slots(s.parent), 1)
	s.sys.resize(s.parent, 100, 90)
	equal(t, "first", c[0].bounds, RECT{Right: 800, Bottom: 600})
	equal(t, "second", c[1].bounds, RECT{Right: 100, Bottom: 90})

	_ = w[0].Close()
	equal(t, "second is open", c[1].closed, 0)
	equal(t, "references of the first", c[0].refs, 0)
	equal(t, "references of the second", c[1].refs, 1)
	s.sys.resize(s.parent, 50, 40)
	equal(t, "second after the first is closed", c[1].bounds, RECT{Right: 100, Bottom: 90})
	_ = w[1].Close()
	s.sys.checkReleased(t)

	for _, order := range [][]int{{1, 0}, {0, 1}, {}} {
		s, w, _ := open(t)
		for _, i := range order {
			_ = w[i].Close()
		}
		s.sys.destroy(s.parent)
		_ = w[0].Close()
		_ = w[1].Close()
		s.sys.checkReleased(t)
	}
}

// Web views on one parent do not touch each other otherwise.
func TestChildrenOnOneParent(t *testing.T) {
	s := newScene(true)
	first := s.mustOpen(t)
	second := s.mustOpen(t)
	s.child = false
	third := s.mustOpen(t)
	_ = first.Close()
	s.sys.resize(s.parent, 100, 90)
	equal(t, "third", s.sys.controllers[2].bounds, RECT{Right: 100, Bottom: 90})
	equal(t, "containers", []bool{s.sys.windows[first.HWND()] != nil, s.sys.windows[second.HWND()] != nil, s.sys.windows[third.HWND()] != nil}, []bool{false, true, true})
	equal(t, "closed", []int{s.sys.controllers[0].closed, s.sys.controllers[1].closed, s.sys.controllers[2].closed}, []int{1, 0, 0})
	s.sys.destroy(s.parent)
	_ = second.Close()
	_ = third.Close()
	s.sys.checkReleased(t)
}

// A web view whose creation failed late has no owner but the slot. One that takes the slot
// must not end it.
func TestReplacedBoxOfAFailedWebView(t *testing.T) {
	s := newScene(false)
	s.sys.fail["SetIsVisible"] = WindowsError{Code: -1}
	if _, err := s.open(); err == nil {
		t.Fatal("no error")
	}
	s.sys.fail = map[string]error{}
	w := s.mustOpen(t)
	equal(t, "failed web view", s.sys.controllers[0].closed, 0)
	_ = w.Close()
	s.sys.checkReleased(t)
}

func TestSubclassFailures(t *testing.T) {
	t.Run("second not attached", func(t *testing.T) {
		s := newScene(false)
		first := s.mustOpen(t)
		s.sys.noSubclass = true
		second := s.mustOpen(t)
		s.sys.noSubclass = false
		third := s.mustOpen(t) // takes the slot of the first
		for _, w := range []InnerWebView{first, second, third} {
			_ = w.Close()
		}
		s.sys.checkReleased(t)
	})
	t.Run("not attached", func(t *testing.T) {
		s := newScene(false)
		s.sys.noSubclass = true
		w := s.mustOpen(t)
		equal(t, "references", s.controller().refs, 1)
		_ = w.Close()
		s.sys.checkReleased(t)
	})
	// Nobody would notice the end of the parent and drop the box.
	t.Run("not watched", func(t *testing.T) {
		s := newScene(false)
		s.sys.noWatch = true
		w := s.mustOpen(t)
		equal(t, "slots", s.sys.slots(s.parent), 0)
		equal(t, "references", s.controller().refs, 1)
		s.sys.destroy(s.parent)
		_ = w.Close()
		s.sys.checkReleased(t)
	})
	t.Run("not removed", func(t *testing.T) {
		s := newScene(false)
		w := s.mustOpen(t)
		s.sys.stuck = true
		_ = w.Close()
		equal(t, "references", s.controller().refs, 0)
		forwarded := false
		s.sys.windows[s.parent].parentProc = func(uint32, uintptr, uintptr) { forwarded = true }
		s.sys.resize(s.parent, 10, 10)
		equal(t, "forwarded", forwarded, true)
		s.sys.checkTables(t)
	})
	t.Run("message swallowed", func(t *testing.T) {
		s := newScene(false)
		w := s.mustOpen(t)
		p := s.sys.windows[s.parent]
		p.subclasses = append(p.subclasses, fakeSubclass{proc: &SubclassProc{
			Fn: func(Sys, HWND, uint32, uintptr, uintptr, uintptr, uintptr) uintptr { return 0 },
		}})
		_ = w.Close()
		p.subclasses = nil
		s.sys.checkReleased(t)
	})
}

// The box goes with WM_DESTROY of the parent, as upstream, or with the parent at the latest.
func TestBoxWhenTheParentEnds(t *testing.T) {
	for _, swallowed := range []bool{false, true} {
		s := newScene(false)
		w := s.mustOpen(t)
		p, c := s.sys.windows[s.parent], s.controller()
		refs := 0
		p.subclasses = append(p.subclasses, fakeSubclass{proc: &SubclassProc{
			Fn: func(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, _ uintptr) uintptr {
				if msg != WM_DESTROY || !swallowed {
					sys.DefSubclassProc(hwnd, msg, wparam, lparam)
				}
				if msg == WM_DESTROY {
					refs = c.refs
				}
				return 0
			},
		}})
		s.sys.destroy(s.parent)
		equal(t, "references in WM_DESTROY", refs, map[bool]int{false: 1, true: 2}[swallowed])
		equal(t, "references", c.refs, 1)
		_ = w.Close()
		s.sys.checkReleased(t)
	}
}

// Every subclass is one more call into Go for each message of the window. Upstream has one on
// the parent, however many web views there are.
func TestParentHasOneSubclass(t *testing.T) {
	s := newScene(false)
	count := func() int { return len(s.sys.windows[s.parent].subclasses) }
	first := s.mustOpen(t)
	equal(t, "one web view", count(), 1)
	second := s.mustOpen(t)
	s.child = true
	third := s.mustOpen(t)
	equal(t, "three web views", count(), 1)
	_ = first.Close()
	_ = second.Close()
	equal(t, "a child", count(), 1)
	_ = third.Close()
	equal(t, "no web view", count(), 0)
	s.sys.checkReleased(t)
}

// The end of the parent is noticed whatever became of the slot, and its own procedure gets
// every message of it. The number belongs to a stranger afterwards, which checkReleased
// watches.
func TestEndOfTheParent(t *testing.T) {
	const fills, child = false, true
	for _, c := range []struct {
		name  string
		kinds []bool // of the web views
		close int    // how many of them end before the parent
		keep  uint32 // a message that another subclass keeps
	}{
		{"fills parent", []bool{fills}, 0, 0},
		{"child", []bool{child}, 0, 0},
		{"slot emptied, child left", []bool{fills, child}, 1, 0},
		{"slot emptied by the other", []bool{fills, fills}, 1, 0},
		{"WM_DESTROY kept", []bool{fills}, 0, WM_DESTROY},
		{"WM_DESTROY kept, child", []bool{child}, 0, WM_DESTROY},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newScene(false)
			var open []InnerWebView
			for _, kind := range c.kinds {
				s.child = kind
				open = append(open, s.mustOpen(t))
			}
			for _, w := range open[:c.close] {
				_ = w.Close()
			}
			p := s.sys.windows[s.parent]
			var got []uint32
			p.parentProc = func(msg uint32, _, _ uintptr) { got = append(got, msg) }
			want := []uint32{WM_DESTROY, WM_NCDESTROY}
			if c.keep != 0 {
				want = want[1:]
				p.subclasses = append(p.subclasses, fakeSubclass{proc: &SubclassProc{
					Fn: func(sys Sys, hwnd HWND, msg uint32, wparam, lparam, _, _ uintptr) uintptr {
						if msg == c.keep {
							return 0
						}
						return sys.DefSubclassProc(hwnd, msg, wparam, lparam)
					},
				}})
			}
			s.sys.destroy(s.parent)
			equal(t, "messages of the procedure", got, want)
			equal(t, "subclasses left", slices.ContainsFunc(p.subclasses, func(sub fakeSubclass) bool { return sub.proc == parentSubclassProc }), false)
			for _, w := range open[c.close:] {
				equal(t, "gone", w.parent.gone, true)
				equal(t, "FocusParent", w.FocusParent(), ErrWebViewClosed)
			}
			for _, w := range open {
				_ = w.Close()
			}
			s.sys.checkReleased(t)
		})
	}
}

// A window that no web view uses anymore loses the subclass that reports its end.
func TestWatchingEnds(t *testing.T) {
	s := newScene(false)
	s.sys.classes["WRY_WEBVIEW"] = WNDCLASSEXW{LpfnWndProc: &WndProc{Fn: func(Sys, HWND, uint32, uintptr, uintptr) uintptr { return 0 }}}
	s.sys.fail["UnregisterClassW"] = WindowsError{}
	first, second := s.mustOpen(t), s.mustOpen(t)
	watched := func(hwnd HWND) int { return len(s.sys.windows[hwnd].subclasses) }
	equal(t, "container", watched(first.HWND()), 1)
	equal(t, "parent", watched(s.parent), 1)

	other := s.sys.addParent(5, 5)
	s.sys.fail["SetParent"] = WindowsError{}
	if second.Reparent(other) == nil {
		t.Error("no error")
	}
	equal(t, "window that refused", watched(other), 0)

	_ = first.Close() // the containers stay, as upstream
	equal(t, "parent", watched(s.parent), 1)
	_ = second.Close()
	for _, hwnd := range []HWND{first.HWND(), second.HWND(), s.parent} {
		equal(t, "watched", watched(hwnd), 0)
	}
	for key := range windowLives {
		equal(t, "known", key.sys == Sys(s.sys), false)
	}
}

func TestReparent(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		s := newScene(child)
		w := s.mustOpen(t)
		other := s.sys.addParent(300, 200)
		s.sys.calls = nil
		if err := w.Reparent(other); err != nil {
			t.Fatal(err)
		}
		equal(t, "parent", s.sys.windows[w.HWND()].parent, other)
		if child {
			equal(t, "calls", s.sys.calls, []string{"SetParent"})
		} else {
			equal(t, "calls", s.sys.calls, []string{
				"SetParent", "SendMessageW(0x465)", "DefSubclassProc",
				"SetWindowSubclass", "GetClientRect", "Controller.SetBounds", "SetWindowPos",
			})
			equal(t, "bounds", s.controller().bounds, RECT{Right: 300, Bottom: 200})
			s.sys.resize(other, 30, 20)
			equal(t, "bounds", s.controller().bounds, RECT{Right: 30, Bottom: 20})
			equal(t, "old parent", s.sys.slots(s.parent), 0)
		}
		s.sys.destroy(s.parent)
		_ = w.FocusParent()
		equal(t, "focus", s.sys.focus, other)
		_ = w.Close()
		s.sys.checkReleased(t)
	})
}

// A handler makes the same change with a newer value inside the older one. The newer stays.
func TestNestedChangeWins(t *testing.T) {
	size := func(n uint32) wry.Rect {
		return wry.Rect{Position: tao.PhysicalPosition{X: int32(n)}, Size: wry.PhysicalSize{Width: n, Height: n}}
	}
	t.Run("SetBounds", func(t *testing.T) {
		s := newScene(true)
		w := s.mustOpen(t)
		s.sys.count = map[string]int{}
		s.sys.on["Controller.SetBounds"] = func() { _ = w.SetBounds(size(9)) }
		equal(t, "error", w.SetBounds(size(5)), nil)
		equal(t, "container", s.sys.windows[w.HWND()].w, 9)
		_ = w.Close()
	})
	t.Run("SetVisible", func(t *testing.T) {
		s := newScene(true)
		w := s.mustOpen(t)
		s.sys.on["ShowWindow"] = func() { _ = w.SetVisible(true) }
		equal(t, "error", w.SetVisible(false), nil)
		equal(t, "controller", s.controller().visible, true)
		_ = w.Close()
	})
	t.Run("WM_SIZE", func(t *testing.T) {
		for _, op := range []string{"Controller.SetBounds", "ParentWindow"} {
			s := newScene(false)
			w := s.mustOpen(t)
			s.sys.on[op] = func() { s.sys.resize(s.parent, 9, 9) }
			s.sys.resize(s.parent, 5, 5)
			equal(t, op, s.sys.windows[w.HWND()].w, 9)
			_ = w.Close()
		}
	})
	t.Run("Reparent", func(t *testing.T) {
		for _, op := range []string{"SetParent", "SendMessageW"} {
			s := newScene(false)
			w := s.mustOpen(t)
			second, third := s.sys.addParent(2, 2), s.sys.addParent(3, 3)
			s.sys.on[op] = func() { _ = w.Reparent(third) }
			equal(t, "error", w.Reparent(second), nil)
			equal(t, op+": parent", s.sys.windows[w.HWND()].parent, third)
			equal(t, op+": bounds", s.controller().bounds, RECT{Right: 3, Bottom: 3})
			equal(t, op+": subclasses", []int{
				s.sys.slots(s.parent), s.sys.slots(second), s.sys.slots(third),
			}, []int{0, 0, 1})
			_ = w.Close()
			s.sys.checkReleased(t)
		}
	})
}

func TestBoundsInner(t *testing.T) {
	s := newScene(true)
	w := s.mustOpen(t)
	if err := w.SetBoundsInner(dpi.PhysicalSizeI32{Width: 30, Height: 40}, dpi.PhysicalPosition{X: 1, Y: 2}); err != nil {
		t.Fatal(err)
	}
	c := s.sys.windows[w.HWND()]
	equal(t, "container", [4]int32{c.x, c.y, c.w, c.h}, [4]int32{1, 2, 30, 40})
	equal(t, "controller", s.controller().bounds, RECT{Right: 30, Bottom: 40})
	_ = w.Close()
	s.sys.checkReleased(t)
}

// --- Numbers of windows that are used again ---

// Everything about lifetimes, while each number belongs to another window at once.
func TestReusedNumbers(t *testing.T) {
	reuseNumbers = true
	defer func() { reuseNumbers = false }()
	for name, f := range map[string]func(*testing.T){
		"CloseInsideCreation":        TestCloseInsideCreation,
		"ParentGoneBeforeCreation":   TestParentGoneBeforeCreation,
		"FailureOfEachCall":          TestFailureOfEachCall,
		"Answers":                    TestAnswers,
		"LateAnswer":                 TestLateAnswer,
		"CopiesCloseOnce":            TestCopiesCloseOnce,
		"CloseKeepsReferences":       TestCloseKeepsReferencesUntilTheWindowIsGone,
		"CloseAfterContainerIsGone":  TestCloseAfterContainerIsGone,
		"CloseInsideOperations":      TestCloseInsideOperations,
		"FailureOfOperations":        TestFailureOfOperations,
		"ParentMessages":             TestParentMessages,
		"TwoWebViewsFillOneParent":   TestQuirkTwoWebViewsFillOneParent,
		"ChildrenOnOneParent":        TestChildrenOnOneParent,
		"ReplacedBox":                TestReplacedBoxOfAFailedWebView,
		"SubclassFailures":           TestSubclassFailures,
		"Reparent":                   TestReparent,
		"BoxWhenTheParentEnds":       TestBoxWhenTheParentEnds,
		"NestedChangeWins":           TestNestedChangeWins,
		"ContainerClass":             TestContainerClass,
		"OperationsOnADeadContainer": TestOperationsOnADeadContainer,
		"ParentOfAnotherThread":      TestParentOfAnotherThread,
		"NewParentWithTheOldNumber":  testNewParentWithTheOldNumber,

		"RealCreation":               TestRealCreation,
		"WindowCloseRequested":       TestWindowCloseRequested,
		"CloseInsideEvents":          TestCloseInsideEvents,
		"NewWindowOpensAnother":      TestNewWindowOpensAnotherWebView,
		"CloseInsideNewWindow":       TestCloseInsideNewWindow,
		"NewWindowWithoutItsMessage": TestNewWindowWithoutItsMessage,
		"ProtocolResponder":          TestProtocolResponder,
		"ProtocolAnswersRaceWithEnd": TestProtocolAnswersRaceWithTheEnd,
		"CloseInsideRequests":        TestCloseInsideRequests,
		"DropTargetsAreRevoked":      TestDropTargetsAreRevoked,
		"CloseInsideADrop":           TestCloseInsideADrop,
		"WebOperations":              TestWebOperations,
		"CookiesWait":                TestCookiesWait,
	} {
		t.Run(name, f)
	}
}

// The application makes a new window that gets the number of the old parent.
func testNewParentWithTheOldNumber(t *testing.T) {
	for _, reparented := range []bool{false, true} {
		s := newScene(false)
		old := s.mustOpen(t)
		if reparented {
			from := s.parent
			s.parent = s.sys.addParent(10, 10)
			equal(t, "error", old.Reparent(s.parent), nil)
			s.sys.destroy(from)
			equal(t, "bounds", old.container.gone, false)
		}
		s.sys.destroy(s.parent)
		s.sys.adopt(s.parent)
		current := s.mustOpen(t)
		_ = old.Close()
		equal(t, "slots of the new parent", s.sys.slots(s.parent), 1)
		s.sys.resize(s.parent, 7, 8)
		equal(t, "bounds of the new one", s.controller().bounds, RECT{Right: 7, Bottom: 8})
		_ = current.Close()
		s.sys.checkReleased(t)
	}
}

// The container is gone, by window.close() for example, and the web view is not closed.
// Handles are not used. What only needs the controller still asks WebView2.
func TestOperationsOnADeadContainer(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, parentToo := range []bool{false, true} {
			s := newScene(child)
			w := s.mustOpen(t)
			other := s.sys.addParent(5, 5)
			s.sys.destroy(w.HWND())
			if parentToo {
				s.sys.destroy(s.parent)
			}
			s.sys.calls = nil
			for _, o := range operations() {
				switch o.name {
				case "SetBounds", "SetVisible", "Reparent":
					equal(t, o.name, o.run(s, w, other), ErrWebViewClosed)
				case "Bounds":
					if child {
						equal(t, o.name, o.run(s, w, other), ErrWebViewClosed)
					}
				case "FocusParent":
					want := error(nil)
					if parentToo {
						want = ErrWebViewClosed
					}
					equal(t, o.name, o.run(s, w, other), want)
				case "Focus", "SetTheme", "OpenDevtools", "WM_SIZE", "WM_MOVE":
					_ = o.run(s, w, other)
				}
			}
			equal(t, "closed", w.IsClosed(), false)
			_ = w.Close()
			s.sys.checkReleased(t)
		}
	})
}

// The system refuses subclasses on a window of another thread. The parent then exists at
// least as long as the container.
func TestParentOfAnotherThread(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, gone := range []bool{false, true} {
			s := newScene(child)
			s.sys.noWatch, s.sys.noSubclass = true, true
			w := s.mustOpen(t)
			equal(t, "error", w.FocusParent(), nil)
			s.sys.calls = nil
			if gone {
				// The container of this thread ends later.
				container := s.sys.windows[w.HWND()]
				container.parent = 0
				s.sys.destroy(s.parent)
				equal(t, "error", w.FocusParent(), ErrWebViewClosed)
				s.sys.destroy(w.HWND())
				equal(t, "error", w.FocusParent(), ErrWebViewClosed)
			}
			_ = w.Close()
			equal(t, "messages", s.sys.count["SendMessageW"], 0)
			s.sys.checkReleased(t)
		}
	})
}

// --- Class of the container ---

func TestContainerClass(t *testing.T) {
	foreign := WNDCLASSEXW{LpszClassName: "WRY_WEBVIEW", LpfnWndProc: &WndProc{Fn: func(Sys, HWND, uint32, uintptr, uintptr) uintptr { return 0 }}}
	t.Run("own", func(t *testing.T) {
		s := newScene(true)
		_ = s.mustOpen(t).Close()
		s.sys.calls = nil
		w := s.mustOpen(t)
		equal(t, "calls", s.sys.calls[1:4], []string{"RegisterClassExW", "GetClassInfoExW", "GetDpiForWindow"})
		_ = w.Close()
		s.sys.checkReleased(t)
	})
	t.Run("stale", func(t *testing.T) {
		s := newScene(true)
		s.sys.classes["WRY_WEBVIEW"] = foreign
		w := s.mustOpen(t)
		equal(t, "calls", s.sys.calls[1:5], []string{"RegisterClassExW", "GetClassInfoExW", "UnregisterClassW", "RegisterClassExW"})
		equal(t, "replaced", s.sys.classes["WRY_WEBVIEW"].LpfnWndProc == defaultWindowProc, true)
		_ = w.Close()
		s.sys.checkReleased(t)
	})
	t.Run("in use", func(t *testing.T) {
		s := newScene(true)
		s.sys.classes["WRY_WEBVIEW"] = foreign
		s.sys.fail["UnregisterClassW"] = WindowsError{}
		w := s.mustOpen(t)
		_ = w.Close()
		equal(t, "container", s.sys.windows[w.HWND()], nil)
		s.sys.checkReleased(t)
	})
	t.Run("in use, cannot be watched", func(t *testing.T) {
		s := newScene(true)
		s.sys.classes["WRY_WEBVIEW"] = foreign
		s.sys.fail["UnregisterClassW"] = WindowsError{}
		s.sys.noWatch = true
		_, err := s.open()
		equal(t, "error", err, ErrContainerClass)
		equal(t, "containers", len(s.sys.children(s.parent)), 0)
		s.sys.checkReleased(t)
	})
	t.Run("in use, destroyed", func(t *testing.T) {
		for _, inside := range []string{"", "Controller.SetBounds", "CreateWindowExW"} {
			s := newScene(true)
			s.sys.classes["WRY_WEBVIEW"] = foreign
			s.sys.fail["UnregisterClassW"] = WindowsError{}
			destroy := func() { s.sys.destroy(s.sys.children(s.parent)[0].hwnd) }
			if inside == "CreateWindowExW" {
				s.sys.on[inside] = destroy
				_, err := s.open()
				equal(t, "error", err, error(wry.WebView2Error{Err: WindowsError{Code: errInvalidWindow}}))
				s.sys.checkReleased(t)
				continue
			}
			w := s.mustOpen(t)
			if inside == "" {
				destroy()
			} else {
				s.sys.count = map[string]int{}
				s.sys.on[inside] = destroy
				equal(t, "error", w.SetBounds(*s.attributes.Bounds), ErrWebViewClosed)
			}
			_ = w.Close()
			s.sys.checkReleased(t)
		}
	})
	// The parent takes the new container along inside CreateWindowExW.
	t.Run("destroyed at once", func(t *testing.T) {
		for _, stale := range []bool{false, true} {
			s := newScene(true)
			if stale {
				s.sys.classes["WRY_WEBVIEW"] = foreign
			}
			s.sys.on["CreateWindowExW"] = func() { s.sys.destroy(s.parent) }
			_, err := s.open()
			equal(t, "error", errors.Is(err, ErrWebViewClosed), true)
			equal(t, "calls on dead windows", len(s.sys.unknown), 0)
			s.sys.checkReleased(t)
		}
	})
	t.Run("focus", func(t *testing.T) {
		s := newScene(true)
		w := s.mustOpen(t)
		equal(t, "result", s.sys.send(w.HWND(), WM_SETFOCUS, 0, 0), 7)
		equal(t, "without a child", s.sys.focus, 0)
		s.sys.lastHWND++
		s.sys.windows[s.sys.lastHWND] = &fakeWindow{hwnd: s.sys.lastHWND, parent: w.HWND()}
		s.sys.send(w.HWND(), WM_SETFOCUS, 0, 0)
		equal(t, "with a child", s.sys.focus, s.sys.lastHWND)
		_ = w.Close()
	})
}

// --- Navigation and handlers ---

func TestNavigation(t *testing.T) {
	protocols := func(names ...string) map[string]wry.CustomProtocolHandler {
		m := map[string]wry.CustomProtocolHandler{}
		for _, n := range names {
			m[n] = nil
		}
		return m
	}
	for _, c := range []struct {
		name      string
		url, html *string
		protocols map[string]wry.CustomProtocolHandler
		https     bool
		headers   bool
		want      string
	}{
		{"custom, http", ptr("app://localhost/a"), nil, protocols("app", "x"), false, false, "http://app.localhost/a"},
		{"custom, https", ptr("app://localhost/a"), nil, protocols("app"), true, false, "https://app.localhost/a"},
		{"custom, headers", ptr("app://localhost/a"), nil, protocols("app"), true, true, "https://app.localhost/a"},
		{"unknown protocol", ptr("app://localhost/a"), nil, protocols("other"), false, false, "app://localhost/a"},
		{"no protocol", ptr("about:blank"), nil, protocols("about"), false, false, "about:blank"},
		{"address before html", ptr("https://a.test/"), ptr("<p>"), nil, false, false, "https://a.test/"},
		{"html", nil, ptr("<p>"), nil, false, false, "<p>"},
		{"nothing", nil, nil, nil, false, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newScene(true)
			s.attributes.URL, s.attributes.HTML, s.attributes.CustomProtocols = c.url, c.html, c.protocols
			s.platform.UseHTTPS = c.https
			if c.headers {
				s.attributes.Headers = wry.NewHeaderMap()
			}
			w := s.mustOpen(t)
			v := s.controller().webview
			if c.headers {
				equal(t, "address with headers", s.handlers.url, c.want)
				equal(t, "headers", s.handlers.headers == s.attributes.Headers, true)
				equal(t, "Navigate", v.url, "")
			} else {
				equal(t, "address", v.url+v.html, c.want)
				equal(t, "LoadURLWithHeaders", s.sys.count["LoadURLWithHeaders"], 0)
			}
			_ = w.Close()
		})
	}
}

// Without the attributes only AttachHandlers is called.
func TestHandlersOnlyIfWanted(t *testing.T) {
	s := newScene(false)
	s.platform.ExtensionPath = ptr("dir")
	w := s.mustOpen(t)
	for _, op := range []string{"AttachIPCHandler", "AttachCustomProtocolHandler", "AddScript", "AttachClipboardPermission",
		"AttachPermissionHandler", "LoadExtensions", "AttachDragDrop", "Navigate", "AsWebView13", "AsController2"} {
		equal(t, op, s.sys.count[op], 0)
	}
	equal(t, "AttachHandlers", s.sys.count["AttachHandlers"], 1)
	_ = w.Close()
}

// --- Options and settings ---

func TestEnvironmentOptions(t *testing.T) {
	const base = "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection"
	endpoint := wry.ProxyEndpoint{Host: "h", Port: "1"}
	for _, c := range []struct {
		set  func(*scene)
		want string
	}{
		{func(s *scene) { s.attributes.Autoplay = false }, base},
		{func(s *scene) {}, base + " --autoplay-policy=no-user-gesture-required"},
		{func(s *scene) { s.attributes.ProxyConfig = wry.ProxyConfigHTTP{Endpoint: endpoint} },
			base + " --autoplay-policy=no-user-gesture-required --proxy-server=http://h:1"},
		{func(s *scene) { s.attributes.ProxyConfig = wry.ProxyConfigSocks5{Endpoint: endpoint} },
			base + " --autoplay-policy=no-user-gesture-required --proxy-server=socks5://h:1"},
		{func(s *scene) { s.platform.AdditionalBrowserArgs = ptr("--mine") }, "--mine"},
	} {
		s := newScene(true)
		c.set(s)
		_ = s.mustOpen(t).Close()
		equal(t, "options", s.sys.options, EnvironmentOptions{AdditionalBrowserArguments: c.want, Language: "en-US"})
		equal(t, "folders", []any{s.sys.browserFolder, s.sys.dataFolder}, []any{(*string)(nil), ""})
	}
	s := newScene(true)
	s.attributes.Context = wry.NewWebContext(ptr("data"))
	s.platform.BrowserExtensionsEnabled = true
	s.platform.ScrollBarStyle = wry.ScrollBarStyleFluentOverlay
	_ = s.mustOpen(t).Close()
	equal(t, "folder", s.sys.dataFolder, "data")
	equal(t, "extensions", s.sys.options.AreBrowserExtensionsEnabled, true)
	equal(t, "scroll bars", s.sys.options.ScrollBarStyle, COREWEBVIEW2_SCROLLBAR_STYLE_FLUENT_OVERLAY)
}

// Every setting against every combination of its inputs and of the interfaces that exist.
func TestSettings(t *testing.T) {
	versions := []string{"Settings2", "Settings3", "Settings4", "Settings5", "Settings6", "Settings9"}
	for missing := range 1 << len(versions) {
		for in := range 1 << 8 {
			bit := func(i int) bool { return in>>i&1 != 0 }
			has := func(i int) bool { return missing>>i&1 == 0 }
			s := newFakeSys()
			for i, v := range versions {
				s.missing[v] = !has(i)
			}
			v := &fakeWebView{fakeObject: newObject(s, "WebView2"), settings: map[string]any{}}
			a := wry.WebViewAttributes{ZoomHotkeysEnabled: bit(0), Devtools: bit(1), JavaScriptDisabled: bit(2),
				GeneralAutofillEnabled: bit(3), BackForwardNavigationGesture: bit(4)}
			if bit(5) {
				a.UserAgent = ptr("agent")
			}
			p := wry.PlatformSpecificWebViewAttributes{DefaultContextMenus: bit(6), BrowserAcceleratorKeys: bit(7)}

			order := []string{"SetIsStatusBarEnabled", "SetAreDefaultContextMenusEnabled", "SetIsZoomControlEnabled", "SetAreDevToolsEnabled", "SetIsScriptEnabled"}
			want := map[string]any{order[0]: false, order[1]: bit(6), order[2]: bit(0), order[3]: bit(1), order[4]: !bit(2)}
			add := func(when bool, name string, value any) {
				if when {
					order, want[name] = append(order, name), value
				}
			}
			add(has(0) && bit(5), "SetUserAgent", "agent")
			add(has(1) && !bit(7), "SetAreBrowserAcceleratorKeysEnabled", false)
			add(has(2), "SetIsGeneralAutofillEnabled", bit(3))
			add(has(3), "SetIsPinchZoomEnabled", bit(0))
			add(has(4), "SetIsSwipeNavigationEnabled", bit(4))
			add(has(5), "SetIsNonClientRegionSupportEnabled", true)

			if err := setWebViewSettings(v, &a, &p); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(v.settings, want) || !slices.Equal(v.order, order) {
				t.Fatalf("missing %b, input %b:\n got %v %v\nwant %v %v", missing, in, v.order, v.settings, order, want)
			}
			if v.refs != 1 || s.objects[1].refs != 0 {
				t.Fatalf("references %d, %d", v.refs, s.objects[1].refs)
			}
		}
	}
}

func TestActiveProfileName(t *testing.T) {
	s := newScene(true)
	s.platform.ProfileName = ptr("requested")
	w := s.mustOpen(t)
	s.controller().webview.profileName = "actual"
	got, err := w.ProfileName()
	equal(t, "name", got, "actual")
	equal(t, "error", err, nil)
	s.sys.missing["WebView13"] = true
	_, err = w.ProfileName()
	equal(t, "old runtime", isNoInterface(err), true)
	_ = w.Close()
	_, err = w.ProfileName()
	equal(t, "closed", err, ErrWebViewClosed)
}

func TestThemeAndBackground(t *testing.T) {
	for theme, want := range map[wry.Theme]int32{
		wry.ThemeDark: COREWEBVIEW2_PREFERRED_COLOR_SCHEME_DARK, wry.ThemeLight: COREWEBVIEW2_PREFERRED_COLOR_SCHEME_LIGHT, wry.ThemeAuto: COREWEBVIEW2_PREFERRED_COLOR_SCHEME_AUTO,
	} {
		s := newScene(true)
		w := s.mustOpen(t)
		equal(t, "error", w.SetTheme(theme), nil)
		equal(t, "theme", s.controller().webview.theme, want)
		_ = w.Close()
	}

	// An old runtime has no profile. Creation ignores that, SetTheme does not.
	s := newScene(true)
	s.platform.Theme = ptr(wry.ThemeDark)
	s.sys.missing["WebView13"] = true
	w := s.mustOpen(t)
	equal(t, "SetTheme", isNoInterface(w.SetTheme(wry.ThemeDark)), true)
	_ = w.Close()

	for _, c := range []struct {
		os          OsVersion
		transparent bool
		color       *wry.RGBA
		creation    *Color
		later       Color // SetBackgroundColor with alpha 0
	}{
		{OsVersion{10, 0}, true, &wry.RGBA{R: 9, A: 9}, &Color{}, Color{R: 5}},
		{OsVersion{6, 1}, true, nil, nil, Color{A: 255, R: 5}},
		{OsVersion{6, 2}, false, &wry.RGBA{R: 9, A: 9}, &Color{A: 255, R: 9}, Color{R: 5}},
		{OsVersion{10, 1}, false, &wry.RGBA{R: 9}, &Color{R: 9}, Color{R: 5}},
	} {
		s := newScene(true)
		s.sys.os = c.os
		s.attributes.Transparent, s.attributes.BackgroundColor = c.transparent, c.color
		w := s.mustOpen(t)
		equal(t, "background", s.controller().background, c.creation)
		equal(t, "error", w.SetBackgroundColor(wry.RGBA{R: 5}), nil)
		equal(t, "background", *s.controller().background, c.later)
		// The controller options do not look at the version of Windows.
		option := Color{}
		if c.color != nil && !c.transparent {
			option = Color{R: 9, A: min(1, c.color.A) * 255}
		}
		equal(t, "option", s.sys.count["Options.SetDefaultBackgroundColor"], 1)
		if !slices.Contains(s.sys.calls, fmt.Sprintf("Options.SetDefaultBackgroundColor(%v)", option)) {
			t.Errorf("no option %v in %v", option, s.sys.calls)
		}
		_ = w.Close()
		s.sys.checkReleased(t)
	}
}

func TestControllerOptions(t *testing.T) {
	s := newScene(true)
	s.attributes.Incognito, s.attributes.BackgroundColor = true, &wry.RGBA{A: 1}
	s.sys.missing["ControllerOptions3"] = true
	_ = s.mustOpen(t).Close()
	equal(t, "private", slices.Contains(s.sys.calls, "SetIsInPrivateModeEnabled(true)"), true)
	equal(t, "profile", s.sys.count["SetProfileName"], 0)
	equal(t, "color", s.sys.count["Options.SetDefaultBackgroundColor"], 0)
	s.sys.checkReleased(t)
}

func TestSmallOperations(t *testing.T) {
	s := newScene(false)
	w := s.mustOpen(t)
	c := s.controller()
	s.sys.calls = nil
	equal(t, "hide", w.SetVisible(false), nil)
	equal(t, "show", w.SetVisible(true), nil)
	equal(t, "calls", s.sys.calls, []string{"ShowWindow(0)", "SetIsVisible(false)", "ShowWindow(5)", "SetIsVisible(true)"})
	c.focusReason = -1
	equal(t, "Focus", w.Focus(), nil)
	equal(t, "focus reason", c.focusReason, COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC)
	equal(t, "low", w.SetMemoryUsageLevel(wry.MemoryUsageLevelLow), nil)
	equal(t, "memory", c.webview.memory, COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_LOW)
	equal(t, "normal", w.SetMemoryUsageLevel(wry.MemoryUsageLevelNormal), nil)
	equal(t, "memory", c.webview.memory, COREWEBVIEW2_MEMORY_USAGE_TARGET_LEVEL_NORMAL)
	w.OpenDevtools()
	w.CloseDevtools()
	equal(t, "DevTools", []any{c.webview.devtools, w.IsDevtoolsOpen()}, []any{1, false})
	bounds, _ := w.Bounds()
	equal(t, "Bounds", bounds, wry.Rect{Position: tao.LogicalPosition{}, Size: wry.PhysicalSize{Width: 800, Height: 600}})
	s.sys.dpiForWindow = 144
	equal(t, "SetBounds", w.SetBounds(wry.Rect{Position: tao.LogicalPosition{X: 10, Y: 20}, Size: wry.LogicalSize{Width: 30, Height: 40}}), nil)
	equal(t, "bounds", c.bounds, RECT{Right: 45, Bottom: 60})
	at := s.sys.windows[w.HWND()]
	equal(t, "container", []int32{at.x, at.y, at.w, at.h}, []int32{15, 30, 45, 60})
	_ = w.Close()
	version, err := PlatformWebViewVersion(s.sys)
	equal(t, "version", []any{version, err}, []any{"120.0.0.0", nil})
}

// --- Errors, DPI, references ---

func TestErrors(t *testing.T) {
	s := newScene(false)
	for _, handle := range []wry.HasWindowHandle{nil, fakeHandle{raw: "text"}, fakeHandle{raw: HWND(0)}} {
		_, err := New(s.host, handle, s.attributes, s.platform)
		equal(t, "handle", err, error(wry.UnsupportedWindowHandleError{}))
	}
	_, err := New(s.host, fakeHandle{err: errors.New("gone")}, s.attributes, s.platform)
	equal(t, "handle error", err, error(wry.WindowHandleError{Err: errors.New("gone")}))
	_, err = New(Host{Handlers: s.handlers}, fakeHandle{raw: s.parent}, s.attributes, s.platform)
	equal(t, "no system", err, ErrIncompleteHost)

	equal(t, "text", intoError(WindowsError{E_NOINTERFACE, "No such interface supported"}).Error(),
		`WebView2 error: WindowsError(Error { code: HRESULT(0x80004002), message: "No such interface supported" })`)
	equal(t, "text", intoError(TaskCanceledError{}).Error(), "WebView2 error: TaskCanceled")

	s.attributes.Bounds = &wry.Rect{}
	s.child = true
	if _, err := s.open(); err == nil {
		t.Error("bounds without a kind")
	}
}

func TestHWNDDPI(t *testing.T) {
	for _, c := range []struct {
		set  func(*fakeSys)
		want uint32
	}{
		{func(s *fakeSys) { s.dpiForWindow = 144 }, 144},
		{func(s *fakeSys) { s.dpiForWindow = 0 }, 96},
		{func(s *fakeSys) {
			s.hasDpiForWindow, s.hasDpiForMonitor, s.monitor, s.dpiForMonitor = false, true, 1, 120
		}, 120},
		{func(s *fakeSys) {
			s.hasDpiForWindow, s.hasDpiForMonitor, s.monitor, s.dpiForMonitor = false, true, 0, 120
		}, 96},
		{func(s *fakeSys) {
			s.hasDpiForWindow, s.hasDpiForMonitor, s.monitor, s.dpiForMonitor, s.monitorHR = false, true, 1, 120, 1
		}, 96},
		{func(s *fakeSys) { s.hasDpiForWindow, s.dc, s.dpiAware, s.deviceCaps = false, 1, true, 168 }, 168},
		{func(s *fakeSys) { s.hasDpiForWindow, s.dc, s.dpiAware, s.deviceCaps = false, 1, false, 168 }, 96},
		{func(s *fakeSys) { s.hasDpiForWindow, s.dc, s.dpiAware, s.deviceCaps = false, 0, true, 168 }, 96},
	} {
		s := newFakeSys()
		c.set(s)
		equal(t, "dpi", HWNDDPI(s, 1), c.want)
	}
	equal(t, "scale", DPIToScaleFactor(144), 1.5)
}

func TestOwned(t *testing.T) {
	o := newObject(newFakeSys(), "object")
	a := Own[COMObject](o)
	dup := a
	b := a.Clone()
	equal(t, "references", o.refs, 2)
	a.Release()
	dup.Release()
	equal(t, "references", o.refs, 1)
	equal(t, "empty", []bool{a.IsEmpty(), dup.IsEmpty(), a.Clone().IsEmpty(), b.IsEmpty()}, []bool{true, true, true, false})
	// Clone from inside the last Release does not bring the object back.
	o.onFinal = func() { equal(t, "clone in the last Release", b.Clone().IsEmpty(), true) }
	b.Release()
	equal(t, "references", o.refs, 0)
	Owned[COMObject]{}.Release()
	defer func() {
		if recover() == nil {
			t.Error("a released reference can be used")
		}
	}()
	b.Get()
}

// The fake must notice what the tests rely on.
func TestFakeEnforcesTheRules(t *testing.T) {
	panics := func(name string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: no panic", name)
			}
		}()
		f()
	}
	s := newFakeSys()
	o := newObject(s, "object")
	panics("released in the call", func() { s.on["m"] = o.Release; _ = o.method("m") })
	panics("used after", func() { _ = o.method("m") })
	panics("released twice", o.Release)
	panics("retained after", o.AddRef)
	panics("empty queue", func() { s.GetMessageA(&MSG{}) })
	other := make(chan any)
	go func() {
		defer func() { other <- recover() }()
		s.GetInstanceHandle()
	}()
	if <-other == nil {
		t.Error("other thread: no panic")
	}
}

func TestDefaultWindowProcSetFocus(t *testing.T) {
	t.Run("focuses_first_child", func(t *testing.T) {
		s := newFakeSys()
		container := s.addParent(100, 100)
		child := s.addParent(100, 100)
		s.windows[child].parent = container
		s.calls = nil
		got := defaultWindowProcFunc(s, container, WM_SETFOCUS, 0, 0)
		equal(t, "return", got, uintptr(7))
		equal(t, "focus", s.focus, child)
		equal(t, "calls", s.calls, []string{"GetWindow", "SetFocus"})
	})
	t.Run("no_child", func(t *testing.T) {
		s := newFakeSys()
		container := s.addParent(100, 100)
		s.calls = nil
		got := defaultWindowProcFunc(s, container, WM_SETFOCUS, 0, 0)
		equal(t, "return", got, uintptr(7))
		equal(t, "focus", s.focus, HWND(0))
		equal(t, "calls", s.calls, []string{"GetWindow"})
	})
}

// SetParent can deliver messages after changing the native parent. A failed
// nested move must leave the successful move in charge of the subclass.
func TestFailedNestedReparent(t *testing.T) {
	for _, op := range []string{"SetParent", "SendMessageW"} {
		t.Run(op, func(t *testing.T) {
			s := newScene(false)
			w := s.mustOpen(t)
			second, third := s.sys.addParent(2, 2), s.sys.addParent(3, 3)
			s.sys.on[op] = func() {
				s.sys.fail["SetParent"] = WindowsError{Code: -1}
				defer delete(s.sys.fail, "SetParent")
				if err := w.Reparent(third); err == nil {
					t.Fatal("nested SetParent succeeded")
				}
			}
			equal(t, "outer move", w.Reparent(second), nil)
			equal(t, "native parent", s.sys.windows[w.HWND()].parent, second)
			equal(t, "subclasses", []int{
				s.sys.slots(s.parent), s.sys.slots(second), s.sys.slots(third),
			}, []int{0, 1, 0})
			s.sys.resize(second, 30, 20)
			equal(t, "bounds", s.controller().bounds, RECT{Right: 30, Bottom: 20})
			_ = w.Close()
			s.sys.checkReleased(t)
		})
	}
}

func TestReparentBeforeNativeMove(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, back := range []bool{false, true} {
			s := newScene(child)
			w := s.mustOpen(t)
			second, third := s.sys.addParent(2, 2), s.sys.addParent(3, 3)
			nested := third
			if back {
				nested = s.parent
			}
			s.sys.on["SetParentBefore"] = func() {
				equal(t, "nested move", w.Reparent(nested), nil)
				equal(t, "intermediate parent", s.sys.windows[w.HWND()].parent, nested)
			}
			equal(t, "outer move", w.Reparent(second), nil)
			equal(t, "native parent", s.sys.windows[w.HWND()].parent, second)
			equal(t, "recorded parent", w.parent.hwnd, second)
			if !child {
				equal(t, "subclasses", []int{
					s.sys.slots(s.parent), s.sys.slots(second), s.sys.slots(third),
				}, []int{0, 1, 0})
				s.sys.resize(second, 30, 20)
				s.sys.resize(nested, 5, 5)
				equal(t, "bounds", s.controller().bounds, RECT{Right: 30, Bottom: 20})
			}
			_ = w.Close()
			s.sys.checkReleased(t)
		}
	})
}

// A callback can run before our subclass sees the detach message or
// after it has forwarded the message to the rest of the chain.
func TestReparentBackDuringDetach(t *testing.T) {
	for _, op := range []string{"SendMessageW", "SendAfter"} {
		t.Run(op, func(t *testing.T) {
			s := newScene(false)
			w := s.mustOpen(t)
			second := s.sys.addParent(2, 2)
			s.sys.on[op] = func() {
				equal(t, "move back", w.Reparent(s.parent), nil)
			}
			equal(t, "outer move", w.Reparent(second), nil)
			equal(t, "native parent", s.sys.windows[w.HWND()].parent, s.parent)
			equal(t, "recorded parent", w.parent.hwnd, s.parent)
			equal(t, "subclasses", []int{s.sys.slots(s.parent), s.sys.slots(second)}, []int{1, 0})
			s.sys.resize(s.parent, 30, 20)
			equal(t, "bounds", s.controller().bounds, RECT{Right: 30, Bottom: 20})
			_ = w.Close()
			s.sys.checkReleased(t)
		})
	}
}

// During the transfer a resize can move the view again. The previous
// parent can then be destroyed by the detach message itself.
func TestReparentDestroyDuringSecondDetach(t *testing.T) {
	s := newScene(false)
	w := s.mustOpen(t)
	second, third := s.sys.addParent(2, 2), s.sys.addParent(3, 3)
	s.sys.on["Controller.SetBounds"] = func() {
		s.sys.on["SendAfter"] = func() { s.sys.destroy(second) }
		equal(t, "nested move", w.Reparent(third), nil)
	}
	equal(t, "outer move", w.Reparent(second), nil)
	equal(t, "second destroyed", s.sys.windows[second] == nil, true)
	equal(t, "recorded parent", w.parent.hwnd, third)
	equal(t, "subclass", s.sys.slots(third), 1)
	_ = w.Close()
	s.sys.checkReleased(t)
}
