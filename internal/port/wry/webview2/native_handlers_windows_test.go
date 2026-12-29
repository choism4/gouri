// Copyright 2020-2023 Tauri Programme within The Commons Conservancy
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT

//go:build windows

package webview2

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/internal/guitest"
	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/sys/win32"
	"github.com/choism4/gouri/internal/port/wry"
)

// page is a scene with the translated handlers and a page from a custom protocol, that
// reports with window.ipc.
type page struct {
	*nativeScene
	messages []wry.Request[string]
	requests map[string]wry.Request[[]byte]
	html     string
	// other answers what is not the page.
	other func(path string, r *wry.RequestAsyncResponder)
}

func newPage(t *testing.T, html string) *page {
	s := &page{nativeScene: newNativeScene(t), html: html, requests: map[string]wry.Request[[]byte]{}}
	s.host.Handlers = nil
	s.attributes.HTML, s.attributes.URL = nil, ptr("app://localhost/")
	s.attributes.IPCHandler = func(r wry.Request[string]) { s.messages = append(s.messages, r) }
	s.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": s.serve}
	return s
}

func (s *page) serve(_ wry.WebViewID, request wry.Request[[]byte], r *wry.RequestAsyncResponder) {
	path := request.URI.Path()
	s.requests[path] = request
	switch {
	case path == "/":
		r.Respond(response(200, s.html, "Content-Type", "text/html"))
	case s.other != nil:
		s.other(path, r)
	default:
		r.Respond(response(404, ""))
	}
}

// until pumps messages until it is so.
func (s *nativeScene) until(what string, done func() bool) {
	s.t.Helper()
	for end := time.Now().Add(30 * time.Second); !done(); s.pump(5 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("waited too long for %s, in front is %s", what, guitest.ForegroundWindow())
		}
	}
}

func (s *page) message(n int) string {
	s.t.Helper()
	s.until(fmt.Sprintf("message %d", n), func() bool { return len(s.messages) > n })
	return s.messages[n].Body
}

func (s *nativeScene) eval(w InnerWebView, js string) (result string) {
	s.t.Helper()
	done := false
	if err := w.Eval(js, func(r string) { result, done = r, true }); err != nil {
		s.t.Fatal(err)
	}
	s.until("the result of "+js, func() bool { return done })
	return result
}

// finish closes the web view and looks for what is left.
func (s *nativeScene) finish(all ...InnerWebView) {
	s.t.Helper()
	for _, w := range all {
		_ = w.Close()
	}
	s.checkTables()
	equal(s.t, "drop targets that reach the application", liveDropTargets(), 0)
}

// liveDropTargets counts the targets that still reach the application. OLE can keep others, see
// doc.go.
func liveDropTargets() (n int) {
	for _, object := range dropTargetObjects {
		if object.target.(*dragDropTarget).listener.handler != nil {
			n++
		}
	}
	return n
}

func TestNativePageEvents(t *testing.T) {
	guitest.Require(t)
	s := newPage(t, `<title>first</title><script>
		document.title = 'second';
		window.ipc.postMessage(JSON.stringify([window.order, Object.isFrozen(window.ipc), location.href]));
	</script>`)
	var events []string
	a := &s.attributes
	a.InitializationScripts = []wry.InitializationScript{{Script: "window.order = [typeof window.ipc]"}, {Script: "window.order.push(2)"}}
	a.DocumentTitleChangedHandler = func(title string) { events = append(events, "title "+title) }
	a.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { events = append(events, fmt.Sprint("load ", e, " ", url)) }
	a.NavigationHandler = func(url string) bool {
		events = append(events, "navigation "+url)
		return !strings.HasSuffix(url, "/refused")
	}
	w := s.mustOpen(true)
	equal(t, "message", s.message(0), `[["object",2],true,"http://app.localhost/"]`)
	equal(t, "address of the message", s.messages[0].URI.String(), "http://app.localhost/")
	finished := fmt.Sprint("load ", wry.PageLoadFinished, " http://app.localhost/")
	s.until("the end of loading", func() bool { return slices.Contains(events, finished) })
	s.until("the title", func() bool { return slices.Contains(events, "title second") })
	equal(t, "navigation", events[0], "navigation http://app.localhost/")
	started := fmt.Sprint("load ", wry.PageLoadStarted, " http://app.localhost/")
	equal(t, "started", slices.Index(events, started) > 0 && slices.Index(events, started) < slices.Index(events, finished), true)
	url, err := w.URL()
	equal(t, "address", url, "http://app.localhost/")
	equal(t, "error", err, nil)

	_ = s.eval(w, "location.href = '/refused'; 1")
	s.until("the refused address", func() bool { return slices.Contains(events, "navigation http://app.localhost/refused") })
	s.pump(200 * time.Millisecond)
	url, _ = w.URL()
	equal(t, "address", url, "http://app.localhost/")
	_, asked := s.requests["/refused"]
	equal(t, "the protocol was asked for it", asked, true)
	equal(t, "the last event", events[len(events)-1], finished)
	t.Log(events)
	s.finish(w)
}

func TestNativeEval(t *testing.T) {
	guitest.Require(t)
	s := newPage(t, `<script>window.ipc.postMessage('x')</script>`)
	w := s.mustOpen(true)
	s.message(0)
	for js, want := range map[string]string{
		`({a: [1, "é😀"]})`: `{"a":[1,"é😀"]}`, "undefined": "null", "throw new Error('x')": "", "1 +": "",
	} {
		equal(t, js, s.eval(w, js), want)
	}
	// An answer that comes after the end.
	called := 0
	_ = w.Eval("1", func(string) { called++ })
	_ = w.Close()
	s.pump(200 * time.Millisecond)
	t.Logf("calls after Close: %d", called)
	s.finish(w)
}

// The answer comes from another thread, twice, never, and after the end.
func TestNativeProtocol(t *testing.T) {
	guitest.Require(t)
	s := newPage(t, `<script>(async () => {
		const get = async (path, init) => {
			const r = await fetch(path, init);
			const body = new Uint8Array(await r.arrayBuffer());
			return [r.status, r.statusText, r.headers.get('x-answer'), body.length, body[0], body[body.length-1]];
		};
		const body = new Uint8Array(3000).fill(200); body[2999] = 7;
		window.ipc.postMessage(JSON.stringify([
			await get('/thread?q=%20a', {method: 'POST', headers: {'X-Test': 'a b'}, body}),
			await get('/twice'), await get('/none'), await get('/broken'),
		]));
		fetch('/never1'); fetch('/never2');
	})()</script>`)
	var held []*wry.RequestAsyncResponder
	s.other = func(path string, r *wry.RequestAsyncResponder) {
		switch path {
		case "/thread":
			go r.Respond(response(201, strings.Repeat("\x00\xff", 5000), "X-Answer", "one", "X-Answer", "two"))
		case "/twice":
			go func() {
				r.Respond(response(200, "a"))
				r.Respond(response(200, "b"))
			}()
		case "/none":
			r.Respond(response(204, ""))
		case "/broken":
			r.Respond(response(599, "a"))
		case "/never1", "/never2":
			held = append(held, r)
		default: // favicon.ico
			r.Respond(response(404, ""))
		}
	}
	w := s.mustOpen(true)
	equal(t, "answers", s.message(0), `[[201,"Created","one, two",10000,0,255],[200,"OK",null,1,97,97],[204,"No Content",null,0,null,null],[599,"OK",null,1,97,97]]`)
	request := s.requests["/thread"]
	equal(t, "address", request.URI.String(), "app://localhost/thread?q=%20a")
	equal(t, "method", request.Method.String(), "POST")
	header, _ := request.Headers.Get(porthttp.MustParseHeaderName("x-test"))
	equal(t, "header", string(header.Bytes()), "a b")
	equal(t, "body", len(request.Body) == 3000 && request.Body[0] == 200 && request.Body[2999] == 7, true)
	t.Logf("headers:\n%s", headersText(request.Headers))

	s.until("the requests that nobody answers", func() bool { return len(held) == 2 })
	d := dispatcherOf(s.sys, w.HWND())
	equal(t, "open requests", len(d.requests), 2)
	_ = w.Close()
	equal(t, "open requests", len(d.requests), 0)
	held[0].Respond(response(200, "late"))
	done := make(chan struct{})
	go func() { held[1].Respond(response(200, "late")); close(done) }()
	<-done
	s.pump(50 * time.Millisecond)
	s.finish(w)
}

// What WebView2 says about a message of a frame. See "Who sent it" in doc.go.
func TestNativeMessageSources(t *testing.T) {
	guitest.Require(t)
	const frame = `<script>window.ipc.postMessage(NAME + typeof window.ipc)</script>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, strings.ReplaceAll(frame, "NAME", "'other origin '"))
	}))
	defer server.Close()
	s := newPage(t, `<body><script>window.ipc.postMessage('top')
		for (const [k, v] of [['src', '/frame'], ['src', '`+server.URL+`/x'], ['srcdoc', `+"`"+
		strings.ReplaceAll(strings.ReplaceAll(frame, "NAME", "'srcdoc '"), "</script>", `<\/script>`)+"`"+`]]) {
			const f = document.createElement('iframe'); f[k] = v; document.body.append(f);
		}
	</script>`)
	s.other = func(_ string, r *wry.RequestAsyncResponder) {
		r.Respond(response(200, strings.ReplaceAll(frame, "NAME", "'same origin '"), "Content-Type", "text/html"))
	}
	w := s.mustOpen(true)
	s.message(0)
	// Wry 0.57.4 uses the event's Source, not the last navigation or
	// location.href. Read the same event independently. Different WebView2
	// builds have reported the document path or the pushed path here.
	var source string
	web := w.WebView()
	err := web.Get().AddWebMessageReceived(func(args WebMessageReceivedEventArgs) error {
		body, err := args.TryGetWebMessageAsString()
		if err == nil && body == "pushed" {
			source, err = args.Source()
		}
		return err
	})
	web.Release()
	if err != nil {
		t.Fatal(err)
	}
	s.eval(w, `history.pushState(null, '', '/pushed#x'); window.ipc.postMessage('pushed');`)
	s.message(1)
	s.pump(3 * time.Second)
	var got []string
	for _, m := range s.messages {
		got = append(got, m.Body+" from "+m.URI.String())
	}
	path, _, _ := strings.Cut(source, "#")
	if path != "http://app.localhost/" && path != "http://app.localhost/pushed" {
		t.Errorf("unexpected native post-pushState Source %q", source)
	}
	t.Logf("native post-pushState Source %q", source)
	equal(t, "messages", got, []string{"top from http://app.localhost/", "pushed from " + path})
	sender, ok := porthttp.GetExtension[wry.RequestSender](s.messages[1].Extensions)
	if !ok || !sender.ThisWebView || !sender.MainFrame || sender.URL != source {
		t.Errorf("pushed sender %+v, want native source %q", sender, source)
	}
	if _, ok := s.requests["/frame"]; !ok {
		t.Error("no frame")
	}
	s.finish(w)
}

// TestNativeWebMessageSenderProof proves on real WebView2 that
// ICoreWebView2.add_WebMessageReceived delivers only top-level document
// messages (same-origin and cross-origin iframe messages via their own
// window.chrome.webview or window.ipc do not reach it, and cross-origin access
// to window.parent.chrome.webview is blocked by the browser). It also records
// whether a same-origin iframe calling window.parent.chrome.webview reports the
// parent URL as get_Source, and verifies PageLoadStarted fires on reload and
// cross-origin navigation.
func TestNativeWebMessageSenderProof(t *testing.T) {
	guitest.Require(t)
	sameFrame := `<script>
		try { window.chrome.webview.postMessage('same-own'); } catch (e) {}
		try { window.ipc.postMessage('same-ipc'); } catch (e) {}
		try { window.parent.chrome.webview.postMessage('same-parent'); } catch (e) {}
		try { window.parent.ipc.postMessage('same-parent-ipc'); } catch (e) {}
	</script>`
	crossFrame := `<script>
		try { window.chrome.webview.postMessage('cross-own'); } catch (e) {}
		try { window.ipc.postMessage('cross-ipc'); } catch (e) {}
		let blocked = false;
		try { window.parent.chrome.webview.postMessage('cross-parent'); } catch (e) { blocked = true; }
		try { window.parent.ipc.postMessage('cross-parent-ipc'); } catch (e) { blocked = true; }
		window.chrome.webview.postMessage('cross-done:' + blocked);
	</script>`
	var crossURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/top2" {
			_, _ = io.WriteString(w, `<script>window.chrome.webview.postMessage('top2')</script>`)
			return
		}
		_, _ = io.WriteString(w, crossFrame)
	}))
	defer server.Close()
	crossURL = server.URL

	s := newPage(t, `<body><script>
		window.chrome.webview.postMessage('top-webview');
		for (const src of ['/frame', '`+crossURL+`/x']) {
			const f = document.createElement('iframe');
			f.src = src;
			document.body.append(f);
		}
	</script></body>`)
	s.other = func(_ string, r *wry.RequestAsyncResponder) {
		r.Respond(response(200, sameFrame, "Content-Type", "text/html"))
	}
	var loads []string
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, u string) {
		if e == wry.PageLoadStarted {
			loads = append(loads, u)
		}
	}
	w := s.mustOpen(true)
	s.message(0)
	s.pump(3 * time.Second)

	var topMsgs []string
	for _, m := range s.messages {
		sender, ok := porthttp.GetExtension[wry.RequestSender](m.Extensions)
		if !ok || !sender.ThisWebView || !sender.MainFrame || sender.URL != m.URI.String() {
			t.Errorf("message %q missing valid RequestSender: ok=%v sender=%+v uri=%s", m.Body, ok, sender, m.URI.String())
		}
		if strings.HasPrefix(m.Body, "cross-") {
			t.Errorf("cross-origin iframe message reached ICoreWebView2.add_WebMessageReceived: %q from %s", m.Body, m.URI.String())
		}
		if m.Body == "same-own" || m.Body == "same-ipc" {
			t.Errorf("same-origin iframe own-window message reached ICoreWebView2.add_WebMessageReceived: %q from %s", m.Body, m.URI.String())
		}
		if (m.Body == "same-parent" || m.Body == "same-parent-ipc") && m.URI.String() != "http://app.localhost/" {
			t.Errorf("same-origin parent message had unexpected Source: %q from %s", m.Body, m.URI.String())
		}
		topMsgs = append(topMsgs, m.Body+" from "+m.URI.String())
	}
	t.Logf("initial messages: %v", topMsgs)
	if !strings.Contains(strings.Join(topMsgs, ","), "top-webview from http://app.localhost/") {
		t.Errorf("missing top-webview message: %v", topMsgs)
	}
	if _, ok := s.requests["/frame"]; !ok {
		t.Error("same-origin /frame was never requested")
	}

	// Verify reload emits PageLoadStarted and preserves Source.
	beforeReload := len(loads)
	beforeMsgs := len(s.messages)
	if err := w.Reload(); err != nil {
		t.Fatalf("reload: %v", err)
	}
	s.message(beforeMsgs)
	s.pump(2 * time.Second)
	if len(loads) <= beforeReload {
		t.Errorf("reload did not emit PageLoadStarted; loads=%v", loads)
	}

	// Verify cross-origin top-level navigation emits PageLoadStarted and updates get_Source.
	beforeNav := len(loads)
	beforeMsgs = len(s.messages)
	if err := w.LoadURL(crossURL + "/top2"); err != nil {
		t.Fatalf("navigate to cross origin: %v", err)
	}
	s.message(beforeMsgs)
	s.pump(2 * time.Second)
	var sawTop2 bool
	for _, m := range s.messages[beforeMsgs:] {
		if m.Body == "top2" {
			sawTop2 = true
			if m.URI.String() != crossURL+"/top2" {
				t.Errorf("top2 Source = %q, want %q", m.URI.String(), crossURL+"/top2")
			}
			sender, ok := porthttp.GetExtension[wry.RequestSender](m.Extensions)
			if !ok || !sender.ThisWebView || !sender.MainFrame || sender.URL != crossURL+"/top2" {
				t.Errorf("top2 RequestSender: ok=%v sender=%+v", ok, sender)
			}
		}
	}
	if !sawTop2 {
		t.Errorf("did not receive top2 message after navigation; messages=%v", s.messages[beforeMsgs:])
	}
	if len(loads) <= beforeNav || !strings.HasPrefix(loads[len(loads)-1], crossURL+"/top2") {
		t.Errorf("navigation did not emit PageLoadStarted for %s/top2; loads=%v", crossURL, loads)
	}
	t.Logf("PageLoadStarted events: %v", loads)
	s.finish(w)
}

func TestNativePermission(t *testing.T) {
	guitest.Require(t)
	for _, answer := range []wry.PermissionResponse{wry.PermissionResponseDeny, wry.PermissionResponseAllow} {
		s := newPage(t, `<script>
			Notification.requestPermission().then(r => window.ipc.postMessage(r));
		</script>`)
		s.attributes.Context = wry.NewWebContext(ptr(s.dataDirectory()))
		s.attributes.Clipboard = true
		var kinds []wry.PermissionKind
		s.attributes.PermissionHandler = func(kind wry.PermissionKind) wry.PermissionResponse {
			kinds = append(kinds, kind)
			return answer
		}
		w := s.mustOpen(true)
		want := "denied"
		if answer == wry.PermissionResponseAllow {
			want = "granted"
		}
		equal(t, "answer", s.message(0), want)
		equal(t, "kinds", kinds, []wry.PermissionKind{wry.PermissionKindNotifications})
		s.finish(w)
	}
}

// The handler makes the new web view while the page waits, with the environment of the
// opener, and the page gets its window.
func TestNativeNewWindow(t *testing.T) {
	guitest.Require(t)
	s := newPage(t, `<script>
		const w = window.open('http://app.localhost/popup', '', 'left=20,top=30,width=240,height=180');
		window.ipc.postMessage(String(w !== null && !w.closed));
		window.onmessage = e => { window.ipc.postMessage('from the popup: ' + e.data); };
	</script>`)
	var popup InnerWebView
	var features wry.NewWindowFeatures
	var address string
	var story []string // of the popup
	s.attributes.NewWindowReqHandler = func(url string, f wry.NewWindowFeatures) wry.NewWindowResponse {
		address, features = url, f
		next := *s
		next.nativeScene = &nativeScene{t: t, host: Host{Sys: s.sys}, parent: s.addWindow(300, 200),
			attributes: wry.DefaultWebViewAttributes(), platform: wry.DefaultPlatformSpecificWebViewAttributes()}
		next.platform.Environment = Retain(f.Opener.Environment.(Environment))
		next.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": s.serve}
		next.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) { story = append(story, fmt.Sprint(e, " ", url)) }
		next.attributes.Extension.PageLoadFailed = func(f wry.PageLoadFailure) { story = append(story, fmt.Sprint(f)) }
		w, err := next.open(true)
		if err != nil {
			t.Error(err)
			return wry.NewWindowResponseDeny{}
		}
		popup = w
		return wry.NewWindowResponseCreate{WebView: w.WebView()}
	}
	s.other = func(_ string, r *wry.RequestAsyncResponder) {
		r.Respond(response(200, `<script>opener.postMessage(location.href, '*'); setTimeout(() => window.close(), 300)</script>`, "Content-Type", "text/html"))
	}
	w := s.mustOpen(true)
	equal(t, "window.open", s.message(0), "true")
	for end := time.Now().Add(30 * time.Second); len(s.messages) <= 1; s.pump(5 * time.Millisecond) {
		if time.Now().After(end) {
			paths := make([]string, 0, len(s.requests))
			for p := range s.requests {
				paths = append(paths, p)
			}
			slices.Sort(paths)
			t.Fatalf("waited too long for message 1 (requests: %v, address: %q, popup: %v %q), in front is %s", paths, address, popup.HWND() != 0, story, guitest.ForegroundWindow())
		}
	}
	equal(t, "message", s.messages[1].Body, "from the popup: http://app.localhost/popup")
	equal(t, "address", address, "http://app.localhost/popup")
	if features.Size == nil || features.Position == nil {
		t.Errorf("features %+v", features)
	} else {
		equal(t, "size", *features.Size, wry.LogicalSize{Width: 240, Height: 180})
	}
	// window.close() in the page ends the container.
	s.until("the end of the popup", func() bool { return !win32.IsValidWindow(popup.HWND()) })
	equal(t, "a web view without a window", popup.SetVisible(true), ErrWebViewClosed)
	equal(t, "the opener", s.eval(w, "1+1"), "2")
	s.finish(popup, w)
}

func TestNativeNewWindowRefused(t *testing.T) {
	guitest.Require(t)
	for _, handler := range []func(string, wry.NewWindowFeatures) wry.NewWindowResponse{
		nil, func(string, wry.NewWindowFeatures) wry.NewWindowResponse { return wry.NewWindowResponseDeny{} },
	} {
		s := newPage(t, `<script>window.ipc.postMessage(String(window.open('/popup') === null))</script>`)
		s.attributes.NewWindowReqHandler = handler
		w := s.mustOpen(true)
		equal(t, "refused", s.message(0), "true")
		s.finish(w)
	}
}

func TestNativeDownload(t *testing.T) {
	guitest.Require(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="a.bin"`)
		_, _ = io.WriteString(w, "content")
	}))
	defer server.Close()
	target := filepath.Join(t.TempDir(), "saved.bin")
	for _, allow := range []bool{true, false} {
		s := newPage(t, `<script>window.ipc.postMessage('x')</script>`)
		var started, proposed, done string
		s.attributes.DownloadStartedHandler = func(url string, path *string) bool {
			started, proposed = url, *path
			*path = `\\?\` + target
			return allow
		}
		s.attributes.DownloadCompletedHandler = func(url string, path *string, success bool) {
			done = fmt.Sprint(url, " ", path != nil && *path == target, " ", success)
		}
		w := s.mustOpen(true)
		s.message(0)
		equal(t, "error", w.LoadURL(server.URL+"/f"), nil)
		s.until("the download", func() bool { return started != "" })
		equal(t, "address", started, server.URL+"/f")
		equal(t, "name", strings.HasPrefix(filepath.Base(proposed), "a"), true)
		if allow {
			s.until("the end of the download", func() bool { return done != "" })
			equal(t, "end", done, server.URL+"/f true true")
			content, err := os.ReadFile(target)
			equal(t, "content", string(content), "content")
			equal(t, "error", err, nil)
			_ = os.Remove(target)
		} else {
			s.pump(500 * time.Millisecond)
			_, err := os.Stat(target)
			equal(t, "no file", os.IsNotExist(err), true)
			equal(t, "end", done, server.URL+"/f false false")
		}
		s.finish(w)
	}
}

func TestNativeCookies(t *testing.T) {
	guitest.Require(t)
	s := newPage(t, `<script>window.ipc.postMessage('x')</script>`)
	w := s.mustOpen(true)
	s.message(0)
	at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	one := wry.Cookie{Name: "one", Value: "1", Domain: ptr("example.com"), Path: ptr("/p"), Expires: &at,
		HTTPOnly: ptr(true), Secure: ptr(true), SameSite: ptr(wry.SameSiteStrict)}
	two := wry.Cookie{Name: "two", Value: "2", Domain: ptr("example.org"), Path: ptr("/"), MaxAge: &wry.CookieDuration{Seconds: 3600}}
	three := wry.Cookie{Name: "three", Value: "3", Domain: ptr("example.org"), Path: ptr("/"), SameSite: ptr(wry.SameSiteLax)}
	for _, c := range []*wry.Cookie{&one, &two, &three} {
		equal(t, "error", w.SetCookie(c), nil)
	}
	find := func(url string) map[string]wry.Cookie {
		list, err := w.CookiesForURL(url)
		if url == "" {
			list, err = w.Cookies()
		}
		equal(t, "error", err, nil)
		found := map[string]wry.Cookie{}
		for _, c := range list {
			found[c.Name] = c
		}
		return found
	}
	all := find("")
	equal(t, "one", all["one"], one)
	if got := all["two"].Expires; got == nil || got.Sub(time.Now()) < 3500*time.Second || got.Sub(time.Now()) > 3601*time.Second {
		t.Errorf("max age: %v", got)
	}
	equal(t, "session", all["three"].Expires, nil)
	equal(t, "same site", *all["three"].SameSite, wry.SameSiteLax)
	equal(t, "for an address", len(find("https://example.com/p")), 1)
	equal(t, "for another path", len(find("https://example.com/")), 0)
	equal(t, "error", w.DeleteCookie(&one), nil)
	_, left := find("")["one"]
	equal(t, "deleted", left, false)
	if runtime.GOARCH == "arm64" {
		// The browser process of WebView2 159.0.4402.55 ends itself with 0x80000003, whatever kind
		// of data it is asked to clear.
		t.Log("clearing data is not tested on arm64")
	} else {
		equal(t, "error", w.ClearAllBrowsingData(), nil)
		s.pump(3 * time.Second)
		equal(t, "cookies", len(find("")), 0)
	}
	s.finish(w)
}

func TestNativeNavigation(t *testing.T) {
	guitest.Require(t)
	var headers []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/favicon.ico" {
			headers = append(headers, r.URL.Path+" "+r.Header.Get("X-One"))
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<p>"+r.URL.Path)
	}))
	defer server.Close()
	s := newPage(t, `<script>window.ipc.postMessage('x')</script>`)
	loads := 0
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, _ string) {
		if e == wry.PageLoadFinished {
			loads++
		}
	}
	w := s.mustOpen(true)
	next := func(what string, err error) string {
		t.Helper()
		equal(t, what, err, nil)
		before := loads
		s.until(what, func() bool { return loads > before })
		url, _ := w.URL()
		return strings.TrimPrefix(url, server.URL)
	}
	next("start", nil)
	extra := wry.NewHeaderMap()
	extra.Append(porthttp.MustParseHeaderName("X-One"), porthttp.MustHeaderValue("1"))
	before := loads
	equal(t, "error", w.LoadURLWithHeaders(server.URL+"/a", extra), nil)
	s.until("the page with headers", func() bool { return loads > before })
	equal(t, "headers", headers[0], "/a 1")
	equal(t, "address", next("load", w.LoadURL(server.URL+"/b")), "/b")
	back, _ := w.CanGoBack()
	forward, _ := w.CanGoForward()
	equal(t, "history", []bool{back, forward}, []bool{true, false})
	equal(t, "back", next("back", w.GoBack()), "/a")
	equal(t, "forward", next("forward", w.GoForward()), "/b")
	equal(t, "reload", next("reload", w.Reload()), "/b")
	next("html", w.LoadHTML("<p id=x>text"))
	equal(t, "html", s.eval(w, "document.getElementById('x').textContent"), `"text"`)
	equal(t, "an address that is none", w.LoadURL("not an address") != nil, true)

	equal(t, "error", w.Zoom(1.5), nil)
	var factor float64
	control := w.Controller()
	equal(t, "error", control.Get().(controller).call(slotControllerSetZoomFactor-1, uintptr(unsafe.Pointer(&factor))), nil)
	control.Release()
	equal(t, "zoom", factor, 1.5)
	s.finish(w)
}

// Watch the actual asynchronous result. Wry starts the first navigation
// before requesting extension installation, so the content script need
// not run in that first document.
type observedExtensions struct {
	Handlers
	completed []HRESULT
}

func (h *observedExtensions) LoadExtensions(webview WebView2, path string) error {
	return loadExtensions(webview, path, func(code HRESULT) HRESULT {
		h.completed = append(h.completed, code)
		return S_OK
	})
}

func TestNativeExtension(t *testing.T) {
	guitest.Require(t)
	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, "x"), 0o700)
	for name, text := range map[string]string{
		"manifest.json": `{"manifest_version": 3, "name": "x", "version": "1", "content_scripts": [{"matches": ["http://app.localhost/*"], "js": ["c.js"]}]}`,
		"c.js":          `document.documentElement.dataset.extension = 'here'`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "x", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := newPage(t, `<script>
    if (!location.search) {
        window.ipc.postMessage('first');
    } else {
        const root = document.documentElement;
        const report = () => window.ipc.postMessage(root.dataset.extension);
        const observer = new MutationObserver(() => { observer.disconnect(); report() });
        if (root.dataset.extension) report();
        else observer.observe(root, {attributes: true, attributeFilter: ['data-extension']});
    }
    </script>`)
	s.attributes.Context = wry.NewWebContext(ptr(s.dataDirectory()))
	s.platform.BrowserExtensionsEnabled, s.platform.ExtensionPath = true, &dir
	extension := &observedExtensions{Handlers: NewHandlers(s.sys)}
	s.host.Handlers = extension
	var loads []string
	s.attributes.OnPageLoadHandler = func(e wry.PageLoadEvent, url string) {
		loads = append(loads, fmt.Sprint(e, " ", url))
	}
	w := s.mustOpen(true)
	defer s.finish(w)
	defer func() {
		if t.Failed() {
			url, err := w.URL()
			t.Logf("extension results %v, loads %v, requests %d, messages %d, current URL %q (%v)", extension.completed, loads, len(s.requests), len(s.messages), url, err)
		}
	}()
	equal(t, "first document", s.message(0), "first")
	s.until("extension installation", func() bool { return len(extension.completed) > 0 })
	if len(extension.completed) != 1 || extension.completed[0] != S_OK {
		t.Fatalf("installing extension: results %v", extension.completed)
	}
	const next = "http://app.localhost/?installed"
	if err := w.LoadURL(next); err != nil {
		t.Fatal(err)
	}
	equal(t, "extension content script", s.message(1), "here")
	equal(t, "document", s.messages[1].URI.String(), next)
	equal(t, "extension marker", s.eval(w, "document.documentElement.dataset.extension"), `"here"`)
}

// dataDirectory is one of its own. The browser can have it open after the test.
func (s *nativeScene) dataDirectory() string {
	dir, err := os.MkdirTemp("", "gouri-webview2-*")
	if err != nil {
		s.t.Fatal(err)
	}
	return dir
}

// Two web views side by side in one window, as for a built-in browser.
func TestNativeIndependentChildren(t *testing.T) {
	guitest.Require(t)
	first := newPage(t, `<script>window.ipc.postMessage('first'); document.cookie = 'who=first'</script>`)
	second := &page{html: `<script>window.ipc.postMessage('second ' + document.cookie)</script>`, requests: map[string]wry.Request[[]byte]{}}
	second.nativeScene = &nativeScene{t: t, host: first.host, parent: first.parent, attributes: wry.DefaultWebViewAttributes(), platform: first.platform}
	second.attributes.Context = wry.NewWebContext(ptr(second.dataDirectory()))
	second.attributes.URL = ptr("app://localhost/")
	second.attributes.IPCHandler = func(r wry.Request[string]) { second.messages = append(second.messages, r) }
	second.attributes.CustomProtocols = map[string]wry.CustomProtocolHandler{"app": second.serve}
	a := first.mustOpen(true)
	first.message(0)
	b := second.mustOpen(true)
	equal(t, "second", second.message(0), "second ")
	equal(t, "messages of the first", len(first.messages), 1)
	first.eval(a, "window.name = 'a'")
	equal(t, "second", second.eval(b, "window.name"), `""`)
	_ = a.Zoom(2)
	equal(t, "zoom", second.eval(b, "devicePixelRatio >= 1 && devicePixelRatio < 2"), "true")
	_ = a.Close()
	equal(t, "the other one", second.eval(b, "1+1"), "2")
	equal(t, "window", win32.IsValidWindow(b.HWND()), true)
	second.finish(a, b)
}

// The application ends the web view or the window inside each kind of event.
func TestNativeCloseInsideEvents(t *testing.T) {
	guitest.Require(t)
	for _, how := range []string{"web view", "window"} {
		for _, event := range []string{"message", "resource", "navigation", "title", "loading", "newWindow", "permission", "eval", "download"} {
			t.Run(event+"/"+how, func(t *testing.T) {
				s := newPage(t, `<script>document.title = String(Math.random());
					window.ipc.postMessage('x'); fetch('/data'); window.open('/popup');
					Notification.requestPermission();
				</script><a id=d href='/file' download></a>`)
				s.attributes.Context = wry.NewWebContext(ptr(s.dataDirectory()))
				var w InnerWebView
				open, ended := false, false
				end := func(which string) {
					if which != event || ended || !open {
						return
					}
					ended = true
					if how == "web view" {
						_ = w.Close()
					} else {
						_ = s.sys.DestroyWindow(s.parent)
					}
				}
				a := &s.attributes
				a.IPCHandler = func(r wry.Request[string]) { s.messages = append(s.messages, r); end("message") }
				a.DocumentTitleChangedHandler = func(string) { end("title") }
				a.OnPageLoadHandler = func(wry.PageLoadEvent, string) { end("loading") }
				a.NavigationHandler = func(string) bool { end("navigation"); return true }
				a.PermissionHandler = func(wry.PermissionKind) wry.PermissionResponse { end("permission"); return wry.PermissionResponseDeny }
				a.NewWindowReqHandler = func(string, wry.NewWindowFeatures) wry.NewWindowResponse {
					end("newWindow")
					return wry.NewWindowResponseDeny{}
				}
				a.DownloadStartedHandler = func(string, *string) bool { end("download"); return false }
				s.other = func(path string, r *wry.RequestAsyncResponder) {
					if path == "/data" {
						end("resource")
					}
					r.Respond(response(200, "x"))
				}
				w = s.mustOpen(true)
				open = true
				for n := 0; !ended; n++ {
					switch event {
					case "eval":
						_ = w.Eval("1", func(string) { end("eval") })
					case "download":
						_ = w.Eval("document.getElementById('d')?.click()", nil)
					default: // WebView2 may have been faster than open
						if n > 0 {
							_ = w.LoadURL(fmt.Sprint("http://app.localhost/?", n))
						}
					}
					for range 500 {
						if s.pump(10 * time.Millisecond); ended {
							break
						}
					}
				}
				s.pump(100 * time.Millisecond)
				equal(t, "container", win32.IsValidWindow(w.HWND()), false)
				s.finish(w)
			})
		}
	}
}

// --- Drops ---

var (
	procSHCreateItem = win32.Shell32DLL.NewProc("SHCreateItemFromParsingName")

	iidDataObject     = win32.MustParseGUID("{0000010E-0000-0000-C000-000000000046}")
	iidShellItem      = win32.MustParseGUID("{43826D1E-E718-42EE-BC55-A1E261C37BFE}")
	handlerDataObject = win32.MustParseGUID("{B8C0BD9F-ED24-455C-83E6-D5390C4FE8C4}") // BHID_DataObject
)

// draggedFile is what File Explorer drags for a file.
func draggedFile(t *testing.T, path string) dataObject {
	t.Helper()
	var item, object unsafe.Pointer
	if r, _, _ := procSHCreateItem.Call(uintptr(unsafe.Pointer(wide(path))), 0,
		uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item))); int32(r) < 0 {
		t.Fatalf("SHCreateItemFromParsingName: %#x", uint32(r))
	}
	defer win32.ComRelease(item)
	if err := (comObject{item}).call(3, 0, uintptr(unsafe.Pointer(&handlerDataObject)), // BindToHandler
		uintptr(unsafe.Pointer(&iidDataObject)), uintptr(unsafe.Pointer(&object))); err != nil {
		t.Fatal(err)
	}
	return dataObject{comObject{object}}
}

// OLE would call the object like this. No input is made.
func TestNativeDropTargetObject(t *testing.T) {
	guitest.Require(t)
	s := newNativeScene(t)
	_, _, _ = procOleInitialize.Call(0)
	file := filepath.Join(t.TempDir(), "é.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := filepath.EvalSymlinks(file) // the shell has no short names
	if err != nil {
		t.Fatal(err)
	}
	data := draggedFile(t, file)
	defer data.Release()
	var events []wry.DragDropEvent
	before := len(dropTargetObjects)
	target := s.sys.NewDropTarget(&dragDropTarget{sys: s.sys, hwnd: s.parent, listener: &dragDropListener{func(e wry.DragDropEvent) bool {
		events = append(events, e)
		return true
	}}}).(comObject)
	at := POINT{X: 3, Y: 4}
	_, _, _ = win32.User32DLL.NewProc("ClientToScreen").Call(s.parent, uintptr(unsafe.Pointer(&at)))
	pt := uintptr(uint64(uint32(at.X)) | uint64(uint32(at.Y))<<32)
	effect := uint32(99)
	object := uintptr(data.pointer)
	equal(t, "enter", target.call(3, object, 1, pt, uintptr(unsafe.Pointer(&effect))), nil)
	equal(t, "effect", effect, DROPEFFECT_COPY)
	equal(t, "over", target.call(4, 1, pt, uintptr(unsafe.Pointer(&effect))), nil)
	equal(t, "leave", target.call(5), nil)
	equal(t, "enter", target.call(3, object, 1, pt, uintptr(unsafe.Pointer(&effect))), nil)
	equal(t, "drop", target.call(6, object, 1, pt, uintptr(unsafe.Pointer(&effect))), nil)
	paths, position := []string{file}, [2]int32{3, 4}
	equal(t, "events", events, []wry.DragDropEvent{
		wry.DragDropEnter{Paths: paths, Position: position}, wry.DragDropOver{Position: position}, wry.DragDropLeave{},
		wry.DragDropEnter{Paths: paths, Position: position}, wry.DragDropDrop{Paths: paths, Position: position},
	})
	// The way for paths that are too long for the other format.
	listener := &dragDropTarget{sys: s.sys}
	equal(t, "shell items", listener.shellItems(data), paths)

	other, err := target.as(iidDropTarget)
	equal(t, "error", err, nil)
	equal(t, "references", win32.ComRelease(other.pointer), 1)
	if _, err := target.as(iidDataObject); !isNoInterface(err) {
		t.Errorf("another interface: %v", err)
	}
	equal(t, "registered", s.sys.RegisterDragDrop(s.parent, target), nil)
	equal(t, "references", released(target.pointer) >= 1, true)
	equal(t, "revoked", s.sys.RevokeDragDrop(s.parent), nil)
	equal(t, "references", win32.ComRelease(target.pointer), 0)
	equal(t, "objects", len(dropTargetObjects), before)
}

// COM still holds the target of a window of another thread, as it does when WebView2 has
// taken a window of the browser out of the container. Closing the apartment releases it, on
// a thread that can still run Go.
func TestNativeDropTargetKept(t *testing.T) {
	guitest.Require(t)
	sys := NativeSys{}
	before := len(dropTargetObjects)
	made, end := make(chan HWND), make(chan struct{})
	go func() { // the owner of the window
		runtime.LockOSThread()
		_, _, _ = procOleInitialize.Call(0)
		hwnd, err := sys.CreateWindowExW(0, "STATIC", 0x80000000, 0, 0, 10, 10, 0, sys.GetInstanceHandle())
		if err != nil {
			t.Error(err)
		}
		made <- hwnd
		for open := true; open; {
			select {
			case <-end:
				open = false
			default:
				(&nativeScene{t: t}).pump(5 * time.Millisecond)
			}
		}
		_ = sys.DestroyWindow(hwnd)
		closeApartment(t)
		end <- struct{}{}
	}()
	hwnd := <-made
	for range 5 {
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			runtime.LockOSThread()
			_, _, _ = procOleInitialize.Call(0)
			target := sys.NewDropTarget(&dragDropTarget{sys: sys, listener: &dragDropListener{}})
			_ = sys.RevokeDragDrop(hwnd) // the window remembers the one before, as in injectInHWND
			equal(t, "registered", sys.RegisterDragDrop(hwnd, target), nil)
			target.Release()
			equal(t, "kept", len(dropTargetObjects), before+1)
			closeApartment(t)
			equal(t, "left", len(dropTargetObjects), before)
		}()
		<-ended
		time.Sleep(50 * time.Millisecond) // the thread ends
	}
	end <- struct{}{}
	<-end
}

// The targets are taken back from OLE, whoever ends first.
func TestNativeDropTargets(t *testing.T) {
	guitest.Require(t)
	for _, how := range []string{"web view", "window"} {
		for _, child := range []bool{true, false} {
			s := newPage(t, `<script>window.ipc.postMessage('x')</script>`)
			_, _, _ = procOleInitialize.Call(0)
			s.attributes.DragDropHandler = func(wry.DragDropEvent) bool { return true }
			w := s.mustOpen(child)
			s.message(0)
			equal(t, "targets", liveDropTargets() > 0, true)
			t.Logf("%d windows with a target", liveDropTargets())
			allowed := int32(9)
			control := w.Controller()
			drops, err := control.Get().AsController4()
			equal(t, "error", err, nil)
			equal(t, "error", drops.(controller4).call(slotController4SetAllowExternalDrop-1, uintptr(unsafe.Pointer(&allowed))), nil)
			drops.Release()
			control.Release()
			equal(t, "drops of the browser", allowed, 0)
			if how == "window" {
				_ = s.sys.DestroyWindow(s.parent)
			} else {
				_ = w.Close()
			}
			equal(t, "targets", liveDropTargets(), 0)
			t.Logf("%d targets kept by OLE until now", len(dropTargetObjects))
			s.finish(w)
		}
	}
}
