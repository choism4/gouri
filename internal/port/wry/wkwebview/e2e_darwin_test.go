//go:build darwin && !ios

package wkwebview

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/internal/port/sys/objc"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
)

// The test in this file shows windows, so it runs on CI only, in a child process whose main thread
// runs the loop of AppKit.

func init() {
	children["webview"] = func() error { return runApplication(webviewChild) }
	children["container"] = func() error { return runApplication(containerChild) }
}

// TestE2ENativeWebView takes real web views through their life and checks that every object is
// deallocated at the end.
func TestE2ENativeWebView(t *testing.T) { runChild(t, "webview") }

// TestE2EContainerIsReleased closes a web view in a window that stays open. The window then has the only
// reference to the container, so the container goes away at the moment the window gets another content.
func TestE2EContainerIsReleased(t *testing.T) { runChild(t, "container") }

func runChild(t *testing.T, name string) {
	t.Helper()
	guitest.Require(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childVariable+"="+name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("%v", err)
	}
	t.Logf("%s", out)
}

// runApplication runs fn beside the loop of AppKit and exits.
func runApplication(fn func(*session) error) error {
	send(app(), "setActivationPolicy:", 0) // regular
	go func() {
		time.Sleep(time.Second)
		if err := fn(&session{messages: make(chan string, 100)}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	send(app(), "run")
	return errors.New("the loop has ended")
}

type session struct {
	messages chan string
	errs     []error
	requests []request
}

func (s *session) check(ok bool, format string, args ...any) {
	if message := fmt.Sprintf(format, args...); ok {
		fmt.Println("ok  ", message)
	} else {
		s.errs = append(s.errs, errors.New(message))
		fmt.Println("FAIL", message)
	}
}

// wait returns the next message of a page, or "" after some seconds.
func (s *session) wait() string {
	select {
	case m := <-s.messages:
		return m
	case <-time.After(20 * time.Second):
		return ""
	}
}

func onMain(fn func()) { objc.DispatchMainSync(fn) }

// until asks on the main thread until the answer is yes.
func until(fn func() bool) (ok bool) {
	for range 100 {
		if onMain(func() { ok = fn() }); ok {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// nativeWindow is a window as tao leaves it to wry.
type nativeWindow struct{ id, view ID }

func (w nativeWindow) WindowHandle() (any, error) { return AppKitWindowHandle{NSView: w.view}, nil }

func newNativeWindow() nativeWindow {
	const titledClosableResizable, buffered = uint(1 | 2 | 8), uint(2)
	frame := NSRect{NSPoint{100, 100}, NSSize{640, 480}}
	id := ID(send(ID(send(class("NSWindow"), "alloc")), "initWithContentRect:styleMask:backing:defer:", frame, titledClosableResizable, buffered, false))
	send(id, "setReleasedWhenClosed:", false)
	view := ID(send(ID(send(class("NSView"), "alloc")), "init"))
	send(id, "setContentView:", obj(view))
	send(id, "makeKeyAndOrderFront:", objcID(0))
	return nativeWindow{id, view}
}

// close replaces the content first. AppKit can keep a closed window for a while, and that would keep the
// container of its web view too. TestE2EContainerIsReleased is about the container alone.
func (w nativeWindow) close() {
	w.replaceContent()
	send(w.id, "close")
	sys.Release(w.id)
	sys.Release(w.view)
}

func (w nativeWindow) replaceContent() {
	view := ID(send(ID(send(class("NSView"), "alloc")), "init"))
	send(w.id, "setContentView:", obj(view))
	sys.Release(view)
}

// plainDelegates stands in for slice M4: objects that answer nothing.
type plainDelegates struct{}

func plain() (ID, error) { return ID(send(class("NSObject"), "new")), nil }

func (plainDelegates) NewNavigationDelegate(NavigationDelegateParams) (ID, error) { return plain() }
func (plainDelegates) NewDownloadDelegate(func(string, *string) bool, func(string, *string, bool)) (ID, error) {
	return plain()
}
func (plainDelegates) NewUIDelegate(func(string, wry.NewWindowFeatures) wry.NewWindowResponse, func(wry.PermissionKind) wry.PermissionResponse) (ID, error) {
	return plain()
}
func (plainDelegates) DraggingEntered(ID, *WryWebViewIvars, ID) uint      { return 0 }
func (plainDelegates) DraggingUpdated(ID, *WryWebViewIvars, ID) uint      { return 0 }
func (plainDelegates) PerformDragOperation(ID, *WryWebViewIvars, ID) bool { return false }
func (plainDelegates) DraggingExited(ID, *WryWebViewIvars, ID)            {}
func (plainDelegates) OtherMouseDown(ID, ID)                              {}
func (plainDelegates) OtherMouseUp(ID, ID)                                {}

const page = `<!doctype html><title>first</title><body><iframe src="tauri://localhost/frame"></iframe><script>
const post = (kind, value) => window.ipc.postMessage(JSON.stringify([kind, value]));
(async () => {
  post('origin', location.origin);
  post('fullscreen', document.fullscreenEnabled);
  post('scripts', [window.mainOnly, window.everywhere]);
  let r = await fetch('tauri://localhost/echo?a=b%20c', {method: 'POST', headers: {'X-A': 'é'.normalize('NFC') === 'é' ? '1' : ''}, body: 'text'});
  post('echo', [r.status, r.headers.get('x-b'), r.headers.get('content-length'), await r.text()]);
  r = await fetch('tauri://localhost/echo', {method: 'POST', body: new Blob(['x'.repeat(300000)])});
  post('blob', (await r.text()).length);
  r = await fetch('tauri://localhost/echo', {method: 'POST', body: new Uint8Array(300000).fill(120)});
  post('bytes', (await r.text()).length);
  r = await fetch('tauri://localhost/thread');
  post('thread', await r.text());
  const abort = new AbortController();
  const late = fetch('tauri://localhost/late', {signal: abort.signal}).then(() => 'answered', e => e.name);
  window.stop1 = () => { abort.abort(); late.then(v => post('late', v)); };
  post('ready', 0);
})().catch(e => post('error', String(e)));
</script>`

// streams is the real system, and writes down what it says about body streams.
var streams = &streamLog{webkit: cocoa{}}

type streamLog struct {
	webkit
	seen []string
}

func (l *streamLog) RequestHTTPBodyStream(request ID) ID {
	stream := l.webkit.RequestHTTPBodyStream(request)
	if stream != 0 {
		l.seen = append(l.seen, "stream "+text(send(ID(send(stream, "class")), "description")))
	}
	return stream
}

func (l *streamLog) StreamHasBytesAvailable(stream ID) bool {
	ok := l.webkit.StreamHasBytesAvailable(stream)
	if len(l.seen) < 40 {
		l.seen = append(l.seen, fmt.Sprintf("available %v, status %d", ok, get[uint](stream, "streamStatus")))
	}
	return ok
}

func (l *streamLog) StreamRead(stream ID, buf []byte) int {
	n := l.webkit.StreamRead(stream, buf)
	if len(l.seen) < 40 {
		l.seen = append(l.seen, fmt.Sprint("read ", n))
	}
	return n
}

func (s *session) serve(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
	answer := func(body, mime string) {
		response := wry.DefaultResponse([]byte(body))
		response.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue(mime))
		response.Headers.Insert(wry.MustParseHeaderName("x-b"), wry.MustHeaderValue("b"))
		responder.Respond(response)
	}
	switch r.URI.Path() {
	case "/":
		answer(page, "text/html")
	case "/frame":
		answer(`<script>parent.postMessage(0, '*'); webkit.messageHandlers.ipc.postMessage(JSON.stringify(['frame', [window.mainOnly, window.everywhere]]))</script>`, "text/html")
	case "/echo":
		query, _ := r.URI.Query()
		a, _ := r.Headers.GetStr("x-a")
		if len(r.Body) > 100 {
			answer(string(r.Body), "text/plain")
		} else {
			answer(fmt.Sprintf("%s %s %s %s", r.Method, query, a.Bytes(), r.Body), "text/plain")
		}
	case "/thread":
		go answer("from another thread", "text/plain")
	default:
		s.requests = append(s.requests, request{id, r, responder})
	}
}

func containerChild(s *session) error {
	var w nativeWindow
	var v *InnerWebView
	var err error
	o := attributes(func(o *options) { o.HTML, o.Incognito = ptr("<p>"), true })
	onMain(func() {
		w = newNativeWindow()
		v, err = New(plainDelegates{}, w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
	})
	if err != nil {
		return err
	}
	onMain(func() { err = v.Close() })
	s.check(err == nil && until(func() bool { return len(webviews) == 0 }), "the web view is deallocated, %v", err)
	onMain(func() {
		content := mac.WindowContentView(w.id)
		_, container := parents[content]
		s.check(container && len(parents) == 1, "the open window still has the container")
		sys.Release(content)
	})
	onMain(w.replaceContent)
	s.check(until(func() bool { return len(parents) == 0 }), "without it, the container is deallocated")
	onMain(func() { s.check(get[bool](w.id, "isVisible"), "while the window is open") })
	onMain(w.close)
	return errors.Join(s.errs...)
}

func webviewChild(s *session) error {
	sys = streams
	var titles []string
	newOptions := func(id string) *options {
		return attributes(func(o *options) {
			o.ID, o.URL, o.Devtools, o.Incognito = &id, ptr("tauri://localhost/"), true, true
			o.UserAgent = ptr("test agent")
			o.BackgroundThrottling, o.BackgroundColor = ptr(wry.BackgroundThrottlingDisabled), &wry.RGBA{R: 10, A: 255}
			o.CustomProtocols["tauri"] = s.serve
			o.IPCHandler = func(r wry.Request[string]) { s.messages <- r.Body }
			o.DocumentTitleChangedHandler = func(title string) { titles = append(titles, title) }
			o.InitializationScripts = []wry.InitializationScript{
				{Script: "window.mainOnly = 1", ForMainFrameOnly: true}, {Script: "window.everywhere = 1"}}
			o.TrafficLightInset = tao.LogicalPosition{X: 20, Y: 20}
		})
	}
	var w nativeWindow
	var v *InnerWebView
	var err error
	create := func(o *options) {
		onMain(func() {
			w = newNativeWindow()
			v, err = New(plainDelegates{}, w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		})
	}
	create(newOptions("main"))
	if err != nil {
		return err
	}

	got := map[string]string{}
	for {
		m := s.wait()
		var message []json.RawMessage
		if json.Unmarshal([]byte(m), &message) != nil || len(message) != 2 {
			s.check(false, "message %q", m)
			break
		}
		got[strings.Trim(string(message[0]), `"`)] = string(message[1])
		if len(got) == 9 || got["error"] != "" {
			break
		}
	}
	for name, want := range map[string]string{
		"origin": `"tauri://localhost"`, "fullscreen": "true", "scripts": "[1,1]", "frame": "[null,1]",
		"echo": `[200,"b","19","POST a=b%20c 1 text"]`, "bytes": "300000", "thread": `"from another thread"`, "ready": "0",
	} {
		s.check(got[name] == want, "%s: %s, want %s", name, got[name], want)
	}

	// The body of a Blob is a stream that wry reads only while bytes are available. What WebKit gives is
	// printed, not judged: there is no upstream run to compare it with.
	fmt.Printf("Blob of 300000 bytes: the answer has %s characters; streams: %q\n", got["blob"], streams.seen)

	// An answer after the page has given the request up, from another thread and from the main one.
	s.check(until(func() bool { return len(s.requests) == 1 }), "the late request arrives")
	onMain(func() { v.pendingScripts.Take(); err = v.Eval("stop1(), 1", nil) })
	s.check(s.wait() == `["late","AbortError"]` && err == nil, "the page gives up, %v", err)
	s.check(until(func() bool { return len(schemeTasks) == 0 }), "WebKit has stopped the task")
	late := wry.DefaultResponse([]byte("late"))
	s.requests[0].r.Respond(late)

	results := make(chan string, 10)
	for _, c := range [][2]string{
		{`({a: [1, "é", null]})`, `{"a":[1,"é",null]}`}, {"undefined", ""}, {"throw 1", ""}, {"new Date()", ""}, {"0/0", ""},
		{"navigator.userAgent", `"test agent"`}, {`"a\u0000b"`, `"a\u0000b"`},
	} {
		onMain(func() { err = v.Eval(c[0], func(s string) { results <- s }) })
		select {
		case r := <-results:
			s.check(r == c[1] && err == nil, "Eval(%s) = %q, want %q", c[0], r, c[1])
		case <-time.After(10 * time.Second):
			s.check(false, "Eval(%s) has no result", c[0])
		}
	}

	onMain(func() { err = v.Eval("document.title = 'second'", nil) })
	s.check(until(func() bool { return slices.Equal(titles, []string{"first", "second"}) }) && err == nil, "titles %q", titles)

	onMain(func() {
		yes, no := true, false
		cookie := wry.Cookie{Name: "n", Value: "v", Domain: ptr("example.com"), Path: ptr("/"), Secure: &yes, HTTPOnly: &yes, SameSite: ptr(wry.SameSiteStrict)}
		err := v.SetCookie(&cookie)
		cookies, err2 := v.CookiesForURL("https://example.com/")
		s.check(err == nil && err2 == nil && len(cookies) == 1 && describeCookie(cookies[0]) == describeCookie(cookie), "cookies %v %v %v", err, err2, cookies)
		err = v.DeleteCookie(&cookie)
		cookies, err2 = v.Cookies()
		s.check(err == nil && err2 == nil && len(cookies) == 0, "deleted %v %v %v", err, err2, cookies)
		cookie.Secure = &no
		err = v.SetCookie(&cookie)
		cookies, _ = v.Cookies()
		s.check(err == nil && len(cookies) == 1 && *cookies[0].Secure, "quirk: an explicit false makes a secure cookie, %v", err)

		url, err := v.URL()
		s.check(url == "tauri://localhost/" && err == nil, "URL %q %v", url, err)
		err = errors.Join(v.Zoom(1.5), v.SetVisible(false), v.SetVisible(true), v.Focus(), v.FocusParent(), v.SetBackgroundColor(wry.RGBA{G: 9, A: 255}),
			v.SetTrafficLightInset(tao.LogicalPosition{X: 30, Y: 30}), v.ClearAllBrowsingData())
		s.check(err == nil, "small methods %v", err)
		button := mac.WindowStandardWindowButton(w.id, nsWindowCloseButton)
		s.check(sys.ViewFrame(button).Origin.X == 30, "the close button is at %v", sys.ViewFrame(button).Origin)
		sys.Release(button)
		back, err := v.CanGoBack()
		forward, err2 := v.CanGoForward()
		s.check(!back && !forward && err == nil && err2 == nil, "history")
		v.OpenDevtools()
	})
	s.check(until(v.IsDevtoolsOpen), "the inspector is open")
	onMain(v.CloseDevtools)
	s.check(until(func() bool { return !v.IsDevtoolsOpen() }), "the inspector is closed")

	// A child beside it, with the configuration of the first. It shares the controller and the scheme.
	var child *InnerWebView
	onMain(func() {
		o := newOptions("child")
		o.WebViewConfiguration = NewOwned(sys.WebViewConfiguration(v.webview))
		o.URL = ptr("tauri://localhost/late")
		o.Bounds = &wry.Rect{Position: tao.LogicalPosition{X: 10, Y: 20}, Size: wry.LogicalSize{Width: 200, Height: 100}}
		content := mac.WindowContentView(w.id)
		child, err = NewAsChild(plainDelegates{}, nativeWindow{w.id, content}, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
		sys.Release(content)
	})
	if err != nil {
		return err
	}
	onMain(func() {
		bounds, err := child.Bounds()
		s.check(err == nil && bounds == wry.Rect{Position: tao.LogicalPosition{X: 10, Y: 20}, Size: wry.LogicalSize{Width: 200, Height: 100}}, "bounds %v %v", bounds, err)
		s.check(child.manager == v.manager && child.ipcHandlerDelegate == 0, "the child shares the controller")
	})
	s.check(until(func() bool { return len(s.requests) == 2 }) && s.requests[1].id == "main", "the opener serves the child")

	// Close both while a request runs, and answer after that.
	onMain(func() { err = errors.Join(child.Close(), v.Close()) })
	s.check(err == nil && len(schemeTasks) == 0, "closed with a running request, %v", err)
	s.requests[1].r.Respond(late)
	onMain(w.close)

	// Close from inside the callbacks of the page.
	for _, inside := range []string{"message", "title", "scheme"} {
		closed := false
		shut := func(where string) {
			if where == inside && !closed {
				closed = true
				_ = v.Close()
				w.close()
			}
		}
		o := newOptions(inside)
		o.IPCHandler = func(wry.Request[string]) { shut("message") }
		o.DocumentTitleChangedHandler = func(string) { shut("title") }
		o.CustomProtocols["tauri"] = func(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			shut("scheme")
			s.serve(id, r, responder)
		}
		create(o)
		if err != nil {
			return err
		}
		s.check(until(func() bool { return closed }), "closed inside %s", inside)
	}

	left := ""
	gone := until(func() bool {
		left = fmt.Sprintf("web views %d, containers %d, message delegates %d, observers %d, scheme handlers %d, tasks %d, controllers %d, ids %d",
			len(webviews), len(parents), len(messageDelegates), len(titleObservers), len(schemeHandlers), len(schemeTasks), len(controllerRefCount), len(webviewStates))
		return !strings.ContainsAny(left, "123456789")
	})
	s.check(gone, "left over: %s", left)
	version, err := Backend{}.WebViewVersion()
	major, minor, patch := operatingSystemVersion()
	fmt.Printf("WebKit %s on macOS %d.%d.%d, %v\n", version, major, minor, patch, err)
	return errors.Join(s.errs...)
}
