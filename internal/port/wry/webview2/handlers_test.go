// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

package webview2

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// realScene uses the translated handlers.
func realScene(child bool) *scene {
	s := newScene(child)
	s.host.Handlers = nil
	s.attributes.DownloadStartedHandler = nil
	return s
}

func (s *scene) webview() *fakeWebView { return s.controller().webview }

// closed closes the web view, ends the window and looks for what is left.
func (s *scene) closed(t *testing.T, w InnerWebView) {
	t.Helper()
	_ = w.Close()
	s.sys.pump()
	s.sys.destroy(s.parent)
	s.sys.checkReleased(t)
}

func quiet(calls []string) (out []string) {
	for _, c := range calls {
		if c != "GetMessageA" && c != "DispatchMessageA" && c != "DefSubclassProc" {
			out = append(out, c)
		}
	}
	return out
}

func TestHandlersOrder(t *testing.T) {
	withRealHandlers(t)
	s := newScene(false).everything()
	w := s.mustOpen(t)
	calls := quiet(s.sys.calls)
	calls = calls[slices.Index(calls, "AddWindowCloseRequested"):]
	equal(t, "calls", calls, []string{
		"AddWindowCloseRequested", "AddDocumentTitleChanged", "AddContentLoading", "AddNavigationCompleted",
		"AddNavigationStarting", "AddNewWindowRequested", "SetDispatcher", "AsWebView4", "AddDownloadStarting",
		"AddScript", "AddWebMessageReceived",
		"AddFilter", "AddWebResourceRequested", "SetDispatcher",
		"AddScript", "AddScript",
		"AddPermissionRequested", "AddPermissionRequested",
		"Navigate", "SetWindowSubclass", "SetIsVisible(true)", "MoveFocus",
		"AsWebView13", "Profile", "AsProfile7", "AddBrowserExtension", "AddBrowserExtension",
		"AsController4", "SetAllowExternalDrop(false)", "SetDispatcher", "EnumChildWindows",
		"RevokeDragDrop", "RegisterDragDrop", "RevokeDragDrop", "RegisterDragDrop",
		"GetClientRect", "Controller.SetBounds", "SetWindowPos",
	})
	webview := s.webview()
	equal(t, "scripts", webview.scripts, []string{ipcScript, "one", "two"})
	equal(t, "filters", webview.filters, []string{"http://app.* 0 0xffffffff"})
	equal(t, "address", webview.url, "http://app.localhost/index.html")
	slices.Sort(webview.extension)
	dir := *s.platform.ExtensionPath
	equal(t, "extensions", webview.extension, []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")})
	s.closed(t, w)
}

// ignoredByHandlers are the calls of the handlers whose failure upstream ignores.
var ignoredByHandlers = map[string]bool{
	"SetDispatcher": true, "AsController4": true, "SetAllowExternalDrop": true, "EnumChildWindows": true,
	"RevokeDragDrop": true, "RegisterDragDrop": true,
}

// Every call of the creation with the real handlers fails, or the window ends in it.
func TestRealCreation(t *testing.T) {
	withRealHandlers(t)
	eachKind(t, func(t *testing.T, child bool) {
		for _, answer := range []string{"posted", "inline"} {
			probe := newScene(child).everything()
			probe.sys.answer = answer
			w := probe.mustOpen(t)
			list := ops(probe.sys.calls)
			probe.closed(t, w)
			for _, op := range list {
				for _, how := range []string{"fails", "closing", "destroyed"} {
					s := newScene(child).everything()
					s.sys.answer = answer
					closed := false
					s.host.IsClosed = func() bool { return closed }
					switch how {
					case "fails":
						s.sys.fail[op] = WindowsError{Code: -1, Message: op}
					case "closing":
						s.sys.on[op] = func() { closed = true }
					case "destroyed":
						s.sys.on[op] = func() { s.sys.destroy(s.parent) }
					}
					w, err := s.open()
					if how == "fails" && op != "RegisterClassExW#1" {
						name, _, _ := strings.Cut(op, "#")
						var want error
						if !ignoredFailures[name] && !ignoredByHandlers[name] {
							want = wry.WebView2Error{Err: WindowsError{Code: -1, Message: op}}
						}
						equal(t, "error", err, want)
					}
					if how != "fails" {
						if !errors.Is(err, ErrWebViewClosed) {
							t.Errorf("%s %s: error %v", op, how, err)
						}
						equal(t, op+" "+how, len(s.sys.children(s.parent)), 0)
						s.sys.checkReleased(t)
					}
					s.closed(t, w)
					if t.Failed() {
						t.Fatalf("%s %s (%s)", op, how, answer)
					}
				}
			}
		}
	})
}

func TestFewHandlers(t *testing.T) {
	s := realScene(true)
	w := s.mustOpen(t)
	calls := quiet(s.sys.calls)
	calls = calls[slices.Index(calls, "AddWindowCloseRequested"):]
	equal(t, "calls", calls[:4], []string{"AddWindowCloseRequested", "AddNewWindowRequested", "SetDispatcher", "SetIsVisible(true)"})
	args := &fakeArgs{uri: "https://a"}
	equal(t, "error", s.webview().event(args, func(a *fakeArgs) error { return s.webview().newWindow[0](s.webview(), a) }), nil)
	equal(t, "without a handler", args.did, []string{"SetHandled(true)"})
	s.closed(t, w)
}

// The old filter call, and no download interface.
func TestMissingInterfaces(t *testing.T) {
	s := realScene(true)
	s.sys.missing["WebView22"] = true
	s.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": nil}
	s.platform.UseHTTPS = true
	w := s.mustOpen(t)
	equal(t, "filters", s.webview().filters, []string{"https://app.* 0"})
	s.closed(t, w)

	s = realScene(true)
	s.sys.missing["WebView4"] = true
	s.attributes.DownloadCompletedHandler = func(string, *string, bool) {}
	_, err := s.open()
	equal(t, "error", err, error(wry.WebView2Error{Err: WindowsError{Code: E_NOINTERFACE, Message: "No such interface supported"}}))
	s.sys.destroy(s.parent)
	s.sys.checkReleased(t)
}

// --- Simple events ---

func TestSimpleEvents(t *testing.T) {
	s := realScene(true)
	var got []string
	s.attributes.DocumentTitleChangedHandler = func(title string) { got = append(got, "title "+title) }
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { got = append(got, fmt.Sprint(e, " ", url)) }
	s.attributes.NavigationHandler = func(url string) bool { got = append(got, url); return url == "https://yes" }
	w := s.mustOpen(t)
	webview := s.webview()
	webview.titleText, webview.url = "T", "https://page"
	equal(t, "title", webview.title[0](webview), nil)
	equal(t, "loading", webview.loading[0](webview, nil), nil)
	equal(t, "completed", webview.completed[0](webview, nil), nil)
	for uri, want := range map[string]string{"https://yes": "SetCancel(false)", "https://no": "SetCancel(true)"} {
		got = got[:3]
		args := &fakeArgs{uri: uri}
		equal(t, "error", fire(t, webview, webview.navigation, args), nil)
		equal(t, uri, args.did, []string{want})
		equal(t, "events", got, []string{"title T", fmt.Sprint(wry.PageLoadStarted, " https://page"), fmt.Sprint(wry.PageLoadFinished, " https://page"), uri})
	}

	// Null arguments, and calls that fail: the handler is not asked and WebView2 gets the error.
	got = nil
	for _, err := range []error{webview.title[0](nil), webview.loading[0](nil, nil), webview.completed[0](nil, nil), webview.navigation[0](nil), webview.newWindow[0](webview, nil)} {
		equal(t, "null", err, nil)
	}
	failure := WindowsError{Code: -5}
	s.sys.fail["DocumentTitle"], s.sys.fail["Source"], s.sys.fail["Args.Uri"] = failure, failure, failure
	equal(t, "title", webview.title[0](webview), error(failure))
	equal(t, "loading", webview.loading[0](webview, nil), error(failure))
	equal(t, "navigation", fire(t, webview, webview.navigation, &fakeArgs{}), error(failure))
	equal(t, "calls", len(got), 0)
	s.closed(t, w)
}

// window.close() in the page destroys the container, once, and never another window.
func TestWindowCloseRequested(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		s := realScene(child)
		w := s.mustOpen(t)
		requested := s.webview().close[0]
		equal(t, "error", requested(), nil)
		equal(t, "containers", len(s.sys.children(s.parent)), 0)
		equal(t, "again", requested(), nil)
		equal(t, "calls", s.sys.count["DestroyWindow"], 1)
		s.closed(t, w)
	})
}

func TestPermissions(t *testing.T) {
	s := realScene(true)
	var asked []wry.PermissionKind
	answer := wry.PermissionResponseAllow
	s.attributes.Clipboard = true
	s.attributes.PermissionHandler = func(kind wry.PermissionKind) wry.PermissionResponse {
		asked = append(asked, kind)
		return answer
	}
	w := s.mustOpen(t)
	webview := s.webview()
	clipboard, handler := webview.permission[:1], webview.permission[1:]
	for kind := range int32(14) {
		args := &fakeArgs{kind: kind}
		equal(t, "error", fire(t, webview, clipboard, args), nil)
		if kind == COREWEBVIEW2_PERMISSION_KIND_CLIPBOARD_READ {
			equal(t, "clipboard", args.did, []string{"SetState(1)"})
		} else {
			equal(t, "not the clipboard", len(args.did), 0)
		}
		equal(t, "error", fire(t, webview, handler, args), nil)
	}
	equal(t, "kinds", asked, []wry.PermissionKind{
		wry.PermissionKindOther, wry.PermissionKindMicrophone, wry.PermissionKindCamera, wry.PermissionKindGeolocation,
		wry.PermissionKindNotifications, wry.PermissionKindSensors, wry.PermissionKindClipboardRead,
		wry.PermissionKindAutomaticDownloads, wry.PermissionKindFileSystemAccess, wry.PermissionKindAutoplay,
		wry.PermissionKindLocalFonts, wry.PermissionKindMidi, wry.PermissionKindWindowManagement, wry.PermissionKindOther,
	})
	for response, want := range map[wry.PermissionResponse][]string{
		wry.PermissionResponseAllow: {"SetState(1)"}, wry.PermissionResponseDeny: {"SetState(2)"}, wry.PermissionResponseDefault: nil,
	} {
		answer = response
		args := &fakeArgs{kind: 1}
		_ = fire(t, webview, handler, args)
		equal(t, "answer", args.did, want)
	}
	s.sys.fail["PermissionKind"] = WindowsError{Code: -1}
	equal(t, "error", fire(t, webview, clipboard, &fakeArgs{}), error(WindowsError{Code: -1}))
	equal(t, "error", fire(t, webview, handler, &fakeArgs{}), error(WindowsError{Code: -1}))
	equal(t, "null", errors.Join(clipboard[0](nil), handler[0](nil)), nil)
	s.closed(t, w)
}

// --- IPC ---

func TestIPC(t *testing.T) {
	s := realScene(true)
	var got []wry.Request[string]
	s.attributes.IPCHandler = func(r wry.Request[string]) { got = append(got, r) }
	w := s.mustOpen(t)
	webview := s.webview()
	equal(t, "error", fire(t, webview, webview.message, &fakeArgs{uri: "https://sub.example:8443/a?b", message: `{"x":"\u00e9"}`}), nil)
	equal(t, "requests", len(got), 1)
	equal(t, "address", got[0].URI.String(), "https://sub.example:8443/a?b")
	equal(t, "body", got[0].Body, `{"x":"\u00e9"}`)
	equal(t, "method", got[0].Method.String(), "GET")

	// An address that http does not take is dropped in silence.
	equal(t, "error", fire(t, webview, webview.message, &fakeArgs{uri: "about: blank", message: "x"}), nil)
	// Not a string.
	s.sys.fail["TryGetWebMessageAsString"] = WindowsError{Code: -2147024809}
	equal(t, "error", fire(t, webview, webview.message, &fakeArgs{uri: "https://a", message: "x"}), error(WindowsError{Code: -2147024809}))
	s.sys.fail["Args.Source"] = WindowsError{Code: -1}
	equal(t, "error", fire(t, webview, webview.message, &fakeArgs{}), error(WindowsError{Code: -1}))
	equal(t, "null", webview.message[0](nil), nil)
	equal(t, "requests", len(got), 1)
	s.closed(t, w)
}

// The handler closes the web view, or its window, inside each event.
func TestCloseInsideEvents(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, how := range []string{"web view", "window", "container"} {
			for _, event := range []string{"title", "loading", "navigation", "message", "permission", "newWindow", "download", "state", "resource", "closeRequested"} {
				t.Run(event+"/"+how, func(t *testing.T) {
					s := realScene(child)
					var w InnerWebView
					calls := 0
					end := func() {
						calls++
						switch how {
						case "web view":
							_ = w.Close()
						case "window":
							s.sys.destroy(s.parent)
						case "container":
							s.sys.destroy(w.HWND())
						}
					}
					a := &s.attributes
					a.DocumentTitleChangedHandler = func(string) { end() }
					a.OnPageLoadHandler = func(wry.PageLoadEvent, string) { end() }
					a.NavigationHandler = func(string) bool { end(); return true }
					a.IPCHandler = func(wry.Request[string]) { end() }
					a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { end(); return wry.PermissionResponseDeny }
					a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
						end()
						return wry.NewWindowResponseAllow{}
					}
					a.DownloadStartedHandler = func(string, *string) bool { end(); return true }
					a.DownloadCompletedHandler = func(string, *string, bool) { end() }
					a.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": func(_ wry.WebViewID, _ wry.Request[[]byte], r *wry.RequestAsyncResponder) {
						end()
						r.Respond(wry.DefaultResponse([]byte("late")))
					}}
					w = s.mustOpen(t)
					webview := s.webview()
					args := &fakeArgs{uri: "https://a", features: &fakeFeatures{}, operation: &fakeOperation{state: COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED},
						request: &fakeRequest{uri: "http://app.localhost/", verb: "GET"}}
					switch event {
					case "title":
						_ = webview.event(args, func(*fakeArgs) error { return webview.title[0](webview) })
					case "loading":
						_ = webview.event(args, func(*fakeArgs) error { return webview.loading[0](webview, nil) })
					case "navigation":
						_ = fire(t, webview, webview.navigation, args)
					case "message":
						_ = fire(t, webview, webview.message, args)
					case "permission":
						_ = fire(t, webview, webview.permission, args)
					case "newWindow":
						_ = webview.event(args, func(a *fakeArgs) error { return webview.newWindow[0](webview, a) })
						s.sys.pump()
						equal(t, "completed", args.complete, 1)
					case "download":
						_ = fire(t, webview, webview.download, args)
					case "state":
						_ = webview.event(args, func(a *fakeArgs) error {
							a.operation.AddRef()
							defer a.operation.Release()
							return downloadStateChanged(a.operation, func(DownloadOperation, string, *string, bool) { end() })
						})
					case "resource":
						_ = fire(t, webview, webview.resource, args)
						want := 1
						if how != "web view" || child {
							want = 0
						}
						equal(t, "completed", args.complete, want)
					case "closeRequested":
						end()
					}
					equal(t, "calls", calls, 1)
					s.closed(t, w)
				})
			}
		}
	})
}

// --- New windows ---

type newWindowScene struct {
	*scene
	w       InnerWebView
	handler func(string, wry.NewWindowFeatures) wry.NewWindowResponse
}

func newNewWindowScene(t *testing.T, child bool) *newWindowScene {
	s := &newWindowScene{scene: realScene(child)}
	s.attributes.NewWindowReqHandler = func(url string, f wry.NewWindowFeatures) wry.NewWindowResponse {
		return s.handler(url, f)
	}
	s.w = s.mustOpen(t)
	return s
}

func (s *newWindowScene) ask(features *fakeFeatures) (*fakeArgs, error) {
	args := &fakeArgs{uri: "https://new", features: features}
	webview := s.webview()
	return args, webview.event(args, func(a *fakeArgs) error { return webview.newWindow[0](webview, a) })
}

func TestNewWindowResponses(t *testing.T) {
	var asked wry.NewWindowFeatures
	for _, c := range []struct {
		name     string
		response func(s *newWindowScene) wry.NewWindowResponse
		want     []string
	}{
		{"allow", func(*newWindowScene) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }, []string{"SetHandled(false)", "Complete"}},
		{"deny", func(*newWindowScene) wry.NewWindowResponse { return wry.NewWindowResponseDeny{} }, []string{"SetHandled(true)", "Complete"}},
		{"nothing", func(*newWindowScene) wry.NewWindowResponse { return nil }, []string{"SetHandled(true)", "Complete"}},
		{"create", func(s *newWindowScene) wry.NewWindowResponse {
			return wry.NewWindowResponseCreate{WebView: Retain[WebView2](s.webview())}
		}, []string{"SetHandled(true)", "SetNewWindow", "Complete"}},
		{"create of nothing", func(*newWindowScene) wry.NewWindowResponse {
			return wry.NewWindowResponseCreate{WebView: Owned[WebView2]{}}
		}, []string{"SetHandled(true)", "Complete"}},
		{"create of something else", func(*newWindowScene) wry.NewWindowResponse { return wry.NewWindowResponseCreate{WebView: 1} },
			[]string{"SetHandled(true)", "Complete"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newNewWindowScene(t, true)
			calls := 0
			s.handler = func(url string, f wry.NewWindowFeatures) wry.NewWindowResponse {
				calls++
				asked = f
				equal(t, "address", url, "https://new")
				equal(t, "opener", f.Opener.WebView, any(s.webview()))
				f.Opener.Environment.(*fakeEnvironment).alive("the handler")
				return c.response(s)
			}
			args, err := s.ask(&fakeFeatures{hasPosition: true, left: 1, top: 2, hasSize: true, width: 3, height: 4})
			equal(t, "error", err, nil)
			equal(t, "calls before the message", calls, 0)
			equal(t, "deferral", args.deferral, 1)
			s.sys.calls = nil
			s.sys.pump()
			equal(t, "calls", calls, 1)
			equal(t, "answer", args.did, c.want)
			equal(t, "redrawn", s.sys.calls[len(s.sys.calls)-1], "RedrawWindow(2)")
			equal(t, "position", asked.Position, &tao.LogicalPosition{X: 1, Y: 2})
			equal(t, "size", asked.Size, &wry.LogicalSize{Width: 3, Height: 4})
			s.closed(t, s.w)
		})
	}
}

func TestNewWindowFailures(t *testing.T) {
	s := newNewWindowScene(t, true)
	calls := 0
	var asked wry.NewWindowFeatures
	s.handler = func(_ string, f wry.NewWindowFeatures) wry.NewWindowResponse {
		calls++
		asked = f
		return wry.NewWindowResponseAllow{}
	}
	failure := WindowsError{Code: -7}
	for _, op := range []string{"Args.Uri", "GetDeferral"} {
		s.sys.fail[op] = failure
		_, err := s.ask(&fakeFeatures{})
		equal(t, op, err, error(failure))
		delete(s.sys.fail, op)
	}
	s.sys.pump()
	equal(t, "calls", calls, 0)

	// The features are optional.
	s.sys.fail["WindowFeatures"] = failure
	_, err := s.ask(&fakeFeatures{hasSize: true})
	equal(t, "error", err, nil)
	s.sys.pump()
	equal(t, "size", asked.Size == nil && asked.Position == nil, true)
	delete(s.sys.fail, "WindowFeatures")
	_, _ = s.ask(&fakeFeatures{})
	s.sys.pump()
	equal(t, "size", asked.Size == nil && asked.Position == nil, true)
	equal(t, "calls", calls, 2)

	// No sender: upstream panics.
	webview := s.webview()
	unknown := &fakeArgs{}
	equal(t, "error", webview.event(unknown, func(a *fakeArgs) error { return webview.newWindow[0](nil, a) }), nil)
	s.sys.pump()
	equal(t, "without a sender", unknown.did, []string{"SetHandled(true)"})
	equal(t, "calls", calls, 2)

	// The handler panics: the page does not wait for ever.
	s.handler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse { panic("application") }
	args, _ := s.ask(&fakeFeatures{})
	func() {
		defer func() { _ = recover() }()
		s.sys.pump()
	}()
	equal(t, "answer", args.did, []string{"SetHandled(true)", "Complete"})
	s.closed(t, s.w)
}

// The handler makes another web view, which waits with a message pump, in which the first
// page asks for the next window.
func TestNewWindowOpensAnotherWebView(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		s := newNewWindowScene(t, child)
		first := s.webview()
		var windows []InnerWebView
		var inner *fakeArgs
		depth := 0
		s.handler = func(_ string, f wry.NewWindowFeatures) wry.NewWindowResponse {
			depth++
			defer func() { depth-- }()
			if inner == nil {
				inner = &fakeArgs{uri: "https://new", features: &fakeFeatures{}}
				_ = first.event(inner, func(a *fakeArgs) error { return first.newWindow[0](first, a) })
			} else {
				equal(t, "inside the first one", depth, 2)
			}
			next := newScene(true)
			next.sys, next.parent = s.sys, s.sys.addParent(5, 5)
			next.host.Sys, next.host.Handlers = s.sys, nil
			next.platform.Environment = Retain(f.Opener.Environment.(Environment))
			s.sys.queue = append(s.sys.queue, s.sys.posts.take(s.sys)...)
			w := next.mustOpen(t)
			windows = append(windows, w)
			return wry.NewWindowResponseCreate{WebView: w.WebView()}
		}
		args := &fakeArgs{uri: "https://new", features: &fakeFeatures{}}
		_ = first.event(args, func(a *fakeArgs) error { return first.newWindow[0](first, a) })
		s.sys.pump()
		for i, a := range []*fakeArgs{args, inner} {
			equal(t, "answer", a.did, []string{"SetHandled(true)", "SetNewWindow", "Complete"})
			equal(t, "window", a.newWindow == windows[1-i].webview.Get(), true)
		}
		for _, w := range windows {
			_ = w.Close()
			s.sys.destroy(w.parent.hwnd)
		}
		s.closed(t, s.w)
	})
}

// The window ends, or the web view is closed, inside each call of the event and of the
// message.
func TestCloseInsideNewWindow(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		run := func(op, how string) []string {
			s := newNewWindowScene(t, child)
			s.handler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
				return wry.NewWindowResponseCreate{WebView: Retain[WebView2](s.webview())}
			}
			s.sys.calls, s.sys.count = nil, map[string]int{}
			if op != "" {
				s.sys.on[op] = func() {
					if how == "window" {
						s.sys.destroy(s.parent)
					} else {
						_ = s.w.Close()
					}
				}
			}
			args, _ := s.ask(&fakeFeatures{hasPosition: true, hasSize: true})
			s.sys.pump()
			list := ops(s.sys.calls)
			if args.complete > 1 {
				t.Errorf("%s: completed twice", op)
			}
			s.closed(t, s.w)
			return list
		}
		for _, op := range run("", "") {
			run(op, "window")
			run(op, "web view")
		}
	})
}

// Between the event and the message the window ends, the web view is closed, or the message
// was never posted.
func TestNewWindowWithoutItsMessage(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, how := range []string{"window", "container", "web view", "not posted"} {
			t.Run(how, func(t *testing.T) {
				s := newNewWindowScene(t, child)
				calls := 0
				s.handler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
					calls++
					return wry.NewWindowResponseDeny{}
				}
				s.sys.posts.fail = how == "not posted"
				args, err := s.ask(&fakeFeatures{})
				equal(t, "error", err, nil)
				want := 0
				switch how {
				case "window":
					s.sys.destroy(s.parent)
				case "container":
					s.sys.destroy(s.w.HWND())
				case "web view":
					_ = s.w.Close()
					if !child { // the container is there, and so is the message, as upstream
						want = 1
					}
				}
				s.sys.pump()
				equal(t, "calls", calls, want)
				equal(t, "completed", args.complete, want)
				s.closed(t, s.w)
			})
		}
	})
}

// The number in the message is not an address, so a message of somebody else does nothing.
func TestForeignMessage(t *testing.T) {
	s := newNewWindowScene(t, true)
	for _, id := range []uintptr{0, 1, 1 << 40} {
		equal(t, "result", s.sys.send(s.w.HWND(), fakeExecMessage, id, 0), 0)
	}
	equal(t, "redrawn", s.sys.count["RedrawWindow"], 0)
	equal(t, "other messages", s.sys.send(s.w.HWND(), WM_USER, 0, 0), 7)
	s.closed(t, s.w)
}

// --- Downloads ---

func TestDownloads(t *testing.T) {
	const verbatim = `\\?\C:\Users\x\file.txt`
	for _, c := range []struct {
		name               string
		started, completed bool
		allow              bool
		want               []string
	}{
		{"allowed", true, false, true, []string{`SetResultFilePath(C:\Users\x\file.txt)`, "SetHandled(true)"}},
		{"refused", true, true, false, []string{"SetCancel(true)"}},
		{"only completed", false, true, false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := realScene(true)
			var got []string
			if c.started {
				s.attributes.DownloadStartedHandler = func(url string, path *string) bool {
					got = append(got, "started "+url+" "+*path)
					*path = verbatim
					return c.allow
				}
			}
			if c.completed {
				s.attributes.DownloadCompletedHandler = func(url string, path *string, success bool) {
					if path == nil {
						path = ptr("none")
					}
					got = append(got, fmt.Sprint("completed ", url, " ", *path, " ", success))
				}
			}
			w := s.mustOpen(t)
			webview := s.webview()
			operation := &fakeOperation{fakeObject: newObject(s.sys, "DownloadOperation"), uri: "https://file", path: `C:\result`}
			args := &fakeArgs{operation: operation, path: `C:\proposed`}
			equal(t, "error", fire(t, webview, webview.download, args), nil)
			equal(t, "answer", args.did, c.want)
			var want []string
			if c.started {
				want = append(want, `started https://file C:\proposed`)
			}
			equal(t, "listeners", len(operation.changed) != 0, c.completed)
			if c.completed {
				for _, state := range []int32{COREWEBVIEW2_DOWNLOAD_STATE_IN_PROGRESS, 1, COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED} {
					operation.state = state
					equal(t, "error", operation.changed[0](operation), nil)
				}
				want = append(want, "completed https://file none false", `completed https://file C:\result true`)
				equal(t, "null", operation.changed[0](nil), nil)
			}
			equal(t, "calls", got, want)
			equal(t, "null", webview.download[0](nil), nil)
			operation.Release()
			s.closed(t, w)
		})
	}
}

// Each call of the two download events fails once. The error goes to WebView2.
func TestDownloadFailures(t *testing.T) {
	run := func(fail string) (list []string, calls int, err error) {
		s := realScene(true)
		s.attributes.DownloadStartedHandler = func(string, *string) bool { calls++; return true }
		s.attributes.DownloadCompletedHandler = func(string, *string, bool) { calls++ }
		w := s.mustOpen(t)
		s.sys.calls, s.sys.count = nil, map[string]int{}
		if fail != "" {
			s.sys.fail[fail] = WindowsError{Code: -3, Message: fail}
		}
		webview := s.webview()
		operation := &fakeOperation{fakeObject: newObject(s.sys, "DownloadOperation"), state: COREWEBVIEW2_DOWNLOAD_STATE_COMPLETED}
		err = fire(t, webview, webview.download, &fakeArgs{operation: operation})
		if len(operation.changed) != 0 && err == nil {
			err = operation.changed[0](operation)
		}
		list = ops(s.sys.calls)
		operation.Release()
		s.closed(t, w)
		return list, calls, err
	}
	list, calls, err := run("")
	equal(t, "calls", calls, 2)
	equal(t, "error", err, nil)
	equal(t, "list", len(list), 10)
	for _, op := range list {
		_, _, err := run(op)
		equal(t, op, err, error(WindowsError{Code: -3, Message: op}))
	}
}

// --- Custom protocols ---

type protocolScene struct {
	*scene
	w        InnerWebView
	requests []wry.Request[[]byte]
	ids      []string
	respond  []*wry.RequestAsyncResponder
	inside   func(*wry.RequestAsyncResponder)
}

func newProtocolScene(t *testing.T, child bool) *protocolScene {
	s := &protocolScene{scene: realScene(child)}
	s.attributes.ID = ptr("label")
	s.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{
		"app": func(id wry.WebViewID, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			s.ids = append(s.ids, id)
			s.requests = append(s.requests, request)
			s.respond = append(s.respond, responder)
			if s.inside != nil {
				s.inside(responder)
			}
		},
		"other": func(wry.WebViewID, wry.Request[[]byte], *wry.RequestAsyncResponder) { t.Error("the wrong protocol") },
	}
	s.w = s.mustOpen(t)
	return s
}

func (s *protocolScene) get(t *testing.T, request *fakeRequest) (*fakeArgs, error) {
	t.Helper()
	args := &fakeArgs{request: request}
	return args, fire(t, s.webview(), s.webview().resource, args)
}

// answered checks that no request waits for an answer anymore.
func (s *protocolScene) answered(t *testing.T) {
	t.Helper()
	if d := dispatcherOf(s.sys, s.w.HWND()); d != nil {
		equal(t, "open requests", len(d.requests), 0)
	}
}

func simpleRequest() *fakeRequest { return &fakeRequest{uri: "http://app.localhost/a", verb: "GET"} }

func response(status uint16, body string, headers ...string) wry.Response[[]byte] {
	r := wry.DefaultResponse([]byte(body))
	r.Status, _ = porthttp.StatusCodeFromUint16(status)
	for i := 0; i < len(headers); i += 2 {
		value, err := porthttp.ParseHeaderValueBytes([]byte(headers[i+1]))
		if err != nil {
			panic(err)
		}
		r.Headers.Append(porthttp.MustParseHeaderName(headers[i]), value)
	}
	return r
}

func TestProtocolRequest(t *testing.T) {
	s := newProtocolScene(t, true)
	body := strings.Repeat("0123456789", 500)
	args, err := s.get(t, &fakeRequest{uri: "http://app.localhost/a/b?c=http://app.x", verb: "POST", body: []byte(body),
		headers: [][2]string{{"Content-Type", "text/plain"}, {"X-A", "1"}, {"x-a", "2"}, {"Origin", "http://app.localhost"}}})
	equal(t, "error", err, nil)
	request := s.requests[0]
	equal(t, "id", s.ids, []string{"label"})
	equal(t, "method", request.Method.String(), "POST")
	equal(t, "address", request.URI.String(), "app://localhost/a/b?c=app://x")
	equal(t, "headers", headersText(request.Headers), "content-type: text/plain\nx-a: 1\nx-a: 2\norigin: http://app.localhost\n")
	equal(t, "body", string(request.Body), body)
	equal(t, "deferral", args.deferral, 1)
	equal(t, "answered", len(args.did), 0)

	s.respond[0].Respond(response(201, "hello", "Content-Type", "text/html", "X-Bad", "\xff", "X-B", "1", "X-B", "2"))
	equal(t, "answer", args.did, []string{"SetResponse", "Complete"})
	r := args.response
	equal(t, "status", fmt.Sprint(r.status, " ", r.reason), "201 Created")
	equal(t, "headers", r.headers, "content-type: text/html\nx-b: 1\nx-b: 2\n")
	equal(t, "body", string(r.content), "hello")
	s.answered(t)

	// No body, a status without a name.
	args, _ = s.get(t, simpleRequest())
	equal(t, "body", s.requests[1].Body, []byte{})
	s.respond[1].Respond(response(599, ""))
	equal(t, "status", fmt.Sprint(args.response.status, " ", args.response.reason, len(args.response.content)), "599 OK0")
	s.answered(t)

	// Not ours.
	args, err = s.get(t, &fakeRequest{uri: "http://apps.localhost/"})
	equal(t, "error", err, nil)
	equal(t, "deferral", args.deferral, 0)
	equal(t, "null", s.webview().resource[0](nil), nil)
	equal(t, "requests", len(s.requests), 2)
	s.closed(t, s.w)
}

// Each call that prepares the request fails once. From the method on the page gets a 400
// with the error where the headers belong, as upstream.
func TestProtocolRequestFailures(t *testing.T) {
	full := func() *fakeRequest {
		r := simpleRequest()
		r.headers, r.body = [][2]string{{"a", "b"}}, []byte("x")
		return r
	}
	s := newProtocolScene(t, true)
	s.sys.calls = nil
	_, _ = s.get(t, full())
	list := ops(s.sys.calls)
	s.closed(t, s.w)
	equal(t, "calls", list, []string{"Args.Request#1", "Request.Uri#1", "Request.Method#1", "Headers#1", "GetIterator#1", "HasCurrentHeader#1",
		"GetCurrentHeader#1", "MoveNext#1", "Content#1", "Read#1", "Read#2", "GetDeferral#1"})
	for _, op := range list {
		t.Run(op, func(t *testing.T) {
			s := newProtocolScene(t, true)
			failure := WindowsError{Code: -9, Message: op}
			s.sys.count = map[string]int{}
			s.sys.fail[op] = failure
			args, err := s.get(t, full())
			switch op {
			case "Args.Request#1", "Request.Uri#1":
				equal(t, "error", err, error(failure))
				equal(t, "calls", len(s.requests)+len(args.did), 0)
			case "Content#1", "GetDeferral#1": // no body, no deferral
				equal(t, "error", err, nil)
				equal(t, "calls", len(s.requests), 1)
				s.respond[0].Respond(response(200, "x"))
				equal(t, "status", args.response.status, 200)
				equal(t, "completed", args.complete, args.deferral)
			default:
				equal(t, "error", err, nil)
				equal(t, "calls", len(s.requests), 0)
				equal(t, "answer", args.did, []string{"SetResponse"})
				equal(t, "status", fmt.Sprint(args.response.status, args.response.reason), "400Bad Request")
				equal(t, "text", args.response.headers, wry.WebView2Error{Err: failure}.Error())
			}
			s.closed(t, s.w)
		})
	}
	for name, change := range map[string]func(*fakeRequest){
		"method":  func(r *fakeRequest) { r.verb = "G ET" },
		"header":  func(r *fakeRequest) { r.headers = [][2]string{{"a b", "c"}} },
		"address": func(r *fakeRequest) { r.uri = "http://app.local host/" },
	} {
		s := newProtocolScene(t, true)
		request := simpleRequest()
		change(request)
		args, _ := s.get(t, request)
		equal(t, name, fmt.Sprint(args.response.status, args.response.headers != "", len(s.requests)), "400 true 0")

		s.sys.fail["CreateWebResourceResponse"] = WindowsError{Code: -8}
		request = simpleRequest()
		change(request)
		_, err := s.get(t, request)
		equal(t, name, err, error(WindowsError{Code: -8}))
		s.closed(t, s.w)
	}
}

func TestProtocolAnswerFailures(t *testing.T) {
	s := newProtocolScene(t, true)
	args, _ := s.get(t, simpleRequest())
	s.sys.count = map[string]int{}
	s.sys.fail["CreateWebResourceResponse#1"] = WindowsError{Code: -8, Message: "m"}
	s.respond[0].Respond(response(200, "x"))
	equal(t, "status", args.response.status, 400)
	equal(t, "text", args.response.headers, WindowsError{Code: -8, Message: "m"}.Error())
	equal(t, "completed", args.complete, 1)
	s.answered(t)

	args, _ = s.get(t, simpleRequest())
	s.sys.fail["CreateWebResourceResponse"] = WindowsError{Code: -8}
	s.respond[1].Respond(response(200, "x"))
	equal(t, "answer", args.did, []string{"Complete"})
	s.answered(t)
	s.closed(t, s.w)
}

// The answer comes now or later, from this thread or another, twice, never, and before or
// after the web view, the container or the window has ended.
func TestProtocolResponder(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, thread := range []string{"same", "other"} {
			for _, when := range []string{"inside", "later", "twice", "never", "web view closed", "container gone", "window gone",
				"window gone before the message", "not posted"} {
				t.Run(thread+"/"+when, func(t *testing.T) {
					s := newProtocolScene(t, child)
					respond := func(r *wry.RequestAsyncResponder, body string) {
						if thread == "same" {
							r.Respond(response(200, body))
							return
						}
						var wait sync.WaitGroup
						wait.Add(1)
						go func() {
							defer wait.Done()
							r.Respond(response(200, body))
						}()
						wait.Wait()
					}
					if when == "inside" {
						s.inside = func(r *wry.RequestAsyncResponder) { respond(r, "one") }
					}
					args, err := s.get(t, simpleRequest())
					equal(t, "error", err, nil)
					want := 1
					switch when {
					case "later":
						respond(s.respond[0], "one")
					case "twice":
						respond(s.respond[0], "one")
						respond(s.respond[0], "two")
					case "never":
						want = 0
					case "web view closed":
						_ = s.w.Close()
						respond(s.respond[0], "one")
						if child { // the container is gone too
							want = 0
						}
					case "container gone":
						s.sys.destroy(s.w.HWND())
						respond(s.respond[0], "one")
						want = 0
					case "window gone":
						s.sys.destroy(s.parent)
						respond(s.respond[0], "one")
						want = 0
					case "window gone before the message":
						respond(s.respond[0], "one")
						s.sys.destroy(s.parent)
						if thread == "other" {
							want = 0
						}
					case "not posted":
						s.sys.posts.fail = true
						respond(s.respond[0], "one")
						if thread == "other" { // upstream loses the answer too
							want = 0
						}
					}
					if thread == "other" && want == 1 {
						equal(t, "answered on the other thread", args.complete, 0)
					}
					s.sys.pump()
					equal(t, "completed", args.complete, want)
					if want == 1 {
						equal(t, "answer", args.did, []string{"SetResponse", "Complete"})
						equal(t, "body", string(args.response.content), "one")
						s.answered(t)
					}
					s.closed(t, s.w)
				})
			}
		}
	})
}

// Many threads answer while the window ends.
func TestProtocolAnswersRaceWithTheEnd(t *testing.T) {
	for range 20 {
		s := newProtocolScene(t, true)
		var all []*fakeArgs
		for range 16 {
			args, _ := s.get(t, simpleRequest())
			all = append(all, args)
		}
		var wait sync.WaitGroup
		for _, r := range s.respond {
			wait.Add(1)
			go func() {
				defer wait.Done()
				r.Respond(response(200, "x"))
			}()
		}
		s.sys.pump()
		s.sys.destroy(s.parent)
		wait.Wait()
		s.sys.pump()
		for _, args := range all {
			if args.complete > 1 {
				t.Error("completed twice")
			}
		}
		s.closed(t, s.w)
	}
}

// The window ends inside each call of a request and of its answer.
func TestCloseInsideRequests(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		run := func(op, how string, answered bool) []string {
			s := newProtocolScene(t, child)
			if answered {
				s.inside = func(r *wry.RequestAsyncResponder) { r.Respond(response(200, "x")) }
			}
			s.sys.calls, s.sys.count = nil, map[string]int{}
			if op != "" {
				s.sys.on[op] = func() {
					if how == "window" {
						s.sys.destroy(s.parent)
					} else {
						_ = s.w.Close()
					}
				}
			}
			request := simpleRequest()
			request.headers, request.body = [][2]string{{"a", "b"}}, []byte("x")
			args, _ := s.get(t, request)
			list := ops(s.sys.calls)
			if args.complete > 1 {
				t.Errorf("%s: completed twice", op)
			}
			s.closed(t, s.w)
			return list
		}
		for _, answered := range []bool{true, false} {
			for _, op := range run("", "", answered) {
				run(op, "window", answered)
				run(op, "web view", answered)
			}
		}
	})
}

// --- Scripts, extensions, navigation ---

func TestScriptAnswers(t *testing.T) {
	for _, answer := range []string{"inline", "posted", "twice"} {
		s := realScene(true)
		s.sys.answer = answer
		s.attributes.InitializationScripts = []wry.InitializationScript{{Script: "a"}, {Script: "b", ForMainFrameOnly: true}}
		w := s.mustOpen(t)
		equal(t, "scripts", w.webview.Get().(*fakeWebView).scripts, []string{"a", "b"})
		s.closed(t, w)
	}

	// The wait ends first. Upstream panics when the answer comes then.
	s := realScene(true)
	s.attributes.InitializationScripts = []wry.InitializationScript{{Script: "a"}}
	s.sys.on["CoreWebView2"] = func() { s.sys.answer = "never" }
	s.sys.on["AddScript"] = func() { s.sys.queue = append(s.sys.queue, func() { s.sys.destroy(s.parent) }) }
	_, err := s.open()
	equal(t, "error", err, ErrWebViewClosed)
	equal(t, "late", s.sys.late[0](), E_UNEXPECTED)
	equal(t, "later", s.sys.late[0](), S_OK)
	s.sys.checkReleased(t)

	// The answer is an error.
	s = realScene(true)
	w := s.mustOpen(t)
	s.webview().asyncHR = -4
	err = handlers{s.sys}.AddScriptToExecuteOnDocumentCreated(s.webview(), "x", w.windowGone)
	equal(t, "error", err, error(WindowsError{Code: -4, Message: "message fffffffc"}))
	s.closed(t, w)
}

func TestEval(t *testing.T) {
	for _, c := range []struct {
		name   string
		old    bool
		result *fakeScript
		hr     HRESULT
		fail   string
		want   []string
	}{
		{"result", false, &fakeScript{succeeded: true, json: `{"a":1}`}, 0, "", []string{`{"a":1}`}},
		{"exception", false, &fakeScript{json: "x"}, 0, "", []string{""}},
		{"unknown", false, &fakeScript{succeeded: true, json: "x"}, 0, "Succeeded", []string{""}},
		{"no result", false, nil, -6, "", nil},
		{"old interface", true, nil, -6, "", []string{"old result"}},
	} {
		for _, answer := range []string{"inline", "posted", "twice"} {
			t.Run(c.name+"/"+answer, func(t *testing.T) {
				s := realScene(true)
				w := s.mustOpen(t)
				s.sys.answer, s.sys.missing["WebView21"], s.sys.answers = answer, c.old, nil
				s.webview().result, s.webview().asyncHR = c.result, c.hr
				if c.fail != "" {
					s.sys.fail[c.fail] = WindowsError{Code: -1}
				}
				var got []string
				equal(t, "error", w.Eval("1+1", func(r string) { got = append(got, r) }), nil)
				s.sys.pump()
				equal(t, "results", got, c.want)
				first := S_OK
				if c.name == "no result" {
					first = c.hr
				}
				equal(t, "result of Invoke", s.sys.answers[0], first)
				equal(t, "without a callback", w.Eval("1+1", nil), nil)
				equal(t, "print", w.Print(), nil)
				s.sys.pump()
				scripts := s.webview().scripts
				equal(t, "script", strings.TrimPrefix(scripts[len(scripts)-1], "old "), "window.print()")
				s.closed(t, w)
			})
		}
	}

	// The callback closes the web view. An answer after the end finds nothing to break.
	s := realScene(true)
	w := s.mustOpen(t)
	s.webview().result = &fakeScript{succeeded: true}
	_ = w.Eval("x", func(string) { _ = w.Close() })
	s.sys.pump()
	equal(t, "closed", w.IsClosed(), true)
	s.closed(t, w)
}

func TestExtensions(t *testing.T) {
	s := realScene(true)
	w := s.mustOpen(t)
	h := handlers{s.sys}
	missing := filepath.Join(t.TempDir(), "missing")
	var ioError wry.IOError
	equal(t, "no path", h.LoadExtensions(s.webview(), "") != nil, true)
	if err := h.LoadExtensions(s.webview(), missing); !errors.As(err, &ioError) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error %v", err)
	}
	dir := t.TempDir()
	equal(t, "empty", h.LoadExtensions(s.webview(), dir), nil)
	_ = os.Mkdir(filepath.Join(dir, "x"), 0o700)
	equal(t, "one", h.LoadExtensions(s.webview(), dir+string(os.PathSeparator)), nil)
	equal(t, "paths", s.webview().extension, []string{filepath.Join(dir, "x")})
	s.webview().extension = nil
	equal(t, "one no sep", h.LoadExtensions(s.webview(), dir), nil)
	equal(t, "paths no sep", s.webview().extension, []string{filepath.Join(dir, "x")})
	for _, op := range []string{"AsWebView13", "Profile", "AsProfile7", "AddBrowserExtension"} {
		s.sys.fail[op] = WindowsError{Code: -1, Message: op}
		equal(t, op, h.LoadExtensions(s.webview(), dir), error(WindowsError{Code: -1, Message: op}))
		delete(s.sys.fail, op)
	}
	s.closed(t, w)
}

func TestLoadURLWithHeaders(t *testing.T) {
	headers := wry.NewHeaderMap()
	headers.Append(porthttp.MustParseHeaderName("X-One"), porthttp.MustHeaderValue("1"))
	bad, _ := porthttp.ParseHeaderValueBytes([]byte("\xff"))
	headers.Append(porthttp.MustParseHeaderName("X-Bad"), bad)

	s := realScene(true)
	s.attributes.URL, s.attributes.Headers = ptr("https://a"), headers
	w := s.mustOpen(t)
	request := s.webview().request
	equal(t, "request", request.verb+" "+request.uri+" "+request.text, "GET https://a x-one: 1\n")
	equal(t, "error", w.LoadURLWithHeaders("https://b", headers), nil)
	equal(t, "request", s.webview().request.uri, "https://b")

	s.sys.fail["CreateWebResourceRequest"] = WindowsError{Code: -1}
	equal(t, "ignored", w.LoadURLWithHeaders("https://c", headers), nil)
	equal(t, "request", s.webview().request.uri, "https://b")
	delete(s.sys.fail, "CreateWebResourceRequest")
	for _, op := range []string{"AsEnvironment9", "AsWebView10", "NavigateWithWebResourceRequest"} {
		failure := WindowsError{Code: -1, Message: op}
		s.sys.fail[op] = failure
		equal(t, op, w.LoadURLWithHeaders("https://c", headers), error(wry.WebView2Error{Err: failure}))
		delete(s.sys.fail, op)
	}
	s.closed(t, w)
}

// --- Drops ---

type dropScene struct {
	*scene
	w      InnerWebView
	events []wry.DragDropEvent
	target DropTarget
	inner  HWND
	inside func()
}

func newDropScene(t *testing.T, child bool) *dropScene {
	s := &dropScene{scene: realScene(child)}
	s.sys.inner = 2
	s.attributes.DragDropHandler = func(event wry.DragDropEvent) bool {
		s.events = append(s.events, event)
		if s.inside != nil {
			s.inside()
		}
		return true
	}
	s.w = s.mustOpen(t)
	s.inner = s.sys.children(s.w.HWND())[0].hwnd
	s.target = s.sys.windows[s.inner].drop.(*fakeDropTarget).DropTarget
	return s
}

func (s *dropScene) data(files, items []string) *fakeData {
	return &fakeData{fakeObject: newObject(s.sys, "DataObject"), files: files, items: items}
}

func TestDrops(t *testing.T) {
	s := newDropScene(t, true)
	files := s.data([]string{`C:\a`, `D:\b`}, nil)
	at, position := POINT{X: 110, Y: 220}, [2]int32{10, 20}
	effect := uint32(99)
	equal(t, "over before", s.target.DragOver(at, &effect), nil)
	equal(t, "effect", effect, DROPEFFECT_NONE)
	_ = s.target.DragEnter(files, at, &effect)
	equal(t, "effect", effect, DROPEFFECT_COPY)
	effect = 99
	_ = s.target.DragOver(at, &effect)
	equal(t, "effect", effect, DROPEFFECT_COPY)
	_ = s.target.DragLeave()
	_ = s.target.DragEnter(files, at, nil)
	equal(t, "freed", files.finished, 0) // as upstream
	_ = s.target.Drop(files, at)
	equal(t, "freed", files.finished, 1)
	paths := []string{`C:\a`, `D:\b`}
	equal(t, "events", s.events, []wry.DragDropEvent{
		wry.DragDropEnter{Paths: paths, Position: position}, wry.DragDropOver{Position: position}, wry.DragDropLeave{},
		wry.DragDropEnter{Paths: paths, Position: position}, wry.DragDropDrop{Paths: paths, Position: position},
	})

	// Long paths come as shell items, some without a path.
	s.events = nil
	long := s.data(nil, []string{"", `C:\long`})
	_ = s.target.DragEnter(long, at, &effect)
	_ = s.target.Drop(long, at)
	equal(t, "events", s.events, []wry.DragDropEvent{
		wry.DragDropEnter{Paths: []string{`C:\long`}, Position: position}, wry.DragDropDrop{Paths: []string{`C:\long`}, Position: position},
	})
	equal(t, "freed", long.finished, 0)

	// No files: nothing is reported, also after a drag with files.
	s.events = nil
	text := s.data(nil, []string{""})
	for _, data := range []DataObject{text, nil} {
		_ = s.target.DragEnter(data, at, &effect)
		equal(t, "effect", effect, DROPEFFECT_NONE)
		effect = 99
		_ = s.target.DragOver(at, &effect)
		equal(t, "effect over", effect, DROPEFFECT_NONE)
		_ = s.target.DragLeave()
		_ = s.target.Drop(data, at)
	}
	for _, op := range []string{"SHCreateShellItemArrayFromDataObject", "GetCount", "GetItemAt", "FileSystemPath"} {
		s.sys.fail[op] = WindowsError{Code: -1}
		_ = s.target.DragEnter(long, at, &effect)
		equal(t, op, effect, DROPEFFECT_NONE)
		delete(s.sys.fail, op)
	}
	equal(t, "events", len(s.events), 0)
	for _, data := range []*fakeData{files, long, text} {
		data.Release()
	}
	s.closed(t, s.w)
}

// The targets are revoked while their windows exist, whoever ends first, and once.
func TestDropTargetsAreRevoked(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, how := range []string{"web view", "container", "window", "inner window first", "moved inner window"} {
			t.Run(how, func(t *testing.T) {
				s := newDropScene(t, child)
				equal(t, "external drops", slices.Contains(s.sys.calls, "SetAllowExternalDrop(false)"), true)
				before, want := s.sys.count["RevokeDragDrop"], 2
				destroyed := 0
				s.sys.windows[s.w.HWND()].parentProc = func(msg uint32, _, _ uintptr) {
					if msg == WM_DESTROY {
						destroyed++
					}
				}
				var left COMObject
				switch how {
				case "web view":
					_ = s.w.Close()
				case "container":
					s.sys.destroy(s.w.HWND())
				case "window":
					s.sys.destroy(s.parent)
				case "inner window first":
					window := s.sys.windows[s.inner]
					left, window.drop = window.drop, nil // OLE keeps it for ever
					s.sys.destroy(s.inner)
					want = 1
					_ = s.w.Close()
				case "moved inner window":
					s.sys.windows[s.inner].parent = s.sys.addParent(1, 1)
					want = 1
					_ = s.w.Close()
					left, s.sys.windows[s.inner].drop = s.sys.windows[s.inner].drop, nil
				}
				equal(t, "revoked", s.sys.count["RevokeDragDrop"]-before, want)
				_ = s.w.Close()
				equal(t, "revoked", s.sys.count["RevokeDragDrop"]-before, want)
				if child || how == "container" || how == "window" {
					equal(t, "WM_DESTROY goes on", destroyed, 1)
				}
				// A target that OLE has kept does not reach the application anymore.
				data := s.data([]string{"x"}, nil)
				_ = s.target.DragEnter(data, POINT{}, nil)
				equal(t, "events", len(s.events), 0)
				data.Release()
				if left != nil {
					left.Release()
				}
				s.closed(t, s.w)
			})
		}
	})
}

func TestDropRegistrationFails(t *testing.T) {
	for op, want := range map[string]int{"RegisterDragDrop#1": 1, "RevokeDragDrop#1": 2, "AsController4": 2, "SetAllowExternalDrop": 2} {
		s := realScene(true)
		s.sys.inner = 2
		s.attributes.DragDropHandler = func(wry.DragDropEvent) bool { return false }
		s.sys.fail[op] = WindowsError{Code: -1}
		w := s.mustOpen(t)
		n := 0
		for _, child := range s.sys.children(w.HWND()) {
			if child.drop != nil {
				n++
			}
		}
		equal(t, op, n, want)
		s.closed(t, w)
	}
	// The window is gone when OLE looks.
	s := realScene(true)
	s.sys.inner = 1
	s.attributes.DragDropHandler = func(wry.DragDropEvent) bool { return false }
	s.sys.fail["RevokeDragDrop"] = WindowsError{Code: DRAGDROP_E_INVALIDHWND}
	w := s.mustOpen(t)
	equal(t, "registered", s.sys.count["RegisterDragDrop"], 0)
	s.closed(t, w)
}

// The controller is dropped while a target is registered: with its container, while the
// inner window goes on in another window, or by a WM_DESTROY that destroys nothing. The
// list of targets was drained before the registration was done.
func TestEndInsideADropRegistration(t *testing.T) {
	eachKind(t, func(t *testing.T, child bool) {
		for _, op := range []string{"RevokeDragDrop#1", "RegisterDragDrop#1"} {
			for _, how := range []string{"moved", "WM_DESTROY"} {
				t.Run(op+"/"+how, func(t *testing.T) {
					s := realScene(child)
					s.sys.inner = 2
					s.attributes.DragDropHandler = func(wry.DragDropEvent) bool { return false }
					var inner *fakeWindow
					s.sys.on[op] = func() {
						container := s.sys.children(s.parent)[0].hwnd
						inner = s.sys.children(container)[0]
						if how == "moved" {
							inner.parent = s.sys.addParent(1, 1)
							s.sys.destroy(s.parent)
						} else {
							s.sys.send(container, WM_DESTROY, 0, 0)
						}
					}
					w, err := s.open()
					registered, revoked := 0, 1
					if op == "RegisterDragDrop#1" {
						registered = 1
					}
					if how == "moved" {
						equal(t, "error", err, ErrWebViewClosed)
						equal(t, "OLE has the target", inner.drop != nil, registered == 1)
						if inner.drop != nil { // it cannot be revoked anymore
							inner.drop.Release()
							inner.drop = nil
						}
					} else {
						equal(t, "error", err, nil)
						revoked += registered
						equal(t, "OLE has the target", inner.drop != nil, false)
					}
					equal(t, "registered", s.sys.count["RegisterDragDrop"], registered)
					equal(t, "revoked", s.sys.count["RevokeDragDrop"], revoked)
					s.closed(t, w)
				})
			}
		}
	})
}

func TestCloseInsideADrop(t *testing.T) {
	for _, how := range []string{"web view", "window"} {
		s := newDropScene(t, true)
		s.inside = func() {
			s.inside = nil
			if how == "window" {
				s.sys.destroy(s.parent)
			} else {
				_ = s.w.Close()
			}
		}
		data := s.data([]string{"x"}, nil)
		effect := uint32(0)
		_ = s.target.DragEnter(data, POINT{}, &effect)
		_ = s.target.Drop(data, POINT{})
		equal(t, "freed", data.finished, 1)
		equal(t, "events", len(s.events), 1)
		data.Release()
		s.closed(t, s.w)
	}
}

// --- Paths ---

func TestSimplified(t *testing.T) {
	long := `\\?\C:\` + strings.Repeat(`a\`, 126)
	for path, want := range map[string]string{
		`\\?\C:\Windows`: `C:\Windows`, `\\?\c:\a\b.txt`: `c:\a\b.txt`, `\\?\C:\`: `C:\`, `\\?\C:`: `C:`, `\\?\C:\a\\b`: `C:\a\\b`,
		`C:\a`: "", `\\?\UNC\s\x`: "", `\\.\C:\a`: "", `\\?\C:\COM1`: "", `\\?\C:\con.txt`: "", `\\?\C:\a\nul .x\b`: "",
		`\\?\C:\COM0`: `C:\COM0`, `\\?\C:\.con`: `C:\.con`, `\\?\C:\a.`: "", `\\?\C:\a `: "", `\\?\C:\a\..\b`: "", `\\?\C:\.`: "",
		`\\?\C:\a/b`: "", `\\?\C:\a*`: "", "\\\\?\\C:\\a\x01": "", "\\\\?\\C:\\a\xff": "", `\\?\1:\a`: "", `\\?\C:a`: "", `\\?\C`: "", `\\?\Cx\a`: "", "": "",
		long + "a": long[4:] + "a", long + "aa": "", `\\?\C:\` + strings.Repeat("é", 253): `C:\` + strings.Repeat("é", 253),
	} {
		if want == "" {
			want = path
		}
		equal(t, path, simplified(path), want)
	}
	equal(t, "name of 255", isValidFilename(strings.Repeat("a", 255)), true)
	equal(t, "name of 256", isValidFilename(strings.Repeat("a", 256)), false)
	equal(t, "empty name", isValidFilename(""), false)
}

func TestPopupNavigationDetails(t *testing.T) {
	s := &newWindowScene{scene: realScene(false)}
	var got wry.Navigation
	s.attributes.Extension.Navigating = func(n wry.Navigation) { got = n }
	called := false
	s.attributes.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
		called = true
		if !got.NewWindow || got.Type != wry.NavigationLinkClicked {
			t.Errorf("popup details %+v", got)
		}
		return wry.NewWindowResponseDeny{}
	}
	s.w = s.mustOpen(t)
	defer s.closed(t, s.w)
	if _, err := s.ask(&fakeFeatures{}); err != nil {
		t.Fatal(err)
	}
	if got.NewWindow {
		t.Fatal("popup details arrived before dispatch")
	}
	s.sys.pump()
	if !called {
		t.Fatal("no popup request")
	}
}
