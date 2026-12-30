//go:build darwin && !ios

package wkwebview

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	porthttp "github.com/choism4/gouri/internal/port/http"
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
		v, err = New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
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
			v, err = New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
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
	onMain(func() { v.pendingScripts.take(); err = v.Eval("stop1(), 1", nil) })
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
		child, err = NewAsChild(nativeWindow{w.id, content}, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes)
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

	if err := s.delegates(); err != nil {
		return err
	}

	left := ""
	gone := until(func() bool {
		left = fmt.Sprintf("navigation %d, download %d, ui %d, popup windows %d, web views %d, containers %d, message delegates %d, observers %d, scheme handlers %d, tasks %d, controllers %d, ids %d",
			len(navigationDelegates), len(downloadDelegates), len(uiDelegates), len(windowDelegates), len(webviews), len(parents), len(messageDelegates), len(titleObservers), len(schemeHandlers), len(schemeTasks), len(controllerRefCount), len(webviewStates))
		return !strings.ContainsAny(left, "123456789")
	})
	s.check(gone, "left over: %s", left)
	version, err := Backend{}.WebViewVersion()
	major, minor, patch := operatingSystemVersion()
	fmt.Printf("WebKit %s on macOS %d.%d.%d, %v\n", version, major, minor, patch, err)
	return errors.Join(s.errs...)
}

// delegates takes navigation, page loads, waiting scripts, downloads, new windows and a dead web content
// process through the real WebKit.
func (s *session) delegates() error {
	home, err := os.MkdirTemp("", "")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	os.Setenv("HOME", home)
	if err := errors.Join(os.Mkdir(home+"/Downloads", 0o700), os.WriteFile(home+"/Downloads/file.tar.gz", nil, 0o600)); err != nil {
		return err
	}

	// What the page of an address says, and whether it is an attachment. Both servers below give the same.
	serve := func(path string) (page, disposition string) {
		if strings.HasPrefix(path, "/attachment") {
			disposition = "attachment; filename=file.tar.gz"
		}
		return "<title>t</title>" + path, disposition
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, disposition := serve(r.URL.Path)
		w.Header().Set("Content-Type", "text/html")
		if disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
		fmt.Fprint(w, page)
	}))
	defer server.Close()

	events := make(chan string, 100)
	next := func(want string) {
		select {
		case got := <-events:
			s.check(got == want, "event %q, want %q", got, want)
		case <-time.After(20 * time.Second):
			s.check(false, "no event %q", want)
		}
	}
	var w nativeWindow
	var v, own *InnerWebView
	var popupCalls *[]string
	var answer func(wry.NewWindowFeatures) wry.NewWindowResponse
	allowDownload := true
	o := attributes(func(o *options) {
		o.ID, o.URL, o.Incognito = ptr("delegates"), ptr("tauri://localhost/a"), true
		o.Extension.WebKitViewHandlers = true
		o.IPCHandler = func(r wry.Request[string]) { events <- "opener " + r.Body }
		o.CustomProtocols["tauri"] = func(_ string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			page, disposition := serve(r.URI.Path())
			response := wry.DefaultResponse([]byte(page))
			response.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue("text/html"))
			if disposition != "" {
				response.Headers.Insert(wry.MustParseHeaderName("content-disposition"), wry.MustHeaderValue(disposition))
			}
			responder.Respond(response)
		}
		o.NavigationHandler = func(url string) bool { events <- "navigate " + url; return !strings.HasSuffix(url, "/no") }
		o.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
			events <- fmt.Sprintf("load %v %s", e == wry.PageLoadFinished, url)
		}
		o.DownloadStartedHandler = func(url string, path *string) bool {
			events <- "download " + url + " " + strings.TrimPrefix(*path, home)
			return allowDownload
		}
		o.DownloadCompletedHandler = func(url string, path *string, ok bool) {
			events <- fmt.Sprint("downloaded ", url, " ", path == nil, " ", ok)
		}
		o.NewWindowReqHandler = func(url string, f wry.NewWindowFeatures) wry.NewWindowResponse {
			if popupCalls != nil {
				*popupCalls = append(*popupCalls, url)
			} else {
				events <- fmt.Sprintf("window %s %v", url, f.Size)
			}
			return answer(f)
		}
		o.OnWebContentProcessTerminateHandler = func() { events <- "terminated" }
	})
	onMain(func() {
		w = newNativeWindow()
		if v, err = New(w, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes); err == nil {
			err = v.Eval("window.early = document.title === undefined ? 0 : 1", nil) // waits for the page
		}
	})
	if err != nil {
		return err
	}
	shows := func(url string) {
		next("navigate " + url)
		next("load false " + url)
		next("load true " + url)
	}
	load := func(url string) {
		onMain(func() { err = v.LoadURL(url) })
		s.check(err == nil, "load %s, %v", url, err)
	}
	shows("tauri://localhost/a")
	eval := func(js, want string) {
		result := make(chan string, 1)
		onMain(func() { err = v.Eval(js, func(s string) { result <- s }) })
		select {
		case got := <-result:
			s.check(got == want && err == nil, "Eval(%s) = %q, want %q, %v", js, got, want, err)
		case <-time.After(10 * time.Second):
			s.check(false, "Eval(%s) has no result", js)
		}
	}
	eval("window.early", "1")

	load("tauri://localhost/no")
	next("navigate tauri://localhost/no")
	// The result is what NSJSONSerialization writes, as in wry (mod.rs, evaluate_script). It escapes the slash.
	const pathnameA = `"\/a"`
	eval("location.pathname", pathnameA)

	// An attachment is saved and the page stays.
	load(server.URL + "/attachment")
	next("navigate " + server.URL + "/attachment")
	next("download " + server.URL + "/attachment /Downloads/file (1).tar.gz")
	next("downloaded " + server.URL + "/attachment true true")
	data, err := os.ReadFile(home + "/Downloads/file (1).tar.gz")
	s.check(strings.HasSuffix(string(data), "/attachment"), "the file has %q, %v", data, err)
	eval("location.pathname", pathnameA)

	// Upstream quirk: from a custom scheme it is shown. is_attachment of wry (navigation.rs) asks for an
	// NSHTTPURLResponse, and WebKit has a plain NSURLResponse for every scheme but http and https, whatever the
	// handler gave it. WebKit runs no script in that page.
	load("tauri://localhost/attachment")
	shows("tauri://localhost/attachment")
	eval("1", "")
	load("tauri://localhost/a")
	shows("tauri://localhost/a")

	// A link that asks for a download is not a navigation. Its request does not go to the handler of a custom
	// scheme: WebKit has no such address, and the download fails before it has a file.
	const link = "{ const a = document.createElement('a'); a.href = '/attachment2'; a.download = ''; document.body.append(a); a.click(); 1 }"
	eval(link, "1")
	next("downloaded tauri://localhost/attachment2 true false")

	// Over HTTP it has one, and the application refuses it.
	load(server.URL + "/page")
	shows(server.URL + "/page")
	allowDownload = false
	eval(link, "1")
	next("download " + server.URL + "/attachment2 /Downloads/file (2).tar.gz")
	next("downloaded " + server.URL + "/attachment2 true false")
	load("tauri://localhost/a")
	shows("tauri://localhost/a")

	// New windows: refused, made here, and made by the application.
	inOpener := func(js string) { onMain(func() { _ = v.Eval(js, nil) }) }
	answer = func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseDeny{} }
	inOpener("window.p = window.open('/b', '', 'width=300,height=200'); 1")
	next("window tauri://localhost/b &{300 200}")
	eval("window.p === null", "true")

	answer = func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }
	inOpener("window.p = window.open('/c', '', 'width=300,height=200'); 1")
	next("window tauri://localhost/c &{300 200}")
	eval("window.p !== null", "true")
	popup := func() (id ID) {
		onMain(func() {
			for d := range uiDelegates {
				for _, n := range uiDelegates[d].newWindows.all {
					id = n.nsWindow
				}
			}
		})
		return id
	}
	id := popup()
	s.check(id != 0, "there is a window")
	if id != 0 {
		onMain(func() {
			size := get[NSRect](id, "frame").Size
			s.check(get[bool](id, "isVisible") && size.Width == 300 && size.Height > 200, "it is visible, %v", size)
		})
		s.check(until(func() bool { return len(windowDelegates) == 1 }), "it has a delegate")
		onMain(func() { send(id, "performClose:", objcID(0)) })
		s.check(until(func() bool { return len(windowDelegates) == 0 }) && popup() == 0, "closing it frees its delegate")
	}

	// Test the native window independently of WindowProxy.closed. WebKit can
	// discard the page while its NSWindow is still on screen.
	for _, tc := range []struct{ open, close string }{
		{"window.open()", "p.close(); p.close()"},
		{"window.open('')", "p.document.querySelector('button').click()"},
		{"window.open('about:blank')", "p.close()"},
		{"window.open('about:blank')", "p.document.querySelector('button').click()"},
		{"window.open()", "title bar"},
		{"window.open()", "deny"},
	} {
		name := tc.open + " / " + tc.close
		var calls []string
		onMain(func() {
			popupCalls = &calls
			answer = func(wry.NewWindowFeatures) wry.NewWindowResponse {
				if tc.close == "deny" {
					return wry.NewWindowResponseDeny{}
				}
				return wry.NewWindowResponseAllow{}
			}
		})
		eval("window.p = "+tc.open+"; p === null", fmt.Sprint(tc.close == "deny"))
		onMain(func() {
			popupCalls = nil
			s.check(len(calls) == 1 && (calls[0] == "" || calls[0] == "about:blank"), "%s handler %q", name, calls)
		})
		id := popup()
		s.check((id == 0) == (tc.close == "deny"), "%s native window %v", name, id != 0)
		if id == 0 {
			continue
		}
		eval(`p.document.write("<button onclick='window.close()'>written</button>"); p.document.close(); p.document.body.textContent`, `"written"`)
		onMain(func() {
			sys.Retain(id)
			s.check(get[bool](id, "isVisible"), "%s visible", name)
		})
		if tc.close == "title bar" {
			onMain(func() { send(id, "performClose:", objcID(0)) })
		} else {
			inOpener(tc.close + "; 1")
		}
		s.check(until(func() bool { return !get[bool](id, "isVisible") && len(windowDelegates) == 0 }) && popup() == 0, "%s native close and delegate release", name)
		onMain(func() {
			if get[bool](id, "isVisible") {
				send(id, "performClose:", objcID(0))
			}
			sys.Release(id)
		})
	}

	// What WebKit would raise an exception for: the application answers with something that is no web view.
	answer = func(f wry.NewWindowFeatures) wry.NewWindowResponse {
		return wry.NewWindowResponseCreate{WebView: f.Opener.TargetConfiguration.(Owned).Clone()}
	}
	inOpener("window.p = window.open('/configuration'); 1")
	next("window tauri://localhost/configuration <nil>")
	eval("window.p === null", "true")

	other := newOwnWindow()
	answer = func(f wry.NewWindowFeatures) wry.NewWindowResponse {
		o := attributes(func(o *options) {
			o.ID, o.WebViewConfiguration = ptr("own"), f.Opener.TargetConfiguration.(Owned).Clone()
			o.Extension.WebKitViewHandlers = true
			o.CustomProtocols["tauri"] = func(id string, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
				page := `<script>window.ipc.postMessage("ready")</script>`
				resp := wry.DefaultResponse([]byte(page))
				resp.Headers.Insert(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue("text/html"))
				if r.URI.Path() == "/d" {
					events <- "served by " + id
				}
				responder.Respond(resp)
			}
			o.IPCHandler = func(r wry.Request[string]) {
				sender, _ := porthttp.GetExtension[wry.RequestSender](r.Extensions)
				events <- fmt.Sprintf("own %s %t %t %s", r.Body, sender.ThisWebView, sender.MainFrame, sender.URL)
			}
		})
		if own, err = New(other, &o.WebViewAttributes, &o.PlatformSpecificWebViewAttributes); err != nil {
			return wry.NewWindowResponseDeny{}
		}
		return wry.NewWindowResponseCreate{WebView: own.RawWebView()}
	}
	inOpener("window.p = window.open('/d'); 1")
	next("window tauri://localhost/d <nil>") // comes before the answer
	s.check(until(func() bool { return own != nil || err != nil }) && err == nil, "the application makes the window, %v", err)
	if own != nil {
		next("served by own")
		next("own ready true true tauri://localhost/d")
		s.check(until(func() bool { url, _ := own.URL(); return url == "tauri://localhost/d" }), "it shows the page")
		inOpener("p.close(); 1")
		eval("p.closed", "true")
		onMain(func() {
			s.check(get[bool](other.id, "isVisible"), "the application still owns its window")
			err = own.Close()
			other.close()
		})
		s.check(err == nil, "it closes, %v", err)
	}

	// A window that is open when its opener is closed stays.
	answer = func(wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseAllow{} }
	inOpener("window.open('/e'); 1")
	next("window tauri://localhost/e <nil>")
	s.check(until(func() bool { return len(windowDelegates) == 1 }), "another window")
	id = popup()

	onMain(func() { send(v.webview, "_killWebContentProcess") })
	next("terminated")

	onMain(func() { err = v.Close(); w.close() })
	s.check(err == nil, "closed, %v", err)
	s.check(until(func() bool { return len(uiDelegates) == 0 }), "the opener is gone")
	if id != 0 {
		onMain(func() {
			s.check(get[bool](id, "isVisible"), "its window is still there")
			send(id, "performClose:", objcID(0))
		})
	}
	return nil
}

func newOwnWindow() (w nativeWindow) {
	onMain(func() { w = newNativeWindow() })
	return w
}
