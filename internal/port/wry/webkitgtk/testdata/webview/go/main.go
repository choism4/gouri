//go:build linux && !android

// SPDX-License-Identifier: Apache-2.0 OR MIT

// Command go runs one scenario with the port and prints what the application sees. src/main.rs is the same
// program with the published wry. See README.md.
package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	porthttp "github.com/choism4/gouri/internal/port/http"
	"github.com/choism4/gouri/internal/port/sys/gobject"
	"github.com/choism4/gouri/internal/port/tao"
	"github.com/choism4/gouri/internal/port/wry"
	"github.com/choism4/gouri/internal/port/wry/webkitgtk"
	"github.com/ebitengine/purego"
)

var (
	mu    sync.Mutex
	lines = map[string][]string{}
	kept  []*wry.RequestAsyncResponder
)

func log(channel, text string) {
	mu.Lock()
	defer mu.Unlock()
	lines[channel] = append(lines[channel], text)
}

func logf(channel, format string, args ...any) { log(channel, fmt.Sprintf(format, args...)) }

func count(channel string) int {
	mu.Lock()
	defer mu.Unlock()
	return len(lines[channel])
}

func flush(step string) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Println("# " + step)
	for _, channel := range slices.Sorted(maps.Keys(lines)) {
		for _, line := range lines[channel] {
			fmt.Println(channel + ": " + line)
		}
	}
	lines = map[string][]string{}
}

func itoa(n int) string { return strconv.Itoa(n) }

// quote is {:?} of a string in Rust, for what the scenarios have.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case 0:
			b.WriteString(`\0`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quoteAll(all []string) string {
	quoted := make([]string, len(all))
	for i, s := range all {
		quoted[i] = quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

const page = "<!DOCTYPE html><html><head><title>NAME</title></head><body>NAME<script>window.say = x => window.ipc && window.ipc.postMessage(x)</script></body></html>"

func serve(id wry.WebViewID, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
	header := func(name string) string {
		value, ok := request.Headers.GetStr(name)
		if !ok {
			return "-"
		}
		s, err := value.ToStr()
		if err != nil {
			s = "?"
		}
		return quote(s)
	}
	path := request.URI.Path()
	if strings.Contains(path, "favicon") {
		return
	}
	// Without an id of its own a web view gets its address as one.
	if _, err := strconv.ParseUint(id, 10, 64); err == nil {
		id = "address"
	}
	logf("scheme", "id=%s %s %s origin=%s x-test=%s type=%s body=%s", id, request.Method, request.URI,
		header("origin"), header("x-test"), header("content-type"), quote(string(request.Body)))
	response := func(status uint16, kind, body string, headers ...string) wry.Response[[]byte] {
		r := wry.DefaultResponse([]byte(body))
		r.Status = must2(porthttp.StatusCodeFromUint16(status))
		if kind != "" {
			r.Headers.Append(wry.MustParseHeaderName("content-type"), wry.MustHeaderValue(kind))
		}
		headers = append([]string{"access-control-allow-origin", "*", "access-control-expose-headers", "*"}, headers...)
		for i := 0; i < len(headers); i += 2 {
			r.Headers.Append(wry.MustParseHeaderName(headers[i]), must2(wry.ParseHeaderValueBytes([]byte(headers[i+1]))))
		}
		return r
	}
	switch path {
	case "/late":
		go func() {
			time.Sleep(100 * time.Millisecond)
			responder.Respond(response(200, "text/plain", "late"))
		}()
	case "/never":
		kept = append(kept, responder)
	case "/dropped":
	case "/missing":
		responder.Respond(response(404, "text/plain", "none"))
	case "/empty":
		responder.Respond(response(204, "text/plain", ""))
	case "/headers":
		responder.Respond(response(200, "text/plain", "h", "x-one", "1", "x-two", "a", "x-two", "b", "x-bytes", "\xff"))
	case "/plain":
		responder.Respond(response(200, "", "plain"))
	case "/file":
		responder.Respond(response(200, "application/octet-stream", "file", "content-disposition", `attachment; filename="a.tar.gz"`))
	case "/echo":
		responder.Respond(response(200, "text/plain", string(request.Body)))
	default:
		responder.Respond(response(200, "text/html", strings.ReplaceAll(page, "NAME", strings.TrimLeft(path, "/"))))
	}
}

func must2[T any](v T, err error) T {
	must(err)
	return v
}

func stage(e wry.PageLoadEvent) string {
	if e == wry.PageLoadStarted {
		return "started"
	}
	return "finished"
}

func logLoad(name string) func(wry.PageLoadEvent, string) {
	return func(e wry.PageLoadEvent, url string) { logf("load", "%s %s %s", name, stage(e), url) }
}

// builder logs everything.
func builder(context *wry.WebContext, id string) *wry.WebViewBuilder {
	return wry.NewWebViewBuilderWithWebContext(context).
		WithID(id).
		WithIPCHandler(func(r wry.Request[string]) { logf("ipc", "%s %s", r.URI, quote(r.Body)) }).
		WithDocumentTitleChangedHandler(func(t string) { logf("title", "%s %s", id, quote(t)) }).
		WithOnPageLoadHandler(logLoad(id))
}

func build(b *wry.WebViewBuilder, container uintptr) *wry.WebView {
	return must2(b.BuildGTK(container))
}

func finished(n int) {
	until("page", func() bool {
		mu.Lock()
		defer mu.Unlock()
		done := 0
		for _, l := range lines["load"] {
			if strings.Contains(l, " finished ") {
				done++
			}
		}
		return done >= n
	})
	settle(100) // for the title
}

func eval(view *wry.WebView, js string) string {
	result, done := "NO ANSWER", false
	must(view.EvaluateScriptWithCallback(js, func(s string) { result, done = s, true }))
	until(js, func() bool { return done })
	return result
}

// message runs an asynchronous script. It ends with a message.
func message(view *wry.WebView, js string) {
	n := count("ipc")
	must(view.EvaluateScript(js))
	until(js, func() bool { return count("ipc") > n })
}

func fetch(view *wry.WebView, path, options string) {
	message(view, "fetch('app://localhost/"+path+"', "+options+").then(async r => say(['"+path+"', r.status, r.headers.get('content-type'), r.headers.get('x-one'), r.headers.get('x-two'), r.headers.get('x-bytes'), await r.text()].join('|')), e => say('"+path+" ' + e.name))")
}

func url(view *wry.WebView) string { return must2(view.URL()) }

func raw(view *wry.WebView) (uintptr, func()) {
	o := view.Inner().(*webkitgtk.InnerWebView).RawWebView().(webkitgtk.Owned)
	return o.Get(), o.Release
}

func evalScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	view := build(builder(context, "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithInitializationScript("window.first = 1; if (window !== top) window.framed = 1").
		WithURL("app://localhost/one"), p.area)
	must(view.EvaluateScriptWithCallback("say('early'); 1", func(s string) { logf("eval", "early %s", quote(s)) }))
	finished(1)
	settle(100)
	flush("before the page")
	for _, js := range []string{
		"1", "1.5", `'a"b'`, "true", "null", "undefined", "({a:[1,{b:2}]})", "(function(){})", "NaN", "new Date(0)",
		"10n", "Symbol('x')", "let o={}; o.o=o; o", "throw new Error('x')", "}{", "Promise.resolve(1)", "'é😀'",
		"window.first", "typeof window.ipc.postMessage", "Object.isFrozen(window.ipc)", `'a\u0000b'`,
	} {
		logf("eval", "%s = %s", quote(js), quote(eval(view, js)))
	}
	flush("values")
	message(view, "say('plain')")
	message(view, "say(12)")
	message(view, "say({a:1})")
	message(view, `say('nul\u0000after')`)
	message(view, "say('é😀')")
	flush("messages")
	log("url", url(view))
	log("id", view.ID())
	must(view.LoadHTML("<title>html</title><script>window.webkit.messageHandlers.ipc.postMessage('raw')</script>"))
	finished(1)
	settle(100)
	log("url", url(view))
	flush("html")
}

func schemeScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	view := build(builder(context, "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithAsynchronousCustomProtocol("ipc", serve).
		WithURL("app://localhost/one?a=b%20c#frag"), p.area)
	finished(1)
	flush("page")
	fetch(view, "get", "{}")
	fetch(view, "echo", "{method:'POST', headers:{'x-test':'1'}, body:'hello'}")
	fetch(view, "echo", "{method:'PUT', body:new Uint8Array(3000).fill(65)}")
	flush("requests")
	message(view, "fetch('ipc://localhost/echo', {method:'POST', body:'a'}).then(async r => say('other scheme ' + r.status + ' ' + await r.text()), e => say('other scheme ' + e.name))")
	message(view, "fetch('ipc://localhost/echo', {method:'POST', headers:{'x-test':'1'}, body:'b'}).then(async r => say('with a header ' + r.status + ' ' + await r.text()), e => say('with a header ' + e.name))")
	flush("requests to another origin")
	for _, path := range []string{"late", "missing", "empty", "headers", "plain"} {
		fetch(view, path, "{}")
	}
	flush("answers")
	for _, path := range []string{"never", "dropped"} {
		must(view.EvaluateScript("fetch('app://localhost/" + path + "').then(() => say('answered'), e => say('failed ' + e.name))"))
	}
	until("requests", func() bool { return count("scheme") >= 2 })
	settle(300)
	flush("no answer")
	headers := wry.NewHeaderMap()
	headers.Insert(wry.MustParseHeaderName("x-test"), wry.MustHeaderValue("yes"))
	must(view.LoadURLWithHeaders("app://localhost/two", headers))
	finished(1)
	flush("with headers")
	must(view.Close())
	for _, responder := range kept {
		responder.Respond(wry.DefaultResponse([]byte("too late")))
	}
	settle(200)
	flush("answered after the web view has gone")
}

func sharedScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	first := build(builder(context, "first").
		WithAsynchronousCustomProtocol("app", serve).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	_, err := builder(context, "x").WithAsynchronousCustomProtocol("app", serve).BuildGTK(p.area)
	log("error", err.Error())
	second := build(builder(context, "second").WithURL("app://localhost/two"), p.area)
	finished(2)
	flush("two web views")
	must(first.Close())
	must(second.LoadURL("app://localhost/three"))
	finished(1)
	fetch(second, "get", "{}")
	flush("the first has gone")
	must(context.OS().(*webkitgtk.WebContextImpl).Close())
	fetch(second, "get", "{}")
	must(second.LoadURL("app://localhost/four"))
	finished(1)
	flush("the context has gone")
}

func short(path string) string {
	return strings.ReplaceAll(path, os.Getenv("REFERENCE_DOWNLOADS"), "DOWNLOADS")
}

func downloads(context *wry.WebContext, id string, allow bool, area uintptr) *wry.WebView {
	return build(builder(context, id).
		WithDownloadStartedHandler(func(url string, path *string) bool {
			logf("download", "%s started %s %s", id, url[:min(len(url), 50)], short(*path))
			return allow
		}).
		WithDownloadCompletedHandler(func(url string, path *string, ok bool) {
			p := "None"
			if path != nil {
				p = "Some(" + quote(short(*path)) + ")"
			}
			logf("download", "%s completed %s %s %t", id, url[:min(len(url), 50)], p, ok)
		}).
		WithAsynchronousCustomProtocol("app"+id, serve).
		WithURL("app"+id+"://localhost/one"), area)
}

func downloadScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	first := downloads(context, "a", true, p.area)
	finished(1)
	flush("page")
	click := func(view *wry.WebView, href, name string, more int) {
		n := count("download")
		must(view.EvaluateScript("(() => { const a = document.createElement('a'); a.href = '" + href + "'; a.download = '" + name + "'; document.body.append(a); a.click() })()"))
		until("download", func() bool { return count("download") >= n+more })
		settle(200)
	}
	click(first, "data:text/plain,hello", "note.txt", 2)
	click(first, "data:text/plain,hello", "note.txt", 2)
	click(first, "data:text/plain,hello", "a.tar.gz", 2)
	click(first, "data:text/plain,hello", "a.tar.gz", 2)
	click(first, "data:text/plain,hello", "noext", 2)
	click(first, "data:attachment/text,sometext", "", 2)
	click(first, "appa://localhost/file", "", 1)
	flush("one web view")
	second := downloads(context, "b", false, p.area)
	finished(1)
	flush("second web view")
	click(second, "data:text/plain,two", "second.txt", 3)
	flush("two web views")
	must(first.Close())
	click(second, "data:text/plain,two", "third.txt", 3)
	flush("the first has gone")
	refusing := downloads(wry.NewWebContext(nil), "c", false, newPlace().area)
	finished(1)
	click(refusing, "data:text/plain,no", "no.txt", 2)
	flush("refused")
}

func history(view *wry.WebView) {
	logf("history", "%t %t", must2(view.CanGoBack()), must2(view.CanGoForward()))
}

func navigationScenario() {
	p := newPlace()
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithNavigationHandler(func(url string) bool {
			log("navigation", url)
			return !strings.Contains(url, "refused")
		}).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	flush("first")
	must(view.LoadURL("app://localhost/refused"))
	settle(300)
	log("url", url(view))
	flush("refused")
	must(view.EvaluateScript("location.href = 'app://localhost/two'"))
	finished(1)
	must(view.EvaluateScript("location.hash = 'x'"))
	settle(200)
	history(view)
	flush("by the page")
	must(view.GoBack())
	settle(200)
	must(view.GoBack())
	finished(1)
	settle(200)
	log("url", url(view))
	history(view)
	must(view.Reload())
	finished(2)
	must(view.GoForward())
	finished(3)
	log("url", url(view))
	flush("history")
}

// closeScenario closes the web view inside of one of its handlers, and lets the loop run on.
func closeScenario(at string) {
	p := newPlace()
	context := wry.NewWebContext(nil)
	var view *wry.WebView
	closeIn := func(here string) {
		if at == here {
			logf("close", "in %s %t", here, view != nil)
			if view != nil {
				must(view.Close())
				view = nil
			}
		}
	}
	view = build(wry.NewWebViewBuilderWithWebContext(context).
		WithID("main").
		WithIPCHandler(func(r wry.Request[string]) { log("ipc", quote(r.Body)); closeIn("ipc") }).
		WithDocumentTitleChangedHandler(func(t string) { log("title", quote(t)); closeIn("title") }).
		WithOnPageLoadHandler(func(e wry.PageLoadEvent, _ string) { log("load", stage(e)); closeIn(stage(e)) }).
		WithNavigationHandler(func(url string) bool {
			log("navigation", url)
			if strings.HasSuffix(url, "one") {
				closeIn("navigation")
			}
			return true
		}).
		WithNewWindowReqHandler(func(url string, _ wry.NewWindowFeatures) wry.NewWindowResponse {
			log("window", url)
			closeIn("window")
			return wry.NewWindowResponseDeny{}
		}).
		WithPermissionHandler(func(kind wry.PermissionKind) wry.PermissionResponse {
			log("permission", kind.String())
			closeIn("permission")
			return wry.PermissionResponseDeny
		}).
		WithAsynchronousCustomProtocol("app", func(id string, request wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			first := strings.Contains(request.URI.Path(), "one")
			serve(id, request, responder)
			if first {
				closeIn("scheme")
			}
		}).
		WithURL("app://localhost/one"), p.area)
	until("page", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return view == nil || slices.Contains(lines["load"], "finished")
	})
	settle(500) // for the title
	if view != nil {
		must(view.EvaluateScript("say('hello'); window.open('app://localhost/popup'); navigator.geolocation.getCurrentPosition(() => {}, () => {})"))
	}
	settle(700)
	logf("left", "%d children", len(gtk.children(p.area).all()))
	flush(at)
	// The context and the window still work.
	again := build(wry.NewWebViewBuilderWithWebContext(context).
		WithID("again").
		WithOnPageLoadHandler(logLoad("again")).
		WithURL("app://localhost/two"), p.area)
	finished(1)
	log("eval", eval(again, "document.title"))
	flush("another web view")
}

func windowScenario() {
	p := newPlace()
	var popups []*wry.WebView
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithNewWindowReqHandler(func(url string, features wry.NewWindowFeatures) wry.NewWindowResponse {
			if features.Size != nil || features.Position != nil {
				log("window", "a size or position")
			}
			logf("window", "%s size=None position=None", url)
			if strings.Contains(url, "allow") {
				return wry.NewWindowResponseAllow{}
			}
			if !strings.Contains(url, "create") {
				return wry.NewWindowResponseDeny{}
			}
			window := gtk.plainWindow(0)
			area := gtk.boxNew(1, 0)
			gtk.add(window, area)
			popup := build(wry.NewWebViewBuilder().
				WithRelatedView(features.Opener.WebView).
				WithID("popup").
				WithOnPageLoadHandler(logLoad("popup")), area)
			gtk.showAll(window)
			popups = append(popups, popup)
			return wry.NewWindowResponseCreate{WebView: popup.Inner().(*webkitgtk.InnerWebView).RawWebView()}
		}).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	flush("page")
	list := func() { log("windows", strings.Join(windows(p.app), " ")) }
	open := func(path string) {
		n := count("window")
		logf("open", "%s %s", path, eval(view, "window.w = window.open('app://localhost/"+path+"'); window.w ? 'object' : 'null'"))
		until("window", func() bool { return count("window") > n })
		settle(700)
	}
	open("deny")
	list()
	flush("deny")
	open("create")
	log("eval", "closed "+eval(view, "window.w.closed"))
	flush("create")
	must(view.EvaluateScript("window.w.close()"))
	settle(300)
	log("eval", "closed "+eval(view, "window.w.closed"))
	logf("popup", "Ok(%s)", quote(url(popups[0])))
	must(popups[0].Close())
	popups = nil
	settle(300)
	flush("closed by the page")
	open("allow1")
	list()
	flush("allow")
	open("allow2")
	list()
	flush("a second one")
	for _, w := range gtk.appWindows(p.app).borrowed() {
		if strings.Contains(text(gtk.title(w)), "allow1") {
			gtk.windowClose(w)
			break
		}
	}
	settle(300)
	list()
	flush("the first is closed")
	log("eval", eval(view, "document.title"))
	flush("the opener")
}

// references is how many references there are to a GObject.
func references(object uintptr) string {
	return itoa(int(*(*uint32)(unsafe.Add(*(*unsafe.Pointer)(unsafe.Pointer(&object)), unsafe.Sizeof(uintptr(0))))))
}

// releaseScenario shows what is left when everything is closed: only the references that it has itself.
func releaseScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	var popup *wry.WebView
	view := build(builder(context, "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithNavigationHandler(func(string) bool { return true }).
		WithPermissionHandler(func(wry.PermissionKind) wry.PermissionResponse { return wry.PermissionResponseDeny }).
		WithDragDropHandler(func(wry.DragDropEvent) bool { return false }).
		WithDownloadStartedHandler(func(string, *string) bool { return true }).
		WithNewWindowReqHandler(func(_ string, features wry.NewWindowFeatures) wry.NewWindowResponse {
			popup = build(wry.NewWebViewBuilder().WithRelatedView(features.Opener.WebView), p.area)
			return wry.NewWindowResponseCreate{WebView: popup.Inner().(*webkitgtk.InnerWebView).RawWebView()}
		}).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	fetch(view, "never", "{signal: AbortSignal.timeout(100)}")
	must(view.EvaluateScript("window.w = window.open('app://localhost/popup')"))
	settle(500)
	must(view.EvaluateScript("window.w.close()"))
	settle(300)
	objects := must2(gobject.Load())
	first, releaseFirst := raw(view)
	webContext := objects.Ref(gtk.context(first))
	second, releaseSecond := raw(popup)
	must(popup.Close())
	settle(500)
	log("references", "popup "+references(second))
	releaseSecond()
	must(view.Close())
	settle(500)
	log("references", "web view "+references(first))
	releaseFirst()
	settle(500)
	log("references", "context "+references(webContext))
	must(context.OS().(*webkitgtk.WebContextImpl).Close())
	settle(500)
	log("references", "context at the end "+references(webContext))
	flush("released")
}

func permissionScenario() {
	for _, answer := range []wry.PermissionResponse{wry.PermissionResponseAllow, wry.PermissionResponseDeny, wry.PermissionResponseDefault} {
		p := newPlace()
		view := build(builder(wry.NewWebContext(nil), "main").
			WithAsynchronousCustomProtocol("app", serve).
			WithPermissionHandler(func(kind wry.PermissionKind) wry.PermissionResponse {
				log("permission", strings.ReplaceAll(kind.String(), "-", ""))
				return answer
			}).
			WithURL("app://localhost/one"), p.area)
		finished(1)
		message(view, "typeof Notification === 'undefined' ? say('no Notification') : Notification.requestPermission().then(r => say('notification ' + r), e => say(e.name))")
		must(view.EvaluateScript("navigator.geolocation ? navigator.geolocation.getCurrentPosition(() => say('position'), e => say('position ' + e.code)) : say('no geolocation')"))
		until("position", func() bool { return count("permission") >= 2 || count("ipc") >= 2 })
		settle(200)
		// Whether there is a position depends on the machine.
		mu.Lock()
		lines["ipc"] = slices.DeleteFunc(lines["ipc"], func(l string) bool {
			return strings.Contains(l, "position 2") || strings.Contains(l, "position 3")
		})
		mu.Unlock()
		flush(answer.String())
	}
}

// button sends a GdkEventButton.
func button(view *wry.WebView, number uint32, press bool, x, y float64, state uint32) {
	widget, release := raw(view)
	defer release()
	kind := int32(7) // GDK_BUTTON_RELEASE
	if press {
		kind = 4 // GDK_BUTTON_PRESS
	}
	event := gtk.eventNew(kind)
	e := (*struct {
		kind      int32
		window    uintptr
		sendEvent int8
		time      uint32
		x, y      float64
		axes      uintptr
		state     uint32
		button    uint32
		device    uintptr
		xRoot     float64
		yRoot     float64
	})(event)
	e.window = must2(gobject.Load()).Ref(gtk.gdkWindow(widget))
	e.x, e.y, e.button, e.state = x, y, number, state
	gtk.event(widget, event)
	gtk.eventFree(event)
}

func mouseScenario() {
	p := newPlace()
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithInitializationScript("for (const t of ['mousedown', 'mouseup']) window.addEventListener(t, e => { window.ipc.postMessage([t, e.button, e.buttons, e.clientX, e.clientY, e.detail, e.ctrlKey, e.shiftKey, e.altKey, e.metaKey, e.isTrusted].join(' ')); if (window.stay) e.preventDefault() })").
		WithURL("app://localhost/one"), p.area)
	finished(1)
	must(view.LoadURL("app://localhost/two"))
	finished(2)
	flush("pages")
	eval(view, "window.stay = true")
	const all = 1<<8 | 1<<9 | 1<<10 | 1<<2 | 1<<0 | 1<<3 | 1<<26
	button(view, 8, true, 10, 20, 0)
	button(view, 9, true, 10.5, 20.25, all)
	button(view, 8, false, 10, 20, 0)
	button(view, 9, false, 10, 20, 0)
	until("buttons", func() bool { return count("ipc") >= 4 })
	must(view.Zoom(2))
	button(view, 8, true, 10, 21, 0)
	button(view, 8, false, 1e-7, 21, 0)
	until("buttons", func() bool { return count("ipc") >= 6 })
	must(view.Zoom(1))
	flush("prevented")
	eval(view, "window.stay = false")
	for _, b := range []struct {
		number uint32
		name   string
	}{{8, "back"}, {9, "forward"}} {
		button(view, b.number, true, 10, 20, 0)
		button(view, b.number, false, 10, 20, 0)
		finished(1)
		settle(200)
		log("url", url(view))
		flush(b.name)
	}
}

func xdotool(args ...string) {
	if exec.Command("xdotool", args...).Run() != nil {
		logf("xdotool", "failed %v", args)
	}
	settle(80)
}

func dragScenario() {
	p := newPlace()
	gtk.move(p.window, 300, 100)
	source := gtk.plainWindow(1) // GTK_WINDOW_POPUP
	gtk.defaultSize(source, 100, 100)
	gtk.move(source, 10, 100)
	gtk.addEvents(source, 1<<8|1<<5)
	name := append([]byte("text/uri-list"), 0)
	target := struct {
		name        *byte
		flags, info uint32
	}{&name[0], 0, 0}
	gtk.dragSource(source, 1<<8, unsafe.Pointer(&target), 1, 1<<1) // GDK_ACTION_COPY
	gtk.signal(source, "drag-data-get", purego.NewCallback(func(_, _, data uintptr, _, _ uint32, _ uintptr) {
		uris := []*byte{cstring("file:///tmp/a%20b.txt"), cstring("file:///tmp/%ff%C3%A9"), cstring("https://example.com/x"), nil}
		gtk.setURIs(data, &uris[0])
	}), 0, 0, 0)
	gtk.showAll(source)
	over := false
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithDragDropHandler(func(e wry.DragDropEvent) bool {
			switch e := e.(type) {
			case wry.DragDropEnter:
				logf("drag", "enter %s (%d, %d)", quoteAll(e.Paths), e.Position[0], e.Position[1])
			case wry.DragDropOver:
				// How many there are depends on the time.
				if !over {
					logf("drag", "over inside=%t", e.Position[0] >= 0 && e.Position[1] >= 0)
				}
				over = true
				return true
			case wry.DragDropDrop:
				logf("drag", "drop %s (%d, %d)", quoteAll(e.Paths), e.Position[0], e.Position[1])
			case wry.DragDropLeave:
				log("drag", "leave")
			}
			over = false
			return true
		}).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	settle(500)
	widget, release := raw(view)
	defer release()
	var x, y int32
	gtk.origin(gtk.gdkWindow(widget), &x, &y)
	to := func(dx, dy int) { xdotool("mousemove", itoa(int(x)+dx), itoa(int(y)+dy)) }
	begin := func() {
		xdotool("mousemove", "40", "140")
		xdotool("mousedown", "1")
		xdotool("mousemove", "60", "150")
		xdotool("mousemove", "90", "160")
	}
	flush("page")
	begin()
	to(50, 60)
	to(70, 80)
	to(100, 90)
	settle(300)
	xdotool("mousemove", "150", "400")
	settle(300)
	xdotool("mouseup", "1")
	settle(500)
	flush("in and out")
	begin()
	to(50, 60)
	to(70, 80)
	to(100, 90)
	settle(300)
	xdotool("mouseup", "1")
	settle(700)
	flush("drop")
}

func cstring(s string) *byte { b := append([]byte(s), 0); return &b[0] }

func boundsScenario() {
	window := gtk.appWindowNew(newApp())
	gtk.defaultSize(window, 400, 300)
	both, fixed, other, area := gtk.boxNew(1, 0), gtk.fixedNew(), gtk.fixedNew(), gtk.boxNew(1, 0)
	gtk.pack(both, fixed, 1, 1, 0)
	gtk.pack(both, area, 0, 0, 0)
	gtk.pack(both, other, 0, 0, 0)
	gtk.add(window, both)
	gtk.showAll(window)
	rect := func(x, y, w, h float64) wry.Rect {
		return wry.Rect{Position: tao.LogicalPosition{X: x, Y: y}, Size: wry.LogicalSize{Width: w, Height: h}}
	}
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithUserAgent("reference/1").
		WithBounds(rect(10, 20, 120.4, 80.6)).
		WithURL("app://localhost/one"), fixed)
	finished(1)
	widget, release := raw(view)
	defer release()
	show := func(what string) {
		var a [4]int32
		gtk.allocation(widget, &a)
		logf("bounds", "%s %s at %d,%d visible=%t", what, bounds(view), a[0], a[1], gtk.visible(widget) != 0)
	}
	show("made")
	log("eval", eval(view, "[innerWidth, innerHeight, navigator.userAgent]"))
	must(view.SetBounds(rect(30, 40, 150, 90)))
	show("set")
	must(view.SetVisible(false))
	show("hidden")
	must(view.SetVisible(true))
	settle(200)
	show("shown")
	for _, container := range []uintptr{area, other} {
		must(view.Inner().(*webkitgtk.InnerWebView).ReparentWidget(container))
		settle(200)
		log("parent", text(gtk.typeName(gtk.parent(widget))))
	}
	must(view.Focus())
	must(view.FocusParent())
	logf("focus", "%t", gtk.hasFocus(widget) != 0)
	flush("bounds")
	view.OpenDevtools()
	logf("devtools", "%t", view.IsDevtoolsOpen())
	settle(700)
	logf("devtools", "%t", view.IsDevtoolsOpen())
	view.CloseDevtools()
	settle(300)
	logf("devtools", "%t", view.IsDevtoolsOpen())
	flush("devtools")
}

// bounds prints them as Rust does.
func bounds(view *wry.WebView) string {
	b := must2(view.Bounds())
	p, s := b.Position.(tao.LogicalPosition), b.Size.(wry.LogicalSize)
	f := func(v float64) string {
		t := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(t, ".") {
			t += ".0"
		}
		return t
	}
	return fmt.Sprintf("LogicalPosition { x: %s, y: %s } LogicalSize { width: %s, height: %s }", f(p.X), f(p.Y), f(s.Width), f(s.Height))
}

func cookieScenario() {
	p := newPlace()
	view := build(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithURL("app://localhost/one"), p.area)
	finished(1)
	some := func(s *string) string {
		if s == nil {
			return "None"
		}
		return "Some(" + quote(strings.TrimPrefix(*s, ".")) + ")"
	}
	truth := func(b *bool) string {
		if b == nil {
			return "None"
		}
		return fmt.Sprintf("Some(%t)", *b)
	}
	show := func(what string, all []wry.Cookie, err error) {
		must(err)
		slices.SortStableFunc(all, func(a, b wry.Cookie) int { return strings.Compare(a.Name, b.Name) })
		logf("cookies", "%s: %d", what, len(all))
		for _, c := range all {
			expires := "session"
			if c.Expires != nil {
				expires = "soon"
				if c.Expires.Unix() == 4102444800 {
					expires = "2100"
				}
			}
			site := "none"
			if c.SameSite != nil {
				site = map[wry.SameSite]string{wry.SameSiteLax: "lax", wry.SameSiteStrict: "strict", wry.SameSiteNone: "none"}[*c.SameSite]
			}
			logf("cookies", "%s=%s domain=%s path=%s secure=%s http=%s site=%s %s", c.Name, c.Value, some(c.Domain), some(c.Path),
				truth(c.Secure), truth(c.HTTPOnly), site, expires)
		}
	}
	all := func(what string) {
		cookies, err := view.Cookies()
		show(what, cookies, err)
	}
	forURL := func(what, url string) {
		cookies, err := view.CookiesForURL(url)
		show(what, cookies, err)
	}
	all("empty")
	date := time.Unix(4102444800, 0)
	yes, example, other, root, x := true, "example.com", "other.example", "/", "/x"
	lax, strict := wry.SameSiteLax, wry.SameSiteStrict
	a := &wry.Cookie{Name: "a", Value: "1", Domain: &example, Path: &root, Expires: &date, SameSite: &lax}
	b := &wry.Cookie{Name: "b", Value: "2", Domain: &example, Path: &x, Secure: &yes, HTTPOnly: &yes, MaxAge: &wry.CookieDuration{Seconds: 3600}, SameSite: &strict}
	c := &wry.Cookie{Name: "c", Value: "3", Domain: &other, Path: &root}
	result := func(err error) string {
		if err != nil {
			return "Err(" + quote(err.Error()) + ")"
		}
		return "Ok(())"
	}
	for _, cookie := range []*wry.Cookie{a, b, c} {
		log("set", result(view.SetCookie(cookie)))
	}
	all("all")
	forURL("http", "http://example.com/")
	forURL("https", "https://example.com/x/y")
	forURL("nowhere", "https://nowhere.example/")
	log("delete", result(view.DeleteCookie(a)))
	all("deleted")
	must(view.ClearAllBrowsingData())
	settle(500)
	all("cleared")
	flush("cookies")
}

const (
	orderMain = "window.key = 1; webkit.messageHandlers.ipc.postMessage('start ' + location.href); addEventListener('pagehide', () => webkit.messageHandlers.ipc.postMessage('leave ' + location.href))"
	orderAll  = "if (window !== top) webkit.messageHandlers.ipc.postMessage(['frame', typeof location.href, typeof window.key, typeof window.ipc] + ' ' + location.href), fetch('app://localhost/echo', {method:'POST', body:'frame'})"
)

// orderScenario shows whether the address of the last PageLoadStarted is the one of the document that sends a
// message. What the port adds, CommittedPage, has to say the same: there is a line only if it does not.
func orderScenario() {
	p := newPlace()
	context := wry.NewWebContext(nil)
	committed, commits := "", uint64(0)
	check := func(route string, extensions *porthttp.Extensions) {
		page, ok := porthttp.GetExtension[webkitgtk.CommittedPage](extensions)
		if ok != (commits > 0) || page.URL != committed || page.Generation != commits || page.IsCurrent() != ok {
			logf("extension", "%s: %t %s %d, want %s %d", route, ok, page.URL, page.Generation, committed, commits)
		}
	}
	view := build(wry.NewWebViewBuilderWithWebContext(context).
		WithIPCHandler(func(r wry.Request[string]) {
			check("ipc", r.Extensions)
			what, from, _ := strings.Cut(r.Body, " ")
			same := func(a string) string {
				if a == from {
					return "own"
				}
				return "other"
			}
			logf(what, "%s committed=%s view=%s", from, same(committed), same(r.URI.String()))
		}).
		WithOnPageLoadHandler(func(e wry.PageLoadEvent, url string) {
			if e == wry.PageLoadStarted {
				committed = url
				commits++
			} else {
				logf("load", "main finished %s", url)
			}
		}).
		WithAsynchronousCustomProtocol("app", func(id wry.WebViewID, r wry.Request[[]byte], responder *wry.RequestAsyncResponder) {
			check("scheme", r.Extensions)
			serve(id, r, responder)
		}).
		WithInitializationScriptForMainOnly(orderMain, true).
		WithInitializationScriptForMainOnly(orderAll, false).
		WithURL("app://localhost/0"), p.area)
	finished(1)
	flush("first")
	for _, host := range []string{"localhost", "other"} {
		for n := 1; n <= 20; n++ {
			to := host
			if n%2 == 0 {
				to = "localhost"
			}
			before, starts := count("load"), count("start")
			must(view.LoadURL("app://" + to + "/" + itoa(n)))
			until("page", func() bool { return count("load") > before && count("start") > starts })
		}
		settle(200)
		flush(host)
	}
	must(view.EvaluateScript("let f = document.createElement('iframe'); f.src = 'app://other/frame'; document.body.append(f)"))
	until("frame", func() bool { return count("frame,string,undefined,undefined") > 0 && count("scheme") > 1 })
	flush("frame")
}

const flightScript = "(() => { const own = crypto.getRandomValues(new Uint8Array(16)).join('.'); const say = what => webkit.messageHandlers.ipc.postMessage(what + ' ' + location.href + ' ' + own); const many = () => { for (let i = 0; i < 20; i++) say('flight') }; say('ready'); many(); setInterval(many, 4); addEventListener('pagehide', () => { for (let i = 0; i < 10; i++) many() }) })()"

// flightScenario leaves pages that send messages without a pause. Is one counted for a page that did not send it?
func flightScenario() {
	p := newPlace()
	committed, value := "", "" // value is that of the document that said it is ready after the last commit
	own := 0                   // messages of the committed page since its commit
	strangers := 0             // messages that came with the address of another document than the committed one
	taken := 0                 // those of them that have the value of the committed document
	refused := 0               // messages of the committed address that do not have its value
	wrong := 0                 // messages whose CommittedPage is not the committed one, only in the port
	context := wry.NewWebContext(nil)
	view := build(wry.NewWebViewBuilderWithWebContext(context).
		WithIPCHandler(func(r wry.Request[string]) {
			page, _ := porthttp.GetExtension[webkitgtk.CommittedPage](r.Extensions)
			if page.URL != committed || !page.IsCurrent() {
				wrong++
			}
			parts := strings.Split(r.Body, " ")
			what, from, v := parts[0], parts[1], parts[2]
			if what == "ready" && from == committed {
				value = v
			}
			switch {
			case from == committed && v == value:
				own++
			case from == committed:
				refused++
			default:
				strangers++
				if v == value {
					taken++
				}
			}
		}).
		WithOnPageLoadHandler(func(e wry.PageLoadEvent, url string) {
			if e == wry.PageLoadStarted {
				committed, value, own = url, "", 0
			}
		}).
		WithAsynchronousCustomProtocol("app", serve).
		WithInitializationScript(flightScript).
		WithURL("app://localhost/0"), p.area)
	logf("process swap", "%t", must2(context.OS().(*webkitgtk.WebContextImpl).SwapsProcesses()))
	many := func(to string) { until(to, func() bool { return committed == to && own >= 100 }) }
	many("app://localhost/0")
	for _, host := range []string{"localhost", "other"} {
		for n := 1; n <= 20; n++ {
			to := "app://" + host + "/" + itoa(n)
			if n%2 == 0 {
				to = "app://localhost/" + itoa(n)
			}
			must(view.LoadURL(to))
			many(to)
		}
		logf("flight", "from another page %d, taken for the committed one %d, refused of its own %d", strangers, taken, refused)
		if wrong != 0 {
			logf("extension", "%d wrong", wrong)
		}
		mu.Lock()
		delete(lines, "scheme")
		mu.Unlock()
		flush(host)
	}
}

type handle struct{ any }

func (h handle) WindowHandle() (any, error) { return h.any, nil }

func x11Scenario() {
	p := newPlace()
	settle(200)
	window := handle{webkitgtk.XlibWindowHandle{Window: gtk.xid(gtk.gdkWindow(p.window))}}
	rect := func(x, y int32, w, h uint32) wry.Rect {
		return wry.Rect{Position: tao.PhysicalPosition{X: x, Y: y}, Size: wry.PhysicalSize{Width: w, Height: h}}
	}
	view := must2(builder(wry.NewWebContext(nil), "main").
		WithAsynchronousCustomProtocol("app", serve).
		WithBounds(rect(10, 20, 120, 80)).
		WithURL("app://localhost/one").
		BuildAsChild(window))
	finished(1)
	settle(200)
	show := func(what string) { logf("bounds", "%s %s", what, bounds(view)) }
	show("made")
	log("eval", eval(view, "[innerWidth, innerHeight]"))
	must(view.SetBounds(rect(30, 40, 150, 90)))
	settle(200)
	show("set")
	must(view.SetVisible(false))
	settle(100)
	must(view.SetVisible(true))
	settle(100)
	show("shown again")
	log("eval", eval(view, "document.title"))
	flush("child")
	must(view.Close())
	settle(300)
	logf("window", "%t", gtk.visible(p.window) != 0)
	_, err := wry.NewWebViewBuilder().Build(handle{"an xcb window"})
	log("error", err.Error())
	flush("closed")
}

func main() {
	initGTK()
	must(webkitgtk.Load())
	wry.SetBackend(webkitgtk.Backend{})
	wry.SetWebContextFactory(webkitgtk.Factory{})
	scenario := os.Args[1]
	if at, ok := strings.CutPrefix(scenario, "close-"); ok {
		closeScenario(at)
		return
	}
	map[string]func(){
		"eval": evalScenario, "scheme": schemeScenario, "shared": sharedScenario, "download": downloadScenario,
		"navigation": navigationScenario, "window": windowScenario, "permission": permissionScenario, "release": releaseScenario,
		"mouse": mouseScenario, "drag": dragScenario, "bounds": boundsScenario, "cookie": cookieScenario, "x11": x11Scenario, "order": orderScenario, "flight": flightScenario,
		"version": func() {
			v := must2(wry.WebViewVersion())
			fmt.Printf("version: %d parts\n", len(strings.Split(v, ".")))
		},
	}[scenario]()
}
